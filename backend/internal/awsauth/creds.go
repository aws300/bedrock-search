// Package awsauth loads AWS credentials (via the default chain, which includes
// IRSA / EKS Pod Identity in-cluster) and exposes them for SigV4 signing.
package awsauth

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
)

// Provider wraps an aws.Config so callers can fetch fresh credentials per use
// (the underlying provider caches and refreshes IRSA tokens automatically).
type Provider struct {
	cfg aws.Config
}

// New loads AWS config for the given region using the default credential chain.
func New(ctx context.Context, region string) (*Provider, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}
	return &Provider{cfg: cfg}, nil
}

// Config returns the underlying aws.Config (for SDK clients).
func (p *Provider) Config() aws.Config { return p.cfg }

// Credentials retrieves current credentials for SigV4 signing.
func (p *Provider) Credentials(ctx context.Context) (aws.Credentials, error) {
	creds, err := p.cfg.Credentials.Retrieve(ctx)
	if err != nil {
		return aws.Credentials{}, fmt.Errorf("retrieve credentials: %w", err)
	}
	return creds, nil
}
