// Package browsertool implements the optional, stateful `browser` MCP tool: a
// rich automation surface over AWS Bedrock AgentCore Browser Tool, driven via
// raw CDP. Unlike the one-shot `fetch` engine, sessions here are long-lived and
// addressed by a server-generated session id across MCP calls.
//
// Reliability is a first-class concern (CDP is flaky): every operation logs with
// the session id, navigation/attach paths retry transient failures, idle
// sessions are reaped, and a hard cap bounds concurrent remote browsers.
package browsertool

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockagentcore"
	"github.com/ti/common-go/log"

	"github.com/aws300/bedrock-search/backend/internal/awsauth"
	"github.com/aws300/bedrock-search/backend/internal/cdp"
	"github.com/aws300/bedrock-search/backend/internal/sigv4ws"
)

const (
	acService     = "bedrock-agentcore"
	wsDialTimeout = 20 * time.Second
)

var (
	// ErrSessionNotFound is returned when a session id is unknown or reaped.
	ErrSessionNotFound = errors.New("browser session not found")
	// ErrTabNotFound is returned when a tab id is unknown in the session.
	ErrTabNotFound = errors.New("tab not found")
	// ErrAtCapacity is returned when the concurrent-session cap is reached.
	ErrAtCapacity = errors.New("browser session capacity reached")
)

// Config tunes the browser-tool manager.
type Config struct {
	Region            string
	BrowserIdentifier string
	MaxSessions       int           // hard cap on concurrent remote browsers
	SessionTimeoutSec int32         // AgentCore session TTL
	IdleTimeout       time.Duration // reap sessions idle longer than this
	NavTimeout        time.Duration // per-navigation wait budget
}

func (c *Config) withDefaults() {
	if c.BrowserIdentifier == "" {
		c.BrowserIdentifier = "aws.browser.v1"
	}
	if c.MaxSessions <= 0 {
		c.MaxSessions = 5
	}
	if c.SessionTimeoutSec < 60 {
		c.SessionTimeoutSec = 3600
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = 5 * time.Minute
	}
	if c.NavTimeout <= 0 {
		c.NavTimeout = 30 * time.Second
	}
}

// Manager owns the pool of live browser sessions.
type Manager struct {
	cfg   Config
	creds *awsauth.Provider
	ac    *bedrockagentcore.Client

	mu       sync.Mutex
	sessions map[string]*Session
	stop     chan struct{}
	stopOnce sync.Once
}

// NewManager builds the manager and starts the idle reaper.
func NewManager(ctx context.Context, cfg Config) (*Manager, error) {
	cfg.withDefaults()
	creds, err := awsauth.New(ctx, cfg.Region)
	if err != nil {
		return nil, err
	}
	m := &Manager{
		cfg:      cfg,
		creds:    creds,
		ac:       bedrockagentcore.NewFromConfig(creds.Config()),
		sessions: make(map[string]*Session),
		stop:     make(chan struct{}),
	}
	go m.reapLoop()
	return m, nil
}

// Close stops the reaper and tears down all live sessions.
func (m *Manager) Close() {
	m.stopOnce.Do(func() { close(m.stop) })
	m.mu.Lock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.sessions = map[string]*Session{}
	m.mu.Unlock()
	for _, s := range sessions {
		s.teardown(m)
	}
}

func (m *Manager) reapLoop() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-t.C:
			m.reapIdle()
		}
	}
}

func (m *Manager) reapIdle() {
	now := time.Now()
	var dead []*Session
	m.mu.Lock()
	for id, s := range m.sessions {
		if now.Sub(s.lastUsed()) > m.cfg.IdleTimeout || !s.alive() {
			dead = append(dead, s)
			delete(m.sessions, id)
		}
	}
	m.mu.Unlock()
	for _, s := range dead {
		log.Action("Browser").Info("reaping idle/dead session %s", s.ID)
		s.teardown(m)
	}
}

// Get returns a live session by id, or ErrSessionNotFound.
func (m *Manager) Get(id string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return nil, ErrSessionNotFound
	}
	return s, nil
}

// InitSession starts a new AgentCore browser session, connects CDP, and opens
// an initial tab. Returns the server session id.
func (m *Manager) InitSession(ctx context.Context) (*Session, error) {
	m.mu.Lock()
	if len(m.sessions) >= m.cfg.MaxSessions {
		m.mu.Unlock()
		return nil, ErrAtCapacity
	}
	m.mu.Unlock()

	id := newID()
	start, err := m.ac.StartBrowserSession(ctx, &bedrockagentcore.StartBrowserSessionInput{
		BrowserIdentifier:     aws.String(m.cfg.BrowserIdentifier),
		Name:                  aws.String("bedrock-search-browser"),
		SessionTimeoutSeconds: aws.Int32(m.cfg.SessionTimeoutSec),
	})
	if err != nil {
		return nil, fmt.Errorf("start browser session: %w", err)
	}
	acSessionID := aws.ToString(start.SessionId)

	if start.Streams == nil || start.Streams.AutomationStream == nil ||
		start.Streams.AutomationStream.StreamEndpoint == nil {
		m.stopAC(acSessionID)
		return nil, fmt.Errorf("%w %s", errNoAutomation, acSessionID)
	}
	wsURL := aws.ToString(start.Streams.AutomationStream.StreamEndpoint)

	creds, err := m.creds.Credentials(ctx)
	if err != nil {
		m.stopAC(acSessionID)
		return nil, fmt.Errorf("creds: %w", err)
	}
	conn, err := sigv4ws.Dial(ctx, wsURL, m.cfg.Region, acService, creds, wsDialTimeout)
	if err != nil {
		m.stopAC(acSessionID)
		return nil, fmt.Errorf("ws dial: %w", err)
	}

	client := cdp.New(conn)
	s := &Session{
		ID:          id,
		acSessionID: acSessionID,
		client:      client,
		tabs:        make(map[string]*Tab),
		navTimeout:  m.cfg.NavTimeout,
	}
	s.touch()

	// Open an initial tab so the session is immediately usable.
	if _, err := s.NewTab(ctx, "about:blank"); err != nil {
		_ = client.Close()
		m.stopAC(acSessionID)
		return nil, fmt.Errorf("open initial tab: %w", err)
	}

	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()
	log.Action("Browser").Info("init session %s (ac=%s)", id, acSessionID)
	return s, nil
}

// CloseSession tears down and removes a session.
func (m *Manager) CloseSession(_ context.Context, id string) error {
	m.mu.Lock()
	s, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if !ok {
		return ErrSessionNotFound
	}
	s.teardown(m)
	log.Action("Browser").Info("closed session %s", id)
	return nil
}

func (m *Manager) stopAC(acSessionID string) {
	if acSessionID == "" {
		return
	}
	cctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := m.ac.StopBrowserSession(cctx, &bedrockagentcore.StopBrowserSessionInput{
		BrowserIdentifier: aws.String(m.cfg.BrowserIdentifier),
		SessionId:         aws.String(acSessionID),
	}); err != nil {
		log.Action("Browser").Warn("stop ac session %s: %v", acSessionID, err)
	}
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
