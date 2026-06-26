package browsertool

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/ti/common-go/log"
)

// --- navigation ------------------------------------------------------------

// Navigate drives a tab to url and waits (bounded) for the load event.
func (s *Session) Navigate(ctx context.Context, targetID, url string) error {
	t, err := s.tab(targetID)
	if err != nil {
		return err
	}
	// Subscribe to load events for THIS tab before navigating.
	events, unsub := s.client.Subscribe(64)
	defer unsub()

	if _, err := s.call(ctx, t.SessionID, "Page.navigate", map[string]any{"url": url}); err != nil {
		return err
	}
	s.mu.Lock()
	t.URL = url
	s.mu.Unlock()

	deadline := time.After(s.navTimeout)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			log.Action("Browser").Warn("session=%s nav timeout for %s", s.ID, url)
			return nil // best-effort: page may still be usable
		case ev := <-events:
			if ev.SessionID == t.SessionID &&
				(ev.Method == "Page.loadEventFired" || ev.Method == "Page.frameStoppedLoading") {
				return nil
			}
		}
	}
}

// Refresh reloads the active/target tab.
func (s *Session) Refresh(ctx context.Context, targetID string) error {
	t, err := s.tab(targetID)
	if err != nil {
		return err
	}
	_, err = s.call(ctx, t.SessionID, "Page.reload", map[string]any{"ignoreCache": false})
	return err
}

// Back navigates one entry back in the tab's history.
func (s *Session) Back(ctx context.Context, targetID string) error {
	return s.historyGo(ctx, targetID, -1)
}

// Forward navigates one entry forward in the tab's history.
func (s *Session) Forward(ctx context.Context, targetID string) error {
	return s.historyGo(ctx, targetID, +1)
}

func (s *Session) historyGo(ctx context.Context, targetID string, delta int) error {
	t, err := s.tab(targetID)
	if err != nil {
		return err
	}
	raw, err := s.call(ctx, t.SessionID, "Page.getNavigationHistory", nil)
	if err != nil {
		return err
	}
	var hist struct {
		CurrentIndex int `json:"currentIndex"`
		Entries      []struct {
			ID int `json:"id"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(raw, &hist); err != nil {
		return fmt.Errorf("decode history: %w", err)
	}
	idx := hist.CurrentIndex + delta
	if idx < 0 || idx >= len(hist.Entries) {
		return fmt.Errorf("%w %d", errNoHistoryEntry, delta)
	}
	_, err = s.call(ctx, t.SessionID, "Page.navigateToHistoryEntry",
		map[string]any{"entryId": hist.Entries[idx].ID})
	return err
}

// --- interaction -----------------------------------------------------------

// Click finds an element by CSS selector and clicks its center.
func (s *Session) Click(ctx context.Context, targetID, selector string) error {
	t, err := s.tab(targetID)
	if err != nil {
		return err
	}
	// Use JS for robustness across frames/elements (mouse-coordinate clicks are
	// flakier under the remote browser).
	expr := fmt.Sprintf(
		`(()=>{const el=document.querySelector(%q);if(!el)return "notfound";el.scrollIntoView({block:"center"});el.click();return "ok";})()`,
		selector)
	val, err := s.evalRaw(ctx, t.SessionID, expr)
	if err != nil {
		return err
	}
	if val == "notfound" {
		return fmt.Errorf("%w: %s", errElementNotFound, selector)
	}
	return nil
}

// Type focuses an element by selector and inserts text.
func (s *Session) Type(ctx context.Context, targetID, selector, text string) error {
	t, err := s.tab(targetID)
	if err != nil {
		return err
	}
	focus := fmt.Sprintf(
		`(()=>{const el=document.querySelector(%q);if(!el)return "notfound";el.focus();return "ok";})()`,
		selector)
	val, err := s.evalRaw(ctx, t.SessionID, focus)
	if err != nil {
		return err
	}
	if val == "notfound" {
		return fmt.Errorf("%w: %s", errElementNotFound, selector)
	}
	// Insert text via CDP (fires input events the page can observe).
	_, err = s.call(ctx, t.SessionID, "Input.insertText", map[string]any{"text": text})
	return err
}

// PressKey dispatches a key (e.g. "Enter", "Tab") to the focused element.
func (s *Session) PressKey(ctx context.Context, targetID, key string) error {
	t, err := s.tab(targetID)
	if err != nil {
		return err
	}
	down := map[string]any{cdpTypeKey: "keyDown", "key": key}
	up := map[string]any{cdpTypeKey: "keyUp", "key": key}
	if key == "Enter" {
		down["text"] = "\r"
	}
	if _, err := s.call(ctx, t.SessionID, "Input.dispatchKeyEvent", down); err != nil {
		return err
	}
	_, err = s.call(ctx, t.SessionID, "Input.dispatchKeyEvent", up)
	return err
}

// Evaluate runs arbitrary JS and returns the JSON-encoded result value.
func (s *Session) Evaluate(ctx context.Context, targetID, expression string) (json.RawMessage, error) {
	t, err := s.tab(targetID)
	if err != nil {
		return nil, err
	}
	raw, err := s.call(ctx, t.SessionID, "Runtime.evaluate", map[string]any{
		"expression": expression, "returnByValue": true, "awaitPromise": true,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("decode evaluate: %w", err)
	}
	if res.ExceptionDetails != nil {
		return nil, fmt.Errorf("%w: %s", errJSException, res.ExceptionDetails.Text)
	}
	return res.Result.Value, nil
}

func (s *Session) evalRaw(ctx context.Context, tabSession, expr string) (string, error) {
	raw, err := s.call(ctx, tabSession, "Runtime.evaluate", map[string]any{
		"expression": expr, "returnByValue": true,
	})
	if err != nil {
		return "", err
	}
	var res struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	_ = json.Unmarshal(raw, &res)
	return res.Result.Value, nil
}

// --- extraction ------------------------------------------------------------

// GetText returns document.body.innerText.
func (s *Session) GetText(ctx context.Context, targetID string) (string, error) {
	t, err := s.tab(targetID)
	if err != nil {
		return "", err
	}
	return s.evalRaw(ctx, t.SessionID, "document.body ? document.body.innerText : ''")
}

// GetHTML returns the full document HTML.
func (s *Session) GetHTML(ctx context.Context, targetID string) (string, error) {
	t, err := s.tab(targetID)
	if err != nil {
		return "", err
	}
	return s.evalRaw(ctx, t.SessionID,
		"document.documentElement ? document.documentElement.outerHTML : ''")
}

// Screenshot captures the viewport as base64 PNG.
func (s *Session) Screenshot(ctx context.Context, targetID string) (string, error) {
	t, err := s.tab(targetID)
	if err != nil {
		return "", err
	}
	raw, err := s.call(ctx, t.SessionID, "Page.captureScreenshot", map[string]any{"format": "png"})
	if err != nil {
		return "", err
	}
	var res struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", fmt.Errorf("decode screenshot: %w", err)
	}
	return res.Data, nil
}

// --- cookies ---------------------------------------------------------------

// GetCookies returns cookies visible to the tab.
func (s *Session) GetCookies(ctx context.Context, targetID string) (json.RawMessage, error) {
	t, err := s.tab(targetID)
	if err != nil {
		return nil, err
	}
	raw, err := s.call(ctx, t.SessionID, "Network.getCookies", nil)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// SetCookies sets cookies (array of CDP CookieParam objects).
func (s *Session) SetCookies(ctx context.Context, targetID string, cookies json.RawMessage) error {
	t, err := s.tab(targetID)
	if err != nil {
		return err
	}
	var arr []map[string]any
	if err := json.Unmarshal(cookies, &arr); err != nil {
		return fmt.Errorf("cookies must be a JSON array: %w", err)
	}
	_, err = s.call(ctx, t.SessionID, "Network.setCookies", map[string]any{"cookies": arr})
	return err
}

// --- raw CDP escape hatch --------------------------------------------------

// ExecuteCDP sends an arbitrary CDP command on the tab's session and returns the
// raw result. Power-user / debugging tool.
func (s *Session) ExecuteCDP(ctx context.Context, targetID, method string, params json.RawMessage) (json.RawMessage, error) {
	t, err := s.tab(targetID)
	if err != nil {
		return nil, err
	}
	var p any
	if len(params) > 0 {
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, fmt.Errorf("params must be valid JSON: %w", err)
		}
	}
	return s.call(ctx, t.SessionID, method, p)
}

// --- network interception --------------------------------------------------

// interceptor logs paused requests and continues them, recording a capped log.
type interceptor struct {
	mu      sync.Mutex
	log     []map[string]string
	unsub   func()
	enabled bool
}

// NetworkIntercept toggles request logging via the Fetch domain. When enabled,
// every request is logged (method+url) and continued unmodified. The captured
// log is retrievable via the returned snapshot when disabling.
func (s *Session) NetworkIntercept(ctx context.Context, targetID string, enable bool) ([]map[string]string, error) {
	t, err := s.tab(targetID)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !enable {
		if s.intercep != nil {
			_, _ = s.client.Call(ctx, t.SessionID, "Fetch.disable", nil)
			if s.intercep.unsub != nil {
				s.intercep.unsub()
			}
			snap := s.intercep.snapshot()
			s.intercep = nil
			return snap, nil
		}
		return nil, nil
	}

	if s.intercep != nil {
		return s.intercep.snapshot(), nil // already on; return current log
	}
	if _, err := s.client.Call(ctx, t.SessionID, "Fetch.enable",
		map[string]any{"patterns": []map[string]any{{"urlPattern": "*"}}}); err != nil {
		return nil, fmt.Errorf("fetch.enable: %w", err)
	}

	events, unsub := s.client.Subscribe(256)
	ic := &interceptor{unsub: unsub, enabled: true}
	s.intercep = ic
	tabSession := t.SessionID
	client := s.client

	go func() {
		for ev := range events {
			if ev.SessionID != tabSession || ev.Method != "Fetch.requestPaused" {
				continue
			}
			var p struct {
				RequestID string `json:"requestId"`
				Request   struct {
					URL    string `json:"url"`
					Method string `json:"method"`
				} `json:"request"`
			}
			if json.Unmarshal(ev.Params, &p) == nil {
				ic.record(p.Request.Method, p.Request.URL)
				// Continue unmodified; best-effort (tab may have detached).
				_, _ = client.Call(ctx, tabSession, "Fetch.continueRequest",
					map[string]any{"requestId": p.RequestID})
			}
		}
	}()
	return nil, nil
}

func (i *interceptor) record(method, url string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(i.log) >= 500 { // cap memory
		return
	}
	i.log = append(i.log, map[string]string{"method": method, "url": url})
}

func (i *interceptor) snapshot() []map[string]string {
	i.mu.Lock()
	defer i.mu.Unlock()
	out := make([]map[string]string, len(i.log))
	copy(out, i.log)
	return out
}
