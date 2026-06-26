// Command lambda is the AWS Lambda entrypoint for bedrock-search.
//
// It reuses the EXACT same MCP handler as the long-running server (built by
// pkg/app) and exposes it behind a Lambda Function URL (API Gateway v2 /
// payload format 2.0) via the aws-lambda-go-api-proxy adapter.
//
// Differences from the server:
//   - config comes from environment variables (no config.yaml mount);
//   - the MCP transport runs in Stateless + JSON-response mode, because each
//     Lambda invocation is independent (no SSE streaming, no session retention).
//
// Stateless implications for tools:
//   - search / fetch are inherently stateless — ideal for Lambda.
//   - the `browser` tool's multi-call sessions do NOT survive across
//     invocations, so it is OFF by default here (enable only for single-call
//     flows or if you accept best-effort behavior).
package main

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/awslabs/aws-lambda-go-api-proxy/httpadapter"
	"github.com/ti/common-go/log"

	"github.com/aws300/bedrock-search/backend/pkg/app"
)

func main() {
	ctx := context.Background()

	cfg := app.Config{
		Search: app.SearchConfig{
			GatewayURL: os.Getenv("SEARCH_GATEWAY_URL"),
			Region:     os.Getenv("SEARCH_REGION"),
		},
		Fetch: app.FetchConfig{
			Region:            os.Getenv("FETCH_REGION"),
			BrowserIdentifier: os.Getenv("BROWSER_IDENTIFIER"),
			MaxConcurrent:     envInt("FETCH_MAX_CONCURRENT", 0),
			SessionTimeoutSec: int32(envInt("FETCH_SESSION_TIMEOUT_SEC", 0)),
			SettleSeconds:     envInt("FETCH_SETTLE_SECONDS", 0),
			MaxRetries:        envInt("FETCH_MAX_RETRIES", 1),
		},
		Browser: app.BrowserConfig{
			Enabled:           envBool("BROWSER_ENABLED", false),
			Region:            os.Getenv("BROWSER_REGION"),
			BrowserIdentifier: os.Getenv("BROWSER_IDENTIFIER"),
			MaxSessions:       envInt("BROWSER_MAX_SESSIONS", 0),
			SessionTimeoutSec: int32(envInt("BROWSER_SESSION_TIMEOUT_SEC", 0)),
			IdleTimeoutSec:    envInt("BROWSER_IDLE_TIMEOUT_SEC", 0),
			NavTimeoutSec:     envInt("BROWSER_NAV_TIMEOUT_SEC", 0),
		},
		Tokens:    splitTokens(os.Getenv("AUTH_TOKENS")),
		Stateless: true, // required for Lambda
	}
	app.ApplyDefaults(&cfg)

	handler, cleanup, err := app.Build(ctx, cfg)
	if err != nil {
		log.Action("InitLambda").Fatal(err.Error())
	}
	defer cleanup()

	// Mount at the configured MCP path (default /mcp). Function URLs deliver the
	// full path, so we route through a tiny mux to match it.
	mcpPath := envOr("MCP_PATH", "/mcp")
	mux := http.NewServeMux()
	mux.Handle(mcpPath, handler)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("SERVING"))
	})

	log.Action("Start").Info("bedrock-search lambda ready (path=%s, browser=%v)", mcpPath, cfg.Browser.Enabled)
	adapter := httpadapter.NewV2(mux)
	lambda.Start(func(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		return adapter.ProxyWithContext(ctx, req)
	})
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}

func splitTokens(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
