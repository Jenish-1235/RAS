// Package cloudflare moves traffic between versions of a Cloudflare Worker.
//
// It creates a deployment that names the versions and their percentages,
// which is how Workers does gradual rollouts. A workload's service is the
// Worker's script name, and a version is a Workers version ID.
//
// It also reads each version's requests, errors and latency from Cloudflare's
// GraphQL Analytics API, so a stage on this target can run checks.
//
// And it turns a build into a version: Pack, run in CI, puts a Worker's
// bundle and settings in one archive, and Prepare uploads that archive
// without deploying it. The pipeline holds no Cloudflare credential.
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/Jenish-1235/ras/pkg/driver"
)

const (
	api     = "https://api.cloudflare.com/client/v4"
	timeout = 15 * time.Second
	// uploadTimeout is for calls that carry a bundle or a bucket of assets,
	// which can take longer than any other call should be allowed to.
	uploadTimeout = 2 * time.Minute
)

// Driver deploys to the Workers of one Cloudflare account.
type Driver struct {
	accountID string
	token     string
	base      string
	client    *http.Client
	uploads   *http.Client
	now       func() time.Time
}

// New returns a driver for an account. The token needs Workers Scripts edit.
func New(accountID, token string) *Driver {
	return &Driver{
		accountID: accountID,
		token:     token,
		base:      api,
		client:    &http.Client{Timeout: timeout},
		uploads:   &http.Client{Timeout: uploadTimeout},
		now:       time.Now,
	}
}

type version struct {
	ID         string `json:"version_id"`
	Percentage int    `json:"percentage"`
}

// Apply creates a deployment with the split. Creating the same deployment
// twice leaves the same traffic, so a retry is safe.
func (d *Driver) Apply(ctx context.Context, w driver.Workload, s driver.Split) error {
	if s.Stable == "" && s.Candidate == "" {
		return &driver.Kept{Detail: "a Worker can't be taken down by a release"}
	}
	versions := []version{{ID: s.Stable, Percentage: 100 - s.Weight}, {ID: s.Candidate, Percentage: s.Weight}}
	switch {
	case s.Candidate == "" || s.Weight == 0 || s.Candidate == s.Stable:
		// The same version twice is one version with all the traffic.
		versions = []version{{ID: s.Stable, Percentage: 100}}
	case s.Weight == 100:
		versions = []version{{ID: s.Candidate, Percentage: 100}}
	}
	body, err := json.Marshal(map[string]any{
		"strategy":    "percentage",
		"versions":    versions,
		"annotations": map[string]string{"workers/message": "Set by RAS"},
	})
	if err != nil {
		return fmt.Errorf("encode deployment for %s: %w", w.Service, err)
	}

	endpoint := fmt.Sprintf("%s/accounts/%s/workers/scripts/%s/deployments", d.base, url.PathEscape(d.accountID), url.PathEscape(w.Service))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build deployment request for %s: %w", w.Service, err)
	}
	req.Header.Set("Authorization", "Bearer "+d.token)
	req.Header.Set("Content-Type", "application/json")

	res, err := d.client.Do(req)
	if err != nil {
		return fmt.Errorf("deploy %s to Cloudflare: %w", w.Service, err)
	}
	defer res.Body.Close()

	var answer struct {
		Success bool `json:"success"`
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&answer); err != nil {
		return fmt.Errorf("deploy %s to Cloudflare: status %d with an unreadable answer", w.Service, res.StatusCode)
	}
	if res.StatusCode >= 300 || !answer.Success {
		if len(answer.Errors) > 0 {
			return fmt.Errorf("deploy %s to Cloudflare: %s (code %d)", w.Service, answer.Errors[0].Message, answer.Errors[0].Code)
		}
		return fmt.Errorf("deploy %s to Cloudflare: status %d", w.Service, res.StatusCode)
	}
	return nil
}
