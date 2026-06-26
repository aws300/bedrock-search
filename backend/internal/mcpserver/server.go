// Package mcpserver builds the MCP server exposing two tools backed by AWS
// Bedrock AgentCore: `search` (Web Search Tool via Gateway) and `fetch`
// (Browser Tool via CDP). It returns a Streamable-HTTP handler to mount on the
// grpcmux server. No LLM is involved on either path — both are pure API/CDP.
//
// Tool names are bare ("search"/"fetch"): MCP clients prefix the configured
// server key, so with the key "web" they surface as web_search / web_fetch.
package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/ti/common-go/log"

	"github.com/aws300/bedrock-search/backend/internal/browser"
	"github.com/aws300/bedrock-search/backend/internal/browsertool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Searcher forwards a query to the AgentCore Web Search Tool.
type Searcher interface {
	Search(ctx context.Context, query string, maxResults int) (string, error)
}

// Fetcher retrieves a URL's content via the AgentCore Browser Tool.
type Fetcher interface {
	Fetch(ctx context.Context, url string, includeHTML bool) (*browser.Result, error)
}

// BrowserDriver handles the optional, stateful `browser` tool. It is nil unless
// the tool is enabled in config.
type BrowserDriver interface {
	Handle(ctx context.Context, req browsertool.Request) (*browsertool.Response, error)
}

type searchArgs struct {
	Query      string `json:"query"                jsonschema:"the web search query"`
	MaxResults int    `json:"maxResults,omitempty" jsonschema:"max results to return (1-25, default 10)"`
}

type fetchArgs struct {
	URL         string `json:"url"                   jsonschema:"the URL to fetch"`
	IncludeHTML bool   `json:"includeHtml,omitempty" jsonschema:"also return raw HTML (default false)"`
}

func textResult(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func errResult(format string, a ...any) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(format, a...)}},
		IsError: true,
	}
}

// NewHandler builds the MCP server and returns it as a Streamable-HTTP handler.
// If browserDriver is non-nil, the optional stateful `browser` tool is enabled
// by default. stateless=true returns JSON responses and skips session-id
// validation — required behind AWS Lambda, where each invocation is independent.
//
// Per-request override: a client may append `?browser=off` (or `?browser=false`
// / `?browser=0`) to the MCP URL to hide the `browser` tool for that connection
// only, even when it is enabled globally. This lets some MCP clients opt out of
// the stateful tool without changing the server-wide configuration.
func NewHandler(searcher Searcher, fetcher Fetcher, browserDriver BrowserDriver, stateless bool) http.Handler {
	// Build the base server (search + fetch always present).
	build := func(withBrowser bool) *mcp.Server {
		srv := newBaseServer(searcher, fetcher)
		if withBrowser && browserDriver != nil {
			registerBrowserTool(srv, browserDriver)
		}
		return srv
	}

	srvWithBrowser := build(true)
	srvNoBrowser := build(false)

	var opts *mcp.StreamableHTTPOptions
	if stateless {
		opts = &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}
	}
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		if browserDriver != nil && browserDisabledByQuery(r) {
			return srvNoBrowser
		}
		// When browserDriver is nil, both servers are identical (no browser tool).
		return srvWithBrowser
	}, opts)
}

// browserDisabledByQuery reports whether the request asks to hide the browser
// tool via `?browser=off|false|0|no`.
func browserDisabledByQuery(r *http.Request) bool {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("browser"))) {
	case "off", "false", "0", "no", "disable", "disabled":
		return true
	default:
		return false
	}
}

// newBaseServer creates a server with the always-on search + fetch tools.
func newBaseServer(searcher Searcher, fetcher Fetcher) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "web-tools",
		Version: "1.0.0",
	}, &mcp.ServerOptions{
		Instructions: "Web tools. search performs a web search and returns " +
			"structured results; fetch retrieves and extracts the content of a URL. " +
			"Both return raw, unmodified results.",
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "search",
		Description: "Search the web and return structured results.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args searchArgs) (*mcp.CallToolResult, any, error) {
		if strings.TrimSpace(args.Query) == "" {
			return errResult("query must be a non-empty string"), nil, nil
		}
		log.Action("Search").Info("query=%q max=%d", args.Query, args.MaxResults)
		out, err := searcher.Search(ctx, args.Query, args.MaxResults)
		if err != nil {
			return errResult("search failed: %v", err), nil, nil
		}
		return textResult(out), nil, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "fetch",
		Description: "Fetch and extract content from a URL.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args fetchArgs) (*mcp.CallToolResult, any, error) {
		if strings.TrimSpace(args.URL) == "" {
			return errResult("url must be a non-empty string"), nil, nil
		}
		log.Action("Fetch").Info("url=%q html=%v", args.URL, args.IncludeHTML)
		res, err := fetcher.Fetch(ctx, args.URL, args.IncludeHTML)
		if err != nil {
			return errResult("fetch failed: %v", err), nil, nil
		}
		payload, err := json.Marshal(res)
		if err != nil {
			return errResult("encode result: %v", err), nil, nil
		}
		return textResult(string(payload)), nil, nil
	})

	return srv
}

// registerBrowserTool adds the optional stateful `browser` automation tool.
func registerBrowserTool(srv *mcp.Server, browserDriver BrowserDriver) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "browser",
		Description: "Stateful browser automation. Use action=init_session to start, " +
			"then pass the returned sessionId to subsequent actions (navigate, click, " +
			"type, press_key, evaluate, get_text, get_html, screenshot, get_cookies, " +
			"set_cookies, new_tab, switch_tab, close_tab, list_tabs, network_intercept, " +
			"execute_cdp), and action=close when done.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args browsertool.Request) (*mcp.CallToolResult, any, error) {
		log.Action("Browser").Info("action=%s session=%s tab=%s", args.Action, args.SessionID, args.TabID)
		resp, err := browserDriver.Handle(ctx, args)
		if err != nil {
			return errResult("browser %s failed: %v", args.Action, err), nil, nil
		}
		payload, err := json.Marshal(resp)
		if err != nil {
			return errResult("encode result: %v", err), nil, nil
		}
		return textResult(string(payload)), nil, nil
	})
}
