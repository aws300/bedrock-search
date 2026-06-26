// Package gateway forwards `search` requests to an AWS Bedrock AgentCore Gateway
// MCP endpoint that fronts the managed Web Search Tool connector. Calls are
// SigV4-signed (service bedrock-agentcore, AWS_IAM authorizer) — no LLM involved.
//
// The request/response is MCP JSON-RPC (tools/call) over Streamable HTTP. We
// forward the query as-is and return the connector's content verbatim.
package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"

	"github.com/aws300/bedrock-search/backend/internal/awsauth"
)

const (
	acService         = "bedrock-agentcore"
	webSearchToolName = "web-search___WebSearch"
)

var (
	errNoJSONInSSE = errors.New("no JSON in SSE response")
	errWebSearch   = errors.New("websearch returned error")
)

// Client invokes the gateway's WebSearch tool.
type Client struct {
	url    string
	region string
	creds  *awsauth.Provider
	http   *http.Client
}

// Config configures the gateway client.
type Config struct {
	URL    string // gateway MCP endpoint (…/mcp)
	Region string // gateway region (us-east-1)
}

// New builds a gateway client.
func New(ctx context.Context, cfg Config) (*Client, error) {
	creds, err := awsauth.New(ctx, cfg.Region)
	if err != nil {
		return nil, err
	}
	return &Client{
		url:    cfg.URL,
		region: cfg.Region,
		creds:  creds,
		http:   &http.Client{Timeout: 60 * time.Second},
	}, nil
}

type jsonrpcReq struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type jsonrpcResp struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// toolResult mirrors the MCP CallToolResult we care about.
type toolResult struct {
	IsError bool `json:"isError"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

// Search forwards a query to the WebSearch tool and returns the raw result text
// (the connector returns a JSON string of {results:[...]}). maxResults is
// clamped to the connector's 1–25 range; 0 means use the connector default.
func (c *Client) Search(ctx context.Context, query string, maxResults int) (string, error) {
	args := map[string]any{"query": query}
	if maxResults > 0 {
		if maxResults > 25 {
			maxResults = 25
		}
		args["maxResults"] = maxResults
	}
	req := jsonrpcReq{
		JSONRPC: "2.0", ID: 1, Method: "tools/call",
		Params: map[string]any{"name": webSearchToolName, "arguments": args},
	}
	raw, err := c.invoke(ctx, req)
	if err != nil {
		return "", err
	}

	var rpc jsonrpcResp
	if err := json.Unmarshal(raw, &rpc); err != nil {
		return "", fmt.Errorf("decode rpc: %w", err)
	}
	if rpc.Error != nil {
		//nolint:err113 // passthrough of remote error message
		return "", fmt.Errorf("gateway error %d: %s", rpc.Error.Code, rpc.Error.Message)
	}
	var tr toolResult
	if err := json.Unmarshal(rpc.Result, &tr); err != nil {
		return "", fmt.Errorf("decode tool result: %w", err)
	}
	if tr.IsError {
		return "", fmt.Errorf("%w: %s", errWebSearch, firstText(tr))
	}
	return firstText(tr), nil
}

func firstText(tr toolResult) string {
	for _, ct := range tr.Content {
		if ct.Type == "text" {
			return ct.Text
		}
	}
	return ""
}

// invoke SigV4-signs and POSTs a JSON-RPC request, returning the JSON-RPC
// response bytes (handling both application/json and text/event-stream).
func (c *Client) invoke(ctx context.Context, body jsonrpcReq) (json.RawMessage, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")

	creds, err := c.creds.Credentials(ctx)
	if err != nil {
		return nil, fmt.Errorf("creds: %w", err)
	}
	if err := signRequest(ctx, creds, httpReq, payload, c.region); err != nil {
		return nil, err
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("gateway request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		//nolint:err113 // passthrough of remote status body
		return nil, fmt.Errorf("gateway status %d: %s", resp.StatusCode, truncate(string(data), 300))
	}

	ct := resp.Header.Get("Content-Type")
	if strings.Contains(ct, "text/event-stream") {
		return extractSSEJSON(data)
	}
	return data, nil
}

// signRequest SigV4-signs an HTTP request with the given (already-read) payload.
func signRequest(ctx context.Context, creds aws.Credentials, req *http.Request, payload []byte, region string) error {
	hash := sha256Hex(payload)
	signer := v4.NewSigner()
	if err := signer.SignHTTP(ctx, creds, req, hash, acService, region, time.Now()); err != nil {
		return fmt.Errorf("sigv4 sign: %w", err)
	}
	return nil
}

// extractSSEJSON pulls the first JSON object out of an SSE "data:" stream.
func extractSSEJSON(data []byte) (json.RawMessage, error) {
	for line := range strings.SplitSeq(string(data), "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
		if !ok {
			continue
		}
		payload := strings.TrimSpace(rest)
		if payload != "" && payload != "[DONE]" {
			return json.RawMessage(payload), nil
		}
	}
	return nil, errNoJSONInSSE
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
