// Package config reads RAS's settings. It is the only package that reads
// the environment, and it holds the only secrets RAS ever loads: the target
// credentials, which go to the drivers and nowhere else.
package config

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
)

// Target is one place code runs.
type Target struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // "simulator", "cloudflare-workers" or "hosts"

	RequestsPerSecond float64 `json:"requestsPerSecond,omitempty"` // simulator

	AccountID string `json:"accountId,omitempty"` // cloudflare-workers
	TokenEnv  string `json:"tokenEnv,omitempty"`  // name of the variable holding the API token
	Token     string `json:"-"`                   // read from TokenEnv; never written anywhere

	Services json.RawMessage `json:"services,omitempty"` // hosts: how each service runs; the driver owns the shape
	// Domain is what a hosts target's public services are named under: vote
	// is reached at vote.<domain>. Without one, the target has one way in.
	Domain string `json:"domain,omitempty"`
	// Edge is where a hosts target's public way in reaches its machines
	// from, as addresses or ranges: what lets it keep internal services
	// away from the internet.
	Edge []string `json:"edge,omitempty"`

	// Provides says where this target keeps what its services share and RAS
	// doesn't release, by name: {"redis": "redis.internal:6379"}.
	Provides map[string]string `json:"provides,omitempty"`
}

// Actor is someone who may call RAS, known by the SHA-256 of their token.
type Actor struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`             // "person", "agent", "ci" or "host"
	Target      string `json:"target,omitempty"` // host: the hosts target it belongs to
	TokenSHA256 string `json:"tokenSha256"`
}

// File is the settings file. Services and the path stay raw: their shape
// belongs to the engine, which the wiring decodes them into.
type File struct {
	Listen    string `json:"listen"`
	Ledger    string `json:"ledger"`
	Builds    string `json:"builds,omitempty"`    // folder for builds handed to RAS; next to the ledger when left out
	PublicURL string `json:"publicUrl,omitempty"` // where hosts and pipelines reach RAS, such as https://ras.example.com
	CLI       string `json:"cli,omitempty"`       // folder of ras binaries to offer at /cli/, so pipelines and hosts can fetch one

	Forge    *Forge          `json:"forge,omitempty"`
	Chat     *Chat           `json:"chat,omitempty"`
	Targets  []Target        `json:"targets"`
	Path     json.RawMessage `json:"path,omitempty"` // the stages a service goes through when it names none; the engine owns the shape
	Services json.RawMessage `json:"services,omitempty"`
	Actors   []Actor         `json:"actors"`
}

// Forge is where the code lives and its pipelines run. A pipeline of a
// project named here proves who it is with an ID token from the forge, so it
// needs no RAS token of its own.
type Forge struct {
	Kind     string    `json:"kind"` // gitlab
	URL      string    `json:"url"`  // such as https://gitlab.example.com
	Projects []Project `json:"projects"`
}

// Chat is the channel RAS tells what happens to releases: one that starts,
// waits for approval, is rolled back or goes live.
type Chat struct {
	Kind string `json:"kind"` // slack: an incoming webhook, which Mattermost takes too
	// WebhookEnv names the environment variable that holds the webhook's
	// address. Whoever has that address can post, so it is never in the file.
	WebhookEnv string `json:"webhookEnv"`
	Webhook    string `json:"-"`
}

// Project is one project of the forge and the services its pipelines may
// release. It is known by its ID: a path can be freed and taken by another
// project, and an ID can't.
type Project struct {
	ID       string   `json:"id"`       // the project's number on the forge
	Path     string   `json:"path"`     // what people call it, such as "platform/links"; only a label
	Services []string `json:"services"` // such as ["links"]
}

// Load reads the settings file and the secrets it points to.
func Load(path string) (File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return File{}, fmt.Errorf("read settings: %w", err)
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return File{}, fmt.Errorf("settings file %s: %w", path, err)
	}
	if f.Listen == "" {
		f.Listen = "127.0.0.1:7300"
	}
	if f.Ledger == "" {
		f.Ledger = "ras-ledger.jsonl"
	}
	if f.Builds == "" {
		f.Builds = filepath.Join(filepath.Dir(f.Ledger), "builds")
	}
	for i, t := range f.Targets {
		if t.TokenEnv == "" {
			continue
		}
		f.Targets[i].Token = os.Getenv(t.TokenEnv)
		if f.Targets[i].Token == "" {
			return File{}, fmt.Errorf("target %s: set %s to its API token", t.Name, t.TokenEnv)
		}
	}
	if c := f.Chat; c != nil {
		c.Webhook = os.Getenv(c.WebhookEnv)
		if address, err := url.Parse(c.Webhook); c.Kind != "slack" || err != nil || (address.Scheme != "https" && address.Scheme != "http") || address.Host == "" {
			return File{}, fmt.Errorf("chat: its kind is slack, and %s holds the address of the channel's incoming webhook", c.WebhookEnv)
		}
	}
	return f, nil
}

// Client is where the CLI finds a running RAS and who it calls as. Commit is
// the commit a pipeline is building, when it says so. MayRelease is whether
// the pipeline runs on the default branch and the forge protects it.
type Client struct {
	URL        string
	Token      string
	Commit     string
	MayRelease bool
	// Job is the pipeline job that is running, when there is one. It makes
	// each run's version its own, so a job can be run again for the same commit.
	Job string
	// Before is the commit this pipeline's changes are measured from: the
	// one before the push, or where a merge request branched off.
	Before string
}

// ForgeTokenFromEnv reads GITLAB_TOKEN: a person's own token for the forge,
// used from their machine to point a project at RAS. RAS is never sent it.
func ForgeTokenFromEnv() (string, error) {
	token := os.Getenv("GITLAB_TOKEN")
	if token == "" {
		return "", fmt.Errorf("set GITLAB_TOKEN to a token of yours that may change the project's settings (the api scope, as a Maintainer); it is used from this machine and never sent to RAS")
	}
	return token, nil
}

// Host is where a host's agent finds RAS and the token that says which host it is.
type Host struct {
	URL   string
	Token string
}

// Secure reports why a token must not be sent to address, or nil when it
// may: over HTTPS, or over plain HTTP only to this machine itself, where
// nothing is on the way to read it.
func Secure(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%q isn't an address such as https://ras.example.com", address)
	}
	if u.Scheme == "https" {
		return nil
	}
	if ip := net.ParseIP(u.Hostname()); u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())) {
		return nil
	}
	return fmt.Errorf("%s isn't HTTPS, and a token sent there can be read on the way: use https://, or http:// only to this machine", address)
}

// HostFromEnv reads RAS_URL and RAS_AGENT_TOKEN.
func HostFromEnv() (Host, error) {
	h := Host{URL: os.Getenv("RAS_URL"), Token: os.Getenv("RAS_AGENT_TOKEN")}
	if h.URL == "" || h.Token == "" {
		return Host{}, fmt.Errorf("set RAS_URL to where RAS listens and RAS_AGENT_TOKEN to this host's token")
	}
	if err := Secure(h.URL); err != nil {
		return Host{}, fmt.Errorf("RAS_URL: %w", err)
	}
	return h, nil
}

// ClientFromEnv reads RAS_URL and RAS_TOKEN. In a pipeline that has no
// token of its own, RAS_ID_TOKEN is the job's ID token from the forge.
func ClientFromEnv() (Client, error) {
	c := Client{URL: os.Getenv("RAS_URL"), Token: os.Getenv("RAS_TOKEN"), Commit: os.Getenv("CI_COMMIT_SHA")}
	c.Job = os.Getenv("CI_JOB_ID")
	if c.Before = os.Getenv("CI_MERGE_REQUEST_DIFF_BASE_SHA"); c.Before == "" {
		c.Before = os.Getenv("CI_COMMIT_BEFORE_SHA")
	}
	branch := os.Getenv("CI_COMMIT_BRANCH")
	c.MayRelease = branch != "" && branch == os.Getenv("CI_DEFAULT_BRANCH") && os.Getenv("CI_COMMIT_REF_PROTECTED") == "true"
	if c.URL == "" {
		c.URL = "http://127.0.0.1:7300"
	}
	if c.Token == "" {
		c.Token = os.Getenv("RAS_ID_TOKEN")
	}
	if c.Token == "" {
		return Client{}, fmt.Errorf("set RAS_TOKEN to your token (`ras token` makes one), or in a pipeline give the job an ID token named RAS_ID_TOKEN")
	}
	if err := Secure(c.URL); err != nil {
		return Client{}, fmt.Errorf("RAS_URL: %w", err)
	}
	return c, nil
}

// Cluster is what the agent that runs inside a Kubernetes cluster is
// started with: where the cluster's API answers, where RAS is, and the
// one-time code a person gave it to join with.
type Cluster struct {
	API      string
	RAS      string
	JoinCode string
}

// ClusterFromEnv reads what a cluster gives every pod
// (KUBERNETES_SERVICE_HOST and KUBERNETES_SERVICE_PORT), RAS_URL, and
// RAS_JOIN_CODE, which is needed only the first time.
func ClusterFromEnv() (Cluster, error) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	c := Cluster{RAS: os.Getenv("RAS_URL"), JoinCode: os.Getenv("RAS_JOIN_CODE")}
	if host == "" || port == "" || c.RAS == "" {
		return Cluster{}, fmt.Errorf("this agent runs as a pod of a cluster, with RAS_URL set to where RAS listens")
	}
	if err := Secure(c.RAS); err != nil {
		return Cluster{}, fmt.Errorf("RAS_URL: %w", err)
	}
	c.API = "https://" + net.JoinHostPort(host, port)
	return c, nil
}
