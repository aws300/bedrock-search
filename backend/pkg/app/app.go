// Package app builds the bearer-gated MCP handler from configuration. It is the
// single source of truth shared by both entrypoints: the long-running server
// (cmd/server, mounted on grpcmux) and the Lambda adapter (lambda/, behind a
// Function URL). Keeping the wiring here means the two deployments run the exact
// same code.
package app

import (
	"context"
	"net/http"
	"time"

	"github.com/ti/common-go/log"

	"github.com/aws300/bedrock-search/backend/internal/auth"
	"github.com/aws300/bedrock-search/backend/internal/browser"
	"github.com/aws300/bedrock-search/backend/internal/browsertool"
	"github.com/aws300/bedrock-search/backend/internal/gateway"
	"github.com/aws300/bedrock-search/backend/internal/mcpserver"
)

// SearchConfig configures the Web Search Tool path.
type SearchConfig struct {
	GatewayURL string `yaml:"gatewayUrl"`
	Region     string `yaml:"region"`
}

// FetchConfig configures the one-shot Browser Tool fetch path.
type FetchConfig struct {
	Region            string `yaml:"region"`
	BrowserIdentifier string `yaml:"browserIdentifier"`
	MaxConcurrent     int    `yaml:"maxConcurrent"`
	SessionTimeoutSec int32  `yaml:"sessionTimeoutSec"`
	SettleSeconds     int    `yaml:"settleSeconds"`
	MaxRetries        int    `yaml:"maxRetries"`
}

// BrowserConfig configures the optional, stateful `browser` tool.
type BrowserConfig struct {
	Enabled           bool   `yaml:"enabled"`
	Region            string `yaml:"region"`
	BrowserIdentifier string `yaml:"browserIdentifier"`
	MaxSessions       int    `yaml:"maxSessions"`
	SessionTimeoutSec int32  `yaml:"sessionTimeoutSec"`
	IdleTimeoutSec    int    `yaml:"idleTimeoutSec"`
	NavTimeoutSec     int    `yaml:"navTimeoutSec"`
}

// Config is the tool/auth portion of the server config (shared by both
// entrypoints). Transport-specific config (HTTP addr / Lambda) lives elsewhere.
type Config struct {
	Search  SearchConfig  `yaml:"search"`
	Fetch   FetchConfig   `yaml:"fetch"`
	Browser BrowserConfig `yaml:"browser"`
	Tokens  []string      `yaml:"-"`
	// Stateless makes the MCP transport stateless + JSON-response, required for
	// Lambda (each invocation is independent; no SSE streaming).
	Stateless bool `yaml:"-"`
}

const defaultRegion = "us-east-1"

// ApplyDefaults fills in sensible defaults for unset fields.
func ApplyDefaults(c *Config) {
	if c.Search.Region == "" {
		c.Search.Region = defaultRegion
	}
	if c.Fetch.Region == "" {
		c.Fetch.Region = defaultRegion
	}
	if c.Fetch.BrowserIdentifier == "" {
		c.Fetch.BrowserIdentifier = "aws.browser.v1"
	}
	if c.Fetch.MaxConcurrent <= 0 {
		c.Fetch.MaxConcurrent = 3
	}
	if c.Fetch.SessionTimeoutSec < 60 {
		c.Fetch.SessionTimeoutSec = 120
	}
	if c.Fetch.SettleSeconds <= 0 {
		c.Fetch.SettleSeconds = 4
	}
	if c.Browser.Region == "" {
		c.Browser.Region = defaultRegion
	}
}

// Build constructs the bearer-gated MCP handler and an optional cleanup func
// (non-nil when the stateful browser tool is enabled).
func Build(ctx context.Context, cfg Config) (http.Handler, func(), error) {
	searcher, err := gateway.New(ctx, gateway.Config{
		URL:    cfg.Search.GatewayURL,
		Region: cfg.Search.Region,
	})
	if err != nil {
		return nil, nil, err
	}

	fetcher, err := browser.New(ctx, browser.Config{
		Region:            cfg.Fetch.Region,
		BrowserIdentifier: cfg.Fetch.BrowserIdentifier,
		MaxConcurrent:     cfg.Fetch.MaxConcurrent,
		SessionTimeoutSec: cfg.Fetch.SessionTimeoutSec,
		Settle:            time.Duration(cfg.Fetch.SettleSeconds) * time.Second,
		MaxRetries:        cfg.Fetch.MaxRetries,
	})
	if err != nil {
		return nil, nil, err
	}

	var browserDriver mcpserver.BrowserDriver
	cleanup := func() {}
	if cfg.Browser.Enabled {
		mgr, mErr := browsertool.NewManager(ctx, browsertool.Config{
			Region:            cfg.Browser.Region,
			BrowserIdentifier: cfg.Browser.BrowserIdentifier,
			MaxSessions:       cfg.Browser.MaxSessions,
			SessionTimeoutSec: cfg.Browser.SessionTimeoutSec,
			IdleTimeout:       time.Duration(cfg.Browser.IdleTimeoutSec) * time.Second,
			NavTimeout:        time.Duration(cfg.Browser.NavTimeoutSec) * time.Second,
		})
		if mErr != nil {
			return nil, nil, mErr
		}
		browserDriver = mgr
		cleanup = mgr.Close
		log.Action("Browser").Info("stateful browser tool ENABLED (region=%s)", cfg.Browser.Region)
	}

	bearer := auth.NewBearer(cfg.Tokens)
	if bearer.Enabled() {
		log.Action("Auth").Info("bearer-token auth ENABLED (%d token(s))", len(cfg.Tokens))
	} else {
		log.Action("Auth").Warn("NO tokens configured — MCP endpoint is OPEN")
	}

	handler := bearer.Middleware(mcpserver.NewHandler(searcher, fetcher, browserDriver, cfg.Stateless))
	return handler, cleanup, nil
}
