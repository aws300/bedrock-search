// Package sigv4ws dials a WebSocket whose upgrade request is signed with AWS
// SigV4. This is required to reach the AgentCore Browser automation stream
// (wss://bedrock-agentcore.<region>.amazonaws.com/browser-streams/.../automation),
// which speaks raw Chrome DevTools Protocol but gates the upgrade on SigV4.
//
// Go CDP libraries (chromedp, playwright-go) cannot inject custom headers on the
// WS upgrade, so we own the dial here and hand the live net.Conn to our minimal
// CDP client.
package sigv4ws

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/gobwas/ws"
)

// emptyPayloadHash is the SHA-256 of an empty body (SigV4 requires a payload hash).
const emptyPayloadHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// Dial signs a SigV4 request for the https-equivalent of wsURL and opens a
// WebSocket connection, returning the negotiated net.Conn. The caller speaks
// its own protocol (CDP) over the returned conn.
func Dial(
	ctx context.Context, wsURL, region, service string, creds aws.Credentials, timeout time.Duration,
) (net.Conn, error) {
	// SigV4 signs HTTP, so sign the https:// form, then dial wss://.
	httpsURL := strings.Replace(wsURL, "wss://", "https://", 1)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build sign request: %w", err)
	}

	signer := v4.NewSigner()
	if err := signer.SignHTTP(ctx, creds, req, emptyPayloadHash, service, region, time.Now()); err != nil {
		return nil, fmt.Errorf("sigv4 sign: %w", err)
	}

	// Carry the SigV4 headers onto the WS upgrade.
	hdr := ws.HandshakeHeaderHTTP(http.Header{
		"Authorization":        {req.Header.Get("Authorization")},
		"X-Amz-Date":           {req.Header.Get("X-Amz-Date")},
		"X-Amz-Security-Token": {req.Header.Get("X-Amz-Security-Token")},
		"X-Amz-Content-Sha256": {emptyPayloadHash},
		"User-Agent":           {"bedrock-search/1.0"},
	})

	dialer := ws.Dialer{
		Header:  hdr,
		Timeout: timeout,
	}

	conn, _, _, err := dialer.Dial(ctx, wsURL)
	if err != nil {
		return nil, fmt.Errorf("ws dial: %w", err)
	}
	return conn, nil
}
