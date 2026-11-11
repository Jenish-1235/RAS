package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/pkg/driver"
)

// sampleQuery asks for one aggregate row: no dimensions are selected, so
// Cloudflare folds every invocation that matches the filter into one group.
// Every value travels as a GraphQL variable, never as query text. The two
// verbs take the version's declaration and filter, or nothing for the whole
// Worker.
const sampleQuery = `query Sample($account: string!, $script: string!, %s$start: Time!, $end: Time!) {
  viewer {
    accounts(filter: {accountTag: $account}) {
      workersInvocationsAdaptive(limit: 1, filter: {scriptName: $script, %sdatetime_geq: $start, datetime_leq: $end}) {
        sum {
          requests
          errors
        }
        quantiles {
          wallTimeP95
        }
      }
    }
  }
}`

// Sample reads what one version of a Worker served over the last window from
// Cloudflare's GraphQL Analytics API. The token needs Account Analytics read.
// An empty version reads the whole Worker, whatever versions served it.
//
// ErrorRate counts invocations the Workers runtime marked as failed: an
// uncaught exception, an exceeded limit or an internal error. A 5xx response
// the Worker's own code returns is a successful invocation and is not counted.
//
// P95 is wall time: from the start of the invocation until no more JavaScript
// needs to run, which includes waiting on I/O and work in waitUntil.
//
// Cloudflare delivers these metrics with a delay and samples them, so a window
// of a few seconds can report no requests for a version that is serving. A
// version with no rows in the window is a zero Sample, not an error.
func (d *Driver) Sample(ctx context.Context, w driver.Workload, version string, window time.Duration) (driver.Sample, error) {
	if window <= 0 {
		return driver.Sample{}, fmt.Errorf("sample %s on Cloudflare: window %s must be positive", w.Service, window)
	}
	end := d.now().UTC()
	variables := map[string]string{
		"account": d.accountID,
		"script":  w.Service,
		"start":   end.Add(-window).Format(time.RFC3339),
		"end":     end.Format(time.RFC3339),
	}
	declaration, filter := "", ""
	if version != "" {
		variables["version"] = version
		declaration, filter = "$version: string!, ", "scriptVersion: $version, "
	}
	body, err := json.Marshal(map[string]any{
		"query":     fmt.Sprintf(sampleQuery, declaration, filter),
		"variables": variables,
	})
	if err != nil {
		return driver.Sample{}, fmt.Errorf("encode metrics query for %s: %w", w.Service, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.base+"/graphql", bytes.NewReader(body))
	if err != nil {
		return driver.Sample{}, fmt.Errorf("build metrics request for %s: %w", w.Service, err)
	}
	req.Header.Set("Authorization", "Bearer "+d.token)
	req.Header.Set("Content-Type", "application/json")

	res, err := d.client.Do(req)
	if err != nil {
		return driver.Sample{}, fmt.Errorf("sample %s on Cloudflare: %w", w.Service, err)
	}
	defer res.Body.Close()

	var answer struct {
		Data struct {
			Viewer struct {
				Accounts []struct {
					Rows []struct {
						Sum struct {
							Requests int64 `json:"requests"`
							Errors   int64 `json:"errors"`
						} `json:"sum"`
						Quantiles struct {
							WallTimeP95 float64 `json:"wallTimeP95"`
						} `json:"quantiles"`
					} `json:"workersInvocationsAdaptive"`
				} `json:"accounts"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&answer); err != nil {
		return driver.Sample{}, fmt.Errorf("sample %s on Cloudflare: status %d with an unreadable answer", w.Service, res.StatusCode)
	}
	// GraphQL reports a rejected query with status 200, so the errors array
	// decides, not only the status.
	if len(answer.Errors) > 0 {
		return driver.Sample{}, fmt.Errorf("sample %s on Cloudflare: %s", w.Service, answer.Errors[0].Message)
	}
	if res.StatusCode >= 300 {
		return driver.Sample{}, fmt.Errorf("sample %s on Cloudflare: status %d", w.Service, res.StatusCode)
	}

	accounts := answer.Data.Viewer.Accounts
	if len(accounts) == 0 || len(accounts[0].Rows) == 0 {
		return driver.Sample{}, nil
	}
	row := accounts[0].Rows[0]
	if row.Sum.Requests == 0 {
		return driver.Sample{}, nil
	}
	return driver.Sample{
		Requests:  row.Sum.Requests,
		ErrorRate: 100 * float64(row.Sum.Errors) / float64(row.Sum.Requests),
		// Cloudflare reports wall time quantiles in microseconds.
		P95: row.Quantiles.WallTimeP95 / 1000,
	}, nil
}
