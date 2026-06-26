package browsertool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Request is the unified input for the `browser` MCP tool. A single tool with
// an `action` switch keeps the MCP surface small while covering the full set.
type Request struct {
	Action    string          `json:"action"               jsonschema:"one of: init_session, close, navigate, refresh, back, forward, click, type, press_key, evaluate, get_text, get_html, screenshot, get_cookies, set_cookies, new_tab, switch_tab, close_tab, list_tabs, network_intercept, execute_cdp"`
	SessionID string          `json:"sessionId,omitempty"  jsonschema:"browser session id from init_session (required for all actions except init_session)"`
	TabID     string          `json:"tabId,omitempty"      jsonschema:"target tab id; defaults to the active tab"`
	URL       string          `json:"url,omitempty"        jsonschema:"URL for navigate / new_tab"`
	Selector  string          `json:"selector,omitempty"   jsonschema:"CSS selector for click / type"`
	Text      string          `json:"text,omitempty"       jsonschema:"text for type"`
	Key       string          `json:"key,omitempty"        jsonschema:"key name for press_key, e.g. Enter"`
	Script    string          `json:"script,omitempty"     jsonschema:"JS expression for evaluate"`
	Enable    bool            `json:"enable,omitempty"     jsonschema:"toggle for network_intercept"`
	Method    string          `json:"method,omitempty"     jsonschema:"CDP method for execute_cdp"`
	// Params is an arbitrary JSON value. It is intentionally typed `any` rather
	// than json.RawMessage: the latter is a []byte, which the JSON-Schema
	// reflector renders as a byte-array schema (type ["null","array"] of
	// integers). Strict MCP clients (e.g. opencode) reject that schema and drop
	// the whole tool. `any` reflects to a permissive empty schema instead.
	Params any `json:"params,omitempty"     jsonschema:"CDP params (JSON) for execute_cdp / cookies array for set_cookies"`
}

// rawParams re-encodes the arbitrary Params value back to json.RawMessage for
// the action handlers (SetCookies / ExecuteCDP), which take raw JSON.
func (r Request) rawParams() json.RawMessage {
	if r.Params == nil {
		return nil
	}
	b, err := json.Marshal(r.Params)
	if err != nil {
		return nil
	}
	return b
}

// Response is the unified output. Only the relevant fields are populated.
type Response struct {
	SessionID  string              `json:"sessionId,omitempty"`
	TabID      string              `json:"tabId,omitempty"`
	OK         bool                `json:"ok"`
	Text       string              `json:"text,omitempty"`
	HTML       string              `json:"html,omitempty"`
	Screenshot string              `json:"screenshotBase64,omitempty"`
	Tabs       []Tab               `json:"tabs,omitempty"`
	Cookies    json.RawMessage     `json:"cookies,omitempty"`
	Result     json.RawMessage     `json:"result,omitempty"`
	Requests   []map[string]string `json:"requests,omitempty"`
}

// Handle dispatches a browser request against the manager.
func (m *Manager) Handle(ctx context.Context, req Request) (*Response, error) {
	action := strings.TrimSpace(req.Action)
	if action == "" {
		return nil, errActionRequired
	}

	// init_session is the only action that doesn't require an existing session.
	if action == "init_session" {
		s, err := m.InitSession(ctx)
		if err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: s.ActiveTabID(), OK: true}, nil
	}
	if action == "close" {
		if err := m.CloseSession(ctx, req.SessionID); err != nil {
			return nil, err
		}
		return &Response{SessionID: req.SessionID, OK: true}, nil
	}

	s, err := m.Get(req.SessionID)
	if err != nil {
		return nil, err
	}

	switch action {
	case "navigate":
		if err := s.Navigate(ctx, req.TabID, req.URL); err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: tabOrActive(s, req.TabID), OK: true}, nil
	case "refresh":
		return okOr(s, req.TabID, s.Refresh(ctx, req.TabID))
	case "back":
		return okOr(s, req.TabID, s.Back(ctx, req.TabID))
	case "forward":
		return okOr(s, req.TabID, s.Forward(ctx, req.TabID))
	case "click":
		return okOr(s, req.TabID, s.Click(ctx, req.TabID, req.Selector))
	case "type":
		return okOr(s, req.TabID, s.Type(ctx, req.TabID, req.Selector, req.Text))
	case "press_key":
		return okOr(s, req.TabID, s.PressKey(ctx, req.TabID, req.Key))
	case "evaluate":
		v, err := s.Evaluate(ctx, req.TabID, req.Script)
		if err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: tabOrActive(s, req.TabID), OK: true, Result: v}, nil
	case "get_text":
		txt, err := s.GetText(ctx, req.TabID)
		if err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: tabOrActive(s, req.TabID), OK: true, Text: txt}, nil
	case "get_html":
		html, err := s.GetHTML(ctx, req.TabID)
		if err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: tabOrActive(s, req.TabID), OK: true, HTML: html}, nil
	case "screenshot":
		img, err := s.Screenshot(ctx, req.TabID)
		if err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: tabOrActive(s, req.TabID), OK: true, Screenshot: img}, nil
	case "get_cookies":
		ck, err := s.GetCookies(ctx, req.TabID)
		if err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: tabOrActive(s, req.TabID), OK: true, Cookies: ck}, nil
	case "set_cookies":
		return okOr(s, req.TabID, s.SetCookies(ctx, req.TabID, req.rawParams()))
	case "new_tab":
		t, err := s.NewTab(ctx, req.URL)
		if err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: t.TargetID, OK: true}, nil
	case "switch_tab":
		if err := s.SwitchTab(req.TabID); err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: req.TabID, OK: true}, nil
	case "close_tab":
		return okOr(s, req.TabID, s.CloseTab(ctx, req.TabID))
	case "list_tabs":
		return &Response{SessionID: s.ID, OK: true, Tabs: s.ListTabs()}, nil
	case "network_intercept":
		reqs, err := s.NetworkIntercept(ctx, req.TabID, req.Enable)
		if err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: tabOrActive(s, req.TabID), OK: true, Requests: reqs}, nil
	case "execute_cdp":
		v, err := s.ExecuteCDP(ctx, req.TabID, req.Method, req.rawParams())
		if err != nil {
			return nil, err
		}
		return &Response{SessionID: s.ID, TabID: tabOrActive(s, req.TabID), OK: true, Result: v}, nil
	default:
		return nil, fmt.Errorf("%w: %s", errUnknownAction, action)
	}
}

func tabOrActive(s *Session, tabID string) string {
	if tabID != "" {
		return tabID
	}
	return s.ActiveTabID()
}

func okOr(s *Session, tabID string, err error) (*Response, error) {
	if err != nil {
		return nil, err
	}
	return &Response{SessionID: s.ID, TabID: tabOrActive(s, tabID), OK: true}, nil
}
