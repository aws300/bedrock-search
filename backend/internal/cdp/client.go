// Package cdp is a minimal Chrome DevTools Protocol client over a raw WebSocket
// net.Conn (as returned by sigv4ws.Dial). It implements just enough of CDP to
// drive a fresh page: create a target, attach, navigate, wait for load, and
// extract readable text — no third-party CDP dependency.
package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
)

var (
	errConnClosed  = errors.New("cdp connection closed")
	errNoSessionID = errors.New("no sessionId from attach")
)

// Client is a CDP session multiplexed over one WebSocket connection.
type Client struct {
	conn net.Conn

	mu      sync.Mutex
	nextID  int
	pending map[int]chan rpcResult

	// subs are event subscribers (used by the stateful browser tool). The
	// fetch path doesn't subscribe — events are simply dropped if no subs.
	subMu  sync.RWMutex
	subs   map[int]chan Event
	subSeq int

	closed chan struct{}
	once   sync.Once
}

type rpcResult struct {
	result json.RawMessage
	err    error
}

// Event is a CDP event (method + params), tagged with the originating
// sessionId when present (flatten mode routes per-tab events this way).
type Event struct {
	Method    string
	SessionID string
	Params    json.RawMessage
}

type cdpMessage struct {
	ID        int             `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *cdpError       `json:"error,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *cdpError) Error() string { return fmt.Sprintf("cdp error %d: %s", e.Code, e.Message) }

// New wraps a connected WebSocket conn and starts the read loop.
func New(conn net.Conn) *Client {
	c := &Client{
		conn:    conn,
		pending: make(map[int]chan rpcResult),
		subs:    make(map[int]chan Event),
		closed:  make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// Close shuts the connection.
func (c *Client) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.conn.Close()
}

// Done returns a channel closed when the connection drops.
func (c *Client) Done() <-chan struct{} { return c.closed }

// Subscribe registers an event channel and returns it plus an unsubscribe func.
// The channel is buffered; if a consumer is slow, events are dropped rather than
// blocking the read loop.
func (c *Client) Subscribe(buffer int) (<-chan Event, func()) {
	if buffer <= 0 {
		buffer = 256
	}
	ch := make(chan Event, buffer)
	c.subMu.Lock()
	id := c.subSeq
	c.subSeq++
	c.subs[id] = ch
	c.subMu.Unlock()
	return ch, func() {
		c.subMu.Lock()
		if _, ok := c.subs[id]; ok {
			delete(c.subs, id)
			close(ch)
		}
		c.subMu.Unlock()
	}
}

func (c *Client) dispatchEvent(ev Event) {
	c.subMu.RLock()
	defer c.subMu.RUnlock()
	for _, ch := range c.subs {
		select {
		case ch <- ev:
		default: // drop on slow consumer; never block the read loop
		}
	}
}

func (c *Client) readLoop() {
	for {
		data, op, err := wsutil.ReadServerData(c.conn)
		if err != nil {
			c.failAll(err)
			return
		}
		if op != ws.OpText {
			continue
		}
		var msg cdpMessage
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		if msg.ID == 0 {
			// CDP event: fan out to subscribers (browser tool). The fetch path
			// has no subscribers, so this is a no-op there.
			if msg.Method != "" {
				c.dispatchEvent(Event{Method: msg.Method, SessionID: msg.SessionID, Params: msg.Params})
			}
			continue
		}
		c.mu.Lock()
		ch := c.pending[msg.ID]
		delete(c.pending, msg.ID)
		c.mu.Unlock()
		if ch == nil {
			continue
		}
		if msg.Error != nil {
			ch <- rpcResult{err: msg.Error}
		} else {
			ch <- rpcResult{result: msg.Result}
		}
	}
}

func (c *Client) failAll(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, ch := range c.pending {
		ch <- rpcResult{err: err}
		delete(c.pending, id)
	}
}

// Call sends a CDP command and waits for its result. sessionID may be empty for
// browser-level commands; for page commands pass the attached session id.
func (c *Client) Call(ctx context.Context, sessionID, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan rpcResult, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	payload := map[string]any{"id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	if sessionID != "" {
		payload["sessionId"] = sessionID
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal cdp cmd: %w", err)
	}
	if err := wsutil.WriteClientText(c.conn, raw); err != nil {
		return nil, fmt.Errorf("write cdp cmd: %w", err)
	}

	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	case r := <-ch:
		return r.result, r.err
	case <-c.closed:
		return nil, errConnClosed
	}
}

type attachResult struct {
	SessionID string `json:"sessionId"`
}

// Page is an attached page target the caller drives and then closes.
type Page struct {
	TargetID  string
	SessionID string
}

// NewPage creates a hidden page target and attaches to it (flatten => the
// session id is returned in the attach result).
func (c *Client) NewPage(ctx context.Context) (*Page, error) {
	createRaw, err := c.Call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"})
	if err != nil {
		return nil, fmt.Errorf("createTarget: %w", err)
	}
	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := json.Unmarshal(createRaw, &created); err != nil {
		return nil, fmt.Errorf("decode createTarget: %w", err)
	}

	attachRaw, err := c.Call(ctx, "", "Target.attachToTarget",
		map[string]any{"targetId": created.TargetID, "flatten": true})
	if err != nil {
		return &Page{TargetID: created.TargetID}, fmt.Errorf("attach: %w", err)
	}
	var att attachResult
	if err := json.Unmarshal(attachRaw, &att); err != nil || att.SessionID == "" {
		return &Page{TargetID: created.TargetID}, errNoSessionID
	}
	return &Page{TargetID: created.TargetID, SessionID: att.SessionID}, nil
}

// CloseTarget disposes a page target to free the tab.
func (c *Client) CloseTarget(ctx context.Context, targetID string) error {
	if targetID == "" {
		return nil
	}
	_, err := c.Call(ctx, "", "Target.closeTarget", map[string]any{"targetId": targetID})
	return err
}

// Extracted is the result of fetching a page.
type Extracted struct {
	Title string
	Text  string
	HTML  string
}

// NavigateAndExtract enables Page, navigates to url, waits for the page to
// settle (bounded by settle), and extracts the title, readable text, and HTML.
func (p *Page) NavigateAndExtract(
	ctx context.Context, c *Client, url string, settle time.Duration,
) (*Extracted, error) {
	if _, err := c.Call(ctx, p.SessionID, "Page.enable", nil); err != nil {
		return nil, fmt.Errorf("page.enable: %w", err)
	}
	if _, err := c.Call(ctx, p.SessionID, "Page.navigate", map[string]any{"url": url}); err != nil {
		return nil, fmt.Errorf("navigate: %w", err)
	}

	// Minimal client: wait a bounded settle window instead of subscribing to
	// loadEventFired. Callers tune settle per mode.
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(settle):
	}

	evalText, err := p.evalString(ctx, c, "document.body ? document.body.innerText : ''")
	if err != nil {
		return nil, fmt.Errorf("extract text: %w", err)
	}
	title, _ := p.evalString(ctx, c, "document.title || ''")
	html, _ := p.evalString(ctx, c, "document.documentElement ? document.documentElement.outerHTML : ''")

	return &Extracted{Title: title, Text: evalText, HTML: html}, nil
}

// evalString runs a JS expression and returns its string value.
func (p *Page) evalString(ctx context.Context, c *Client, expr string) (string, error) {
	raw, err := c.Call(ctx, p.SessionID, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
	})
	if err != nil {
		return "", err
	}
	var ev struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		return "", fmt.Errorf("decode evaluate: %w", err)
	}
	return ev.Result.Value, nil
}
