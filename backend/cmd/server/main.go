// Package main is the long-running server entrypoint for bedrock-search.
//
// It loads configs/config.yaml, builds the bearer-gated MCP handler via the
// shared pkg/app package, and serves it on the common-go grpcmux server at
// /mcp (with /healthz, /metrics). The Lambda entrypoint (../../lambda) builds
// the exact same handler — the only difference is the transport.
//
// No LLM is involved on any tool path — search/fetch/browser are pure API/CDP.
package main

import (
	"context"

	"github.com/ti/common-go/config"
	"github.com/ti/common-go/grpcmux"
	"github.com/ti/common-go/log"

	"github.com/aws300/bedrock-search/backend/pkg/app"
)

// Config is the full server configuration (configs/config.yaml).
type Config struct {
	Apis    grpcmux.Config
	Search  app.SearchConfig  `yaml:"search"`
	Fetch   app.FetchConfig   `yaml:"fetch"`
	Browser app.BrowserConfig `yaml:"browser"`
	Auth    struct {
		Tokens []string `yaml:"tokens"`
	} `yaml:"auth"`
	McpPath string `yaml:"mcpPath"`
}

func main() {
	ctx := context.Background()

	var cfg Config
	if err := config.Init(ctx, "configs/config.yaml", &cfg); err != nil {
		log.Action("InitConfig").Fatal(err.Error())
	}
	if cfg.McpPath == "" {
		cfg.McpPath = "/mcp"
	}

	appCfg := app.Config{
		Search:  cfg.Search,
		Fetch:   cfg.Fetch,
		Browser: cfg.Browser,
		Tokens:  cfg.Auth.Tokens,
		// The long-running server keeps full (stateful) Streamable HTTP so the
		// browser tool's multi-call sessions work; Lambda overrides this.
		Stateless: false,
	}
	app.ApplyDefaults(&appCfg)

	handler, cleanup, err := app.Build(ctx, appCfg)
	if err != nil {
		log.Action("Init").Fatal(err.Error())
	}
	defer cleanup()

	gs := grpcmux.NewServer(grpcmux.WithConfig(&cfg.Apis))
	gs.Handle(cfg.McpPath, handler)

	log.Action("Start").Info("bedrock-search MCP server: path=%s searchRegion=%s fetchRegion=%s",
		cfg.McpPath, appCfg.Search.Region, appCfg.Fetch.Region)
	gs.Start()
}
