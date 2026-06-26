package browsertool

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/ti/common-go/log"

	"github.com/aws300/bedrock-search/backend/internal/cdp"
)

// Session is one live remote browser with one or more tabs, addressed by ID.
type Session struct {
	ID          string
	acSessionID string
	client      *cdp.Client
	navTimeout  time.Duration

	mu       sync.Mutex
	tabs     map[string]*Tab // targetId -> Tab
	active   string          // active targetId
	lastUse  time.Time
	closed   bool
	intercep *interceptor
}

// Tab is an attached page target within a session.
type Tab struct {
	TargetID  string `json:"targetId"`
	SessionID string `json:"sessionId"` // CDP flatten session id for this tab
	URL       string `json:"url"`
}

func (s *Session) touch() {
	s.mu.Lock()
	s.lastUse = time.Now()
	s.mu.Unlock()
}

func (s *Session) lastUsed() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastUse
}

func (s *Session) alive() bool {
	select {
	case <-s.client.Done():
		return false
	default:
		return true
	}
}

func (s *Session) teardown(m *Manager) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	_ = s.client.Close()
	m.stopAC(s.acSessionID)
}

// call wraps cdp.Call with logging and one transient retry (CDP is flaky).
func (s *Session) call(ctx context.Context, tabSession, method string, params any) (json.RawMessage, error) {
	s.touch()
	var lastErr error
	for attempt := range 2 {
		raw, err := s.client.Call(ctx, tabSession, method, params)
		if err == nil {
			return raw, nil
		}
		lastErr = err
		log.Action("Browser").Warn("session=%s %s attempt=%d err=%v", s.ID, method, attempt, err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	return nil, fmt.Errorf("%s: %w", method, lastErr)
}

func (s *Session) tab(targetID string) (*Tab, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if targetID == "" {
		targetID = s.active
	}
	t, ok := s.tabs[targetID]
	if !ok {
		return nil, ErrTabNotFound
	}
	return t, nil
}

// --- tab management --------------------------------------------------------

// NewTab creates a page target, attaches (flatten), enables core domains, and
// optionally navigates. Returns the new tab.
func (s *Session) NewTab(ctx context.Context, url string) (*Tab, error) {
	createRaw, err := s.call(ctx, "", "Target.createTarget", map[string]any{keyURL: urlBlank})
	if err != nil {
		return nil, err
	}
	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := json.Unmarshal(createRaw, &created); err != nil {
		return nil, fmt.Errorf("decode createTarget: %w", err)
	}

	attachRaw, err := s.call(ctx, "", "Target.attachToTarget",
		map[string]any{"targetId": created.TargetID, "flatten": true})
	if err != nil {
		return nil, err
	}
	var att struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(attachRaw, &att); err != nil || att.SessionID == "" {
		return nil, errAttachNoSession
	}

	t := &Tab{TargetID: created.TargetID, SessionID: att.SessionID, URL: urlBlank}
	// Enable the domains we use; ignore individual enable errors but log them.
	for _, d := range []string{"Page.enable", "Runtime.enable", "Network.enable", "DOM.enable"} {
		if _, err := s.call(ctx, att.SessionID, d, nil); err != nil {
			log.Action("Browser").Warn("session=%s tab=%s %s: %v", s.ID, t.TargetID, d, err)
		}
	}

	s.mu.Lock()
	s.tabs[t.TargetID] = t
	s.active = t.TargetID
	s.mu.Unlock()

	if url != "" && url != urlBlank {
		if err := s.Navigate(ctx, t.TargetID, url); err != nil {
			return t, err
		}
	}
	return t, nil
}

// ListTabs returns the session's tabs.
func (s *Session) ListTabs() []Tab {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Tab, 0, len(s.tabs))
	for _, t := range s.tabs {
		out = append(out, *t)
	}
	return out
}

// SwitchTab sets the active tab.
func (s *Session) SwitchTab(targetID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tabs[targetID]; !ok {
		return ErrTabNotFound
	}
	s.active = targetID
	return nil
}

// CloseTab closes a tab target.
func (s *Session) CloseTab(ctx context.Context, targetID string) error {
	t, err := s.tab(targetID)
	if err != nil {
		return err
	}
	if _, err := s.call(ctx, "", "Target.closeTarget", map[string]any{"targetId": t.TargetID}); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.tabs, t.TargetID)
	if s.active == t.TargetID {
		s.active = ""
		for id := range s.tabs { // pick any remaining tab as active
			s.active = id
			break
		}
	}
	s.mu.Unlock()
	return nil
}

// ActiveTabID returns the current active tab's target id.
func (s *Session) ActiveTabID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}
