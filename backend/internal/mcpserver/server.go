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
func NewHandler(searcher Searcher, fetcher Fetcher) http.Handler {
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

	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil)
}
