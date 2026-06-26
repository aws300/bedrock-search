// Package browser implements web_fetch by driving an AWS Bedrock AgentCore
// Browser Tool session over raw CDP (via a SigV4-signed WebSocket).
//
// Design:
//   - A bounded pool caps concurrent browser sessions (each AgentCore session is
//     a remote Chrome; we treat one session == one in-flight fetch for isolation
//     and to keep tab usage trivial — one page target per fetch, closed after).
//   - Each fetch: acquire slot -> start session -> SigV4 WS -> CDP navigate +
//     extract -> stop session -> release slot. Retries transient failures.
//
// No Chromium or Node ships in our image; the browser runs remotely in AgentCore.
package browser

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockagentcore"
	"github.com/ti/common-go/log"

	"github.com/aws300/bedrock-search/backend/internal/awsauth"
	"github.com/aws300/bedrock-search/backend/internal/cdp"
	"github.com/aws300/bedrock-search/backend/internal/sigv4ws"
)

const (
	acService      = "bedrock-agentcore"
	defaultBrowser = "aws.browser.v1"
	wsDialTimeout  = 20 * time.Second
)

// Config tunes the fetch engine.
type Config struct {
	Region            string        // AgentCore browser region (us-east-1)
	BrowserIdentifier string        // default: aws.browser.v1
	MaxConcurrent     int           // max simultaneous browser sessions
	SessionTimeoutSec int32         // AgentCore session TTL (>=60)
	Settle            time.Duration // post-navigate settle window
	MaxRetries        int           // transient-failure retries per fetch
}

func (c *Config) withDefaults() {
	if c.BrowserIdentifier == "" {
		c.BrowserIdentifier = defaultBrowser
	}
	if c.MaxConcurrent <= 0 {
		c.MaxConcurrent = 3
	}
	if c.SessionTimeoutSec < 60 {
		c.SessionTimeoutSec = 120
	}
	if c.Settle <= 0 {
		c.Settle = 3 * time.Second
	}
	if c.MaxRetries < 0 {
		c.MaxRetries = 0
	}
}

// Engine drives AgentCore browser sessions to fetch URLs.
type Engine struct {
	cfg   Config
	creds *awsauth.Provider
	ac    *bedrockagentcore.Client
	slots chan struct{} // semaphore bounding concurrent sessions
}

// Result is the extracted content of a fetched page.
type Result struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Text  string `json:"text"`
	HTML  string `json:"html,omitempty"`
}

var errTransient = errors.New("transient browser failure")

// New builds the fetch engine.
func New(ctx context.Context, cfg Config) (*Engine, error) {
	cfg.withDefaults()
	creds, err := awsauth.New(ctx, cfg.Region)
	if err != nil {
		return nil, err
	}
	return &Engine{
		cfg:   cfg,
		creds: creds,
		ac:    bedrockagentcore.NewFromConfig(creds.Config()),
		slots: make(chan struct{}, cfg.MaxConcurrent),
	}, nil
}

// Fetch retrieves a URL's content, retrying transient failures. includeHTML
// controls whether the raw HTML is returned in addition to readable text.
func (e *Engine) Fetch(ctx context.Context, url string, includeHTML bool) (*Result, error) {
	// Bound concurrency.
	select {
	case e.slots <- struct{}{}:
		defer func() { <-e.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	var lastErr error
	for attempt := 0; attempt <= e.cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			log.Action("Fetch").Warn("retry %d for %s: %v", attempt, url, lastErr)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		res, err := e.fetchOnce(ctx, url, includeHTML)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if !errors.Is(err, errTransient) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("fetch failed after %d attempts: %w", e.cfg.MaxRetries+1, lastErr)
}

// fetchOnce runs one full session lifecycle for a single fetch.
func (e *Engine) fetchOnce(ctx context.Context, url string, includeHTML bool) (*Result, error) {
	// 1. Start a browser session.
	start, err := e.ac.StartBrowserSession(ctx, &bedrockagentcore.StartBrowserSessionInput{
		BrowserIdentifier:     aws.String(e.cfg.BrowserIdentifier),
		Name:                  aws.String("bedrock-search-fetch"),
		SessionTimeoutSeconds: aws.Int32(e.cfg.SessionTimeoutSec),
	})
	if err != nil {
		return nil, fmt.Errorf("%w: start session: %w", errTransient, err)
	}
	sessionID := aws.ToString(start.SessionId)
	defer e.stopSession(ctx, sessionID)

	if start.Streams == nil || start.Streams.AutomationStream == nil ||
		start.Streams.AutomationStream.StreamEndpoint == nil {
		return nil, fmt.Errorf("%w: no automation stream", errTransient)
	}
	wsURL := aws.ToString(start.Streams.AutomationStream.StreamEndpoint)

	// 2. SigV4-signed WebSocket -> CDP.
	creds, err := e.creds.Credentials(ctx)
	if err != nil {
		return nil, fmt.Errorf("creds: %w", err)
	}
	conn, err := sigv4ws.Dial(ctx, wsURL, e.cfg.Region, acService, creds, wsDialTimeout)
	if err != nil {
		return nil, fmt.Errorf("%w: ws dial: %w", errTransient, err)
	}
	client := cdp.New(conn)
	defer func() { _ = client.Close() }()

	// 3. New page -> navigate -> extract.
	page, err := client.NewPage(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: new page: %w", errTransient, err)
	}
	defer func() { _ = client.CloseTarget(ctx, page.TargetID) }()

	ext, err := page.NavigateAndExtract(ctx, client, url, e.cfg.Settle)
	if err != nil {
		return nil, fmt.Errorf("%w: navigate/extract: %w", errTransient, err)
	}

	res := &Result{URL: url, Title: ext.Title, Text: ext.Text}
	if includeHTML {
		res.HTML = ext.HTML
	}
	return res, nil
}

// stopSession best-effort terminates a browser session (frees the remote tab).
// It detaches cancellation from the parent so cleanup still runs when the
// caller's context has been cancelled or timed out, but keeps its values.
func (e *Engine) stopSession(parent context.Context, sessionID string) {
	if sessionID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 10*time.Second)
	defer cancel()
	if _, err := e.ac.StopBrowserSession(ctx, &bedrockagentcore.StopBrowserSessionInput{
		BrowserIdentifier: aws.String(e.cfg.BrowserIdentifier),
		SessionId:         aws.String(sessionID),
	}); err != nil {
		log.Action("Fetch").Warn("stop session %s: %v", sessionID, err)
	}
}
