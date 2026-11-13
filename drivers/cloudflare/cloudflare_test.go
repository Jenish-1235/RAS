package cloudflare

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Jenish-1235/ras/pkg/driver"
)

func TestApplySendsTheSplitAsADeployment(t *testing.T) {
	cases := []struct {
		name  string
		split driver.Split
		want  string
	}{
		{"a canary names both versions", driver.Split{Stable: "v1", Candidate: "v2", Weight: 10},
			`[{"version_id":"v1","percentage":90},{"version_id":"v2","percentage":10}]`},
		{"full weight names only the new version", driver.Split{Stable: "v1", Candidate: "v2", Weight: 100},
			`[{"version_id":"v2","percentage":100}]`},
		{"a rollback names only the old version", driver.Split{Stable: "v1"},
			`[{"version_id":"v1","percentage":100}]`},
		{"the same version twice is one version", driver.Split{Stable: "v1", Candidate: "v1", Weight: 10},
			`[{"version_id":"v1","percentage":100}]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var path, auth string
			var body struct {
				Strategy string          `json:"strategy"`
				Versions json.RawMessage `json:"versions"`
			}
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path, auth = r.URL.Path, r.Header.Get("Authorization")
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				w.Write([]byte(`{"success":true}`))
			}))
			defer api.Close()

			d := New("acct", "secret")
			d.base = api.URL
			if err := d.Apply(context.Background(), driver.Workload{Service: "links"}, c.split); err != nil {
				t.Fatal(err)
			}
			if path != "/accounts/acct/workers/scripts/links/deployments" || auth != "Bearer secret" {
				t.Fatalf("called %s with %q", path, auth)
			}
			if body.Strategy != "percentage" || string(body.Versions) != c.want {
				t.Fatalf("versions = %s, want %s", body.Versions, c.want)
			}
		})
	}
}

func TestApplyReportsCloudflaresErrorWithoutTheToken(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"success":false,"errors":[{"code":10021,"message":"version not found"}]}`))
	}))
	defer api.Close()

	d := New("acct", "secret")
	d.base = api.URL
	err := d.Apply(context.Background(), driver.Workload{Service: "links"}, driver.Split{Stable: "v1"})
	if err == nil || !strings.Contains(err.Error(), "version not found") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v, want Cloudflare's message and no token", err)
	}
}
