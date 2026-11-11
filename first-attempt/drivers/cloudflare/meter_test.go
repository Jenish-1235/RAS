package cloudflare

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/pkg/driver"
)

var _ driver.Meter = (*Driver)(nil)

const versionID = "3f2a8b1c-0d4e-4f6a-9b7c-1e2d3c4b5a69"

func TestSampleAsksForOneVersionOverTheWindow(t *testing.T) {
	var path, auth string
	var body struct {
		Query     string            `json:"query"`
		Variables map[string]string `json:"variables"`
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		w.Write([]byte(`{"data":{"viewer":{"accounts":[{"workersInvocationsAdaptive":[]}]}},"errors":null}`))
	}))
	defer api.Close()

	d := New("acct", "secret")
	d.base = api.URL
	d.now = func() time.Time { return time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC) }
	if _, err := d.Sample(context.Background(), driver.Workload{Service: "links"}, versionID, 5*time.Minute); err != nil {
		t.Fatal(err)
	}

	if path != "/graphql" || auth != "Bearer secret" {
		t.Fatalf("called %s with %q", path, auth)
	}
	want := map[string]string{
		"account": "acct",
		"script":  "links",
		"version": versionID,
		"start":   "2026-11-10T11:55:00Z",
		"end":     "2026-11-10T12:00:00Z",
	}
	if len(body.Variables) != len(want) {
		t.Fatalf("variables = %v, want %v", body.Variables, want)
	}
	for name, value := range want {
		if body.Variables[name] != value {
			t.Errorf("variable %s = %q, want %q", name, body.Variables[name], value)
		}
	}
	for _, value := range want {
		if strings.Contains(body.Query, value) {
			t.Errorf("query text contains the input %q, want it only in variables", value)
		}
	}
	if !strings.Contains(body.Query, "scriptVersion: $version") {
		t.Errorf("query does not filter by version: %s", body.Query)
	}
}

func TestSampleWithoutAVersionAsksForTheWholeWorker(t *testing.T) {
	var body struct {
		Query     string            `json:"query"`
		Variables map[string]string `json:"variables"`
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		w.Write([]byte(`{"data":{"viewer":{"accounts":[{"workersInvocationsAdaptive":[{"sum":{"requests":300,"errors":3},"quantiles":{"wallTimeP95":20000}}]}]}},"errors":null}`))
	}))
	defer api.Close()

	d := New("acct", "secret")
	d.base = api.URL
	d.now = func() time.Time { return time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC) }
	got, err := d.Sample(context.Background(), driver.Workload{Service: "links"}, "", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	if want := (driver.Sample{Requests: 300, ErrorRate: 1, P95: 20}); got != want {
		t.Fatalf("sample = %+v, want %+v", got, want)
	}
	// An empty scriptVersion filter would match no version at all, so the
	// filter and its variable have to be gone, not empty.
	if strings.Contains(body.Query, "ersion") {
		t.Errorf("query still mentions a version: %s", body.Query)
	}
	want := map[string]string{"account": "acct", "script": "links", "start": "2026-11-10T11:55:00Z", "end": "2026-11-10T12:00:00Z"}
	if !reflect.DeepEqual(body.Variables, want) {
		t.Errorf("variables = %v, want %v", body.Variables, want)
	}
	if !strings.Contains(body.Query, "filter: {scriptName: $script, datetime_geq: $start, datetime_leq: $end}") {
		t.Errorf("query does not filter by script and window alone: %s", body.Query)
	}
}

func TestSampleMapsCloudflaresAnswer(t *testing.T) {
	cases := []struct {
		name string
		rows string
		want driver.Sample
	}{
		{"errors become a percentage and microseconds become milliseconds",
			`[{"sum":{"requests":200,"errors":5},"quantiles":{"wallTimeP95":131892}}]`,
			driver.Sample{Requests: 200, ErrorRate: 2.5, P95: 131.892}},
		{"a version without errors has a zero error rate",
			`[{"sum":{"requests":40,"errors":0},"quantiles":{"wallTimeP95":5000}}]`,
			driver.Sample{Requests: 40, P95: 5}},
		{"no rows for the version is zero requests",
			`[]`,
			driver.Sample{}},
		{"a row without requests is zero requests",
			`[{"sum":{"requests":0,"errors":0},"quantiles":{"wallTimeP95":0}}]`,
			driver.Sample{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Write([]byte(`{"data":{"viewer":{"accounts":[{"workersInvocationsAdaptive":` + c.rows + `}]}},"errors":null}`))
			}))
			defer api.Close()

			d := New("acct", "secret")
			d.base = api.URL
			got, err := d.Sample(context.Background(), driver.Workload{Service: "links"}, versionID, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("sample = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestSampleReportsCloudflaresErrorWithoutTheToken(t *testing.T) {
	cases := []struct {
		name   string
		status int
		answer string
		want   string
	}{
		{"a rejected query arrives with status 200", http.StatusOK,
			`{"data":null,"errors":[{"message":"unknown field scriptVersion"}]}`, "unknown field scriptVersion"},
		{"a refused token carries Cloudflare's message", http.StatusForbidden,
			`{"data":null,"errors":[{"message":"not authorized for that account"}]}`, "not authorized for that account"},
		{"a failure without a message names the status", http.StatusBadGateway,
			`{}`, "status 502"},
		{"an answer that is not JSON names the status", http.StatusServiceUnavailable,
			`<html>unavailable</html>`, "status 503"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				w.Write([]byte(c.answer))
			}))
			defer api.Close()

			d := New("acct", "secret")
			d.base = api.URL
			_, err := d.Sample(context.Background(), driver.Workload{Service: "links"}, versionID, time.Minute)
			if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "secret") {
				t.Fatalf("err = %v, want %q and no token", err, c.want)
			}
		})
	}
}

func TestSampleRejectsAWindowThatIsNotPositive(t *testing.T) {
	d := New("acct", "secret")
	d.base = "http://127.0.0.1:0"
	if _, err := d.Sample(context.Background(), driver.Workload{Service: "links"}, versionID, 0); err == nil {
		t.Fatal("err = nil, want an error for a zero window")
	}
}
