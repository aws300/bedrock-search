// Package main is the entry point for the bedrock-search backend.
//
// It exposes two MCP tools over Streamable HTTP at /mcp, gated by a fixed
// Bearer-token list:
//   - search: forwards to the AWS Bedrock AgentCore Web Search Tool (via an
//     AgentCore Gateway, SigV4-signed). The query is forwarded as-is.
//   - fetch:  retrieves a URL's content via the AgentCore Browser Tool, driven
//     over raw CDP on a SigV4-signed WebSocket.
//
// No LLM is involved on either path — both are pure API/CDP, so requests do not
// consume model tokens.
package main

import (
	"context"
	"time"

	"github.com/ti/common-go/config"
	"github.com/ti/common-go/grpcmux"
	"github.com/ti/common-go/log"

	"github.com/aws300/bedrock-search/backend/internal/auth"
	"github.com/aws300/bedrock-search/backend/internal/browser"
	"github.com/aws300/bedrock-search/backend/internal/browsertool"
	"github.com/aws300/bedrock-search/backend/internal/gateway"
	"github.com/aws300/bedrock-search/backend/internal/mcpserver"
)

const defaultRegion = "us-east-1"

// SearchConfig configures the Web Search Tool path.
type SearchConfig struct {
	GatewayURL string `yaml:"gatewayUrl"` // AgentCore Gateway MCP endpoint (…/mcp)
	Region     string `yaml:"region"`     // gateway region (us-east-1)
}

// FetchConfig configures the Browser Tool path.
type FetchConfig struct {
	Region            string `yaml:"region"`            // browser region (us-east-1)
	BrowserIdentifier string `yaml:"browserIdentifier"` // default aws.browser.v1
	MaxConcurrent     int    `yaml:"maxConcurrent"`     // max concurrent browser sessions
	SessionTimeoutSec int32  `yaml:"sessionTimeoutSec"` // AgentCore session TTL
	SettleSeconds     int    `yaml:"settleSeconds"`     // post-navigate settle window
	MaxRetries        int    `yaml:"maxRetries"`        // transient-failure retries
}

// BrowserConfig configures the optional, stateful `browser` automation tool.
type BrowserConfig struct {
	Enabled           bool   `yaml:"enabled"`           // default false — opt in
	Region            string `yaml:"region"`            // browser region (us-east-1)
	BrowserIdentifier string `yaml:"browserIdentifier"` // default aws.browser.v1
	MaxSessions       int    `yaml:"maxSessions"`       // concurrent-session cap
	SessionTimeoutSec int32  `yaml:"sessionTimeoutSec"` // AgentCore session TTL
	IdleTimeoutSec    int    `yaml:"idleTimeoutSec"`    // reap sessions idle longer than this
	NavTimeoutSec     int    `yaml:"navTimeoutSec"`     // per-navigation wait budget
}

// AuthConfig holds the accepted Bearer tokens for the MCP endpoint.
type AuthConfig struct {
	Tokens []string `yaml:"tokens"`
}

// Config is the full server configuration (configs/config.yaml).
type Config struct {
	Apis    grpcmux.Config
	Search  SearchConfig
	Fetch   FetchConfig
	Browser BrowserConfig
	Auth    AuthConfig
	McpPath string `yaml:"mcpPath"`
}

func main() {
	ctx := context.Background()

	var cfg Config
	if err := config.Init(ctx, "configs/config.yaml", &cfg); err != nil {
		log.Action("InitConfig").Fatal(err.Error())
	}
	applyDefaults(&cfg)

	// search backend (AgentCore Gateway → Web Search Tool).
	searcher, err := gateway.New(ctx, gateway.Config{
		URL:    cfg.Search.GatewayURL,
		Region: cfg.Search.Region,
	})
	if err != nil {
		log.Action("InitSearch").Fatal(err.Error())
	}

	// fetch backend (AgentCore Browser Tool over CDP).
	fetcher, err := browser.New(ctx, browser.Config{
		Region:            cfg.Fetch.Region,
		BrowserIdentifier: cfg.Fetch.BrowserIdentifier,
		MaxConcurrent:     cfg.Fetch.MaxConcurrent,
		SessionTimeoutSec: cfg.Fetch.SessionTimeoutSec,
		Settle:            time.Duration(cfg.Fetch.SettleSeconds) * time.Second,
		MaxRetries:        cfg.Fetch.MaxRetries,
	})
	if err != nil {
		log.Action("InitFetch").Fatal(err.Error())
	}

	// Optional stateful browser-automation tool (disabled by default).
	var browserDriver mcpserver.BrowserDriver
	if cfg.Browser.Enabled {
		mgr, err := browsertool.NewManager(ctx, browsertool.Config{
			Region:            cfg.Browser.Region,
			BrowserIdentifier: cfg.Browser.BrowserIdentifier,
			MaxSessions:       cfg.Browser.MaxSessions,
			SessionTimeoutSec: cfg.Browser.SessionTimeoutSec,
			IdleTimeout:       time.Duration(cfg.Browser.IdleTimeoutSec) * time.Second,
			NavTimeout:        time.Duration(cfg.Browser.NavTimeoutSec) * time.Second,
		})
		if err != nil {
			log.Action("InitBrowser").Fatal(err.Error())
		}
		defer mgr.Close()
		browserDriver = mgr
		log.Action("Browser").Info("stateful browser tool ENABLED (region=%s)", cfg.Browser.Region)
	}

	// MCP handler, gated by the fixed bearer-token list.
	bearer := auth.NewBearer(cfg.Auth.Tokens)
	if bearer.Enabled() {
		log.Action("Auth").Info("bearer-token auth ENABLED (%d token(s))", len(cfg.Auth.Tokens))
	} else {
		log.Action("Auth").Warn("NO tokens configured — MCP endpoint is OPEN")
	}
	mcpHandler := bearer.Middleware(mcpserver.NewHandler(searcher, fetcher, browserDriver))

	gs := grpcmux.NewServer(grpcmux.WithConfig(&cfg.Apis))
	gs.Handle(cfg.McpPath, mcpHandler)

	log.Action("Start").Info("bedrock-search MCP server: path=%s searchRegion=%s fetchRegion=%s",
		cfg.McpPath, cfg.Search.Region, cfg.Fetch.Region)
	gs.Start()
}

func applyDefaults(cfg *Config) {
	if cfg.McpPath == "" {
		cfg.McpPath = "/mcp"
	}
	if cfg.Search.Region == "" {
		cfg.Search.Region = defaultRegion
	}
	if cfg.Fetch.Region == "" {
		cfg.Fetch.Region = defaultRegion
	}
	if cfg.Fetch.BrowserIdentifier == "" {
		cfg.Fetch.BrowserIdentifier = "aws.browser.v1"
	}
	if cfg.Fetch.MaxConcurrent <= 0 {
		cfg.Fetch.MaxConcurrent = 3
	}
	if cfg.Fetch.SessionTimeoutSec < 60 {
		cfg.Fetch.SessionTimeoutSec = 120
	}
	if cfg.Fetch.SettleSeconds <= 0 {
		cfg.Fetch.SettleSeconds = 4
	}
	if cfg.Browser.Region == "" {
		cfg.Browser.Region = defaultRegion
	}
}
