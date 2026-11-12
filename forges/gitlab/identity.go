// Package gitlab connects RAS to a GitLab instance.
//
// Identity lets a pipeline prove who it is without a stored secret. A job
// asks GitLab for an ID token: a short-lived statement, signed by GitLab,
// of which project and branch the job runs for. RAS checks the signature
// against the keys that GitLab publishes, so nothing has to be copied into
// GitLab's variables and there is nothing there to leak.
package gitlab

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	maxToken = 16 << 10
	// keysFor is how long fetched keys are used before they are fetched again.
	keysFor = 10 * time.Minute
	// refetchAfter keeps tokens with made-up key IDs from turning into a
	// stream of requests to GitLab.
	refetchAfter = time.Minute
	// leeway is how far the two clocks may disagree.
	leeway = 30 * time.Second
)

// Pipeline is what a job has proved about itself.
type Pipeline struct {
	ProjectID string // the project's number, which never changes and is never reused
	Project   string // its full path today, such as "platform/links"; a path can be freed and taken by another project
	Ref       string // the branch or tag
	Protected bool   // whether GitLab protects that branch or tag
	User      string // who started the pipeline
}

// Identity checks ID tokens issued by one GitLab instance for one audience.
// It is safe for concurrent use.
type Identity struct {
	issuer, audience string
	client           *http.Client
	now              func() time.Time

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
	tried   time.Time // the last time the keys were asked for, whether GitLab answered or not
}

// NewIdentity returns a checker for tokens that the GitLab at url issued
// for audience, which is the address pipelines know RAS by.
func NewIdentity(url, audience string, now func() time.Time) *Identity {
	return &Identity{
		issuer: strings.TrimSuffix(url, "/"), audience: strings.TrimSuffix(audience, "/"),
		client: &http.Client{Timeout: 10 * time.Second}, now: now,
	}
}

// Verify returns what the token proves. It fails for a token that this
// GitLab didn't sign, that was issued for someone else, or that has expired.
func (i *Identity) Verify(ctx context.Context, token string) (Pipeline, error) {
	parts := strings.Split(token, ".")
	if len(token) > maxToken || len(parts) != 3 {
		return Pipeline{}, errors.New("not an ID token")
	}
	var header struct{ Alg, Kid string }
	if err := decode(parts[0], &header); err != nil {
		return Pipeline{}, fmt.Errorf("the token's header: %w", err)
	}
	// One algorithm, named here: a token must never get to choose how it is checked.
	if header.Alg != "RS256" {
		return Pipeline{}, fmt.Errorf("the token is signed with %q, and GitLab signs with RS256", header.Alg)
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Pipeline{}, errors.New("the token's signature can't be read")
	}
	key, err := i.key(ctx, header.Kid)
	if err != nil {
		return Pipeline{}, err
	}
	signed := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, signed[:], signature); err != nil {
		return Pipeline{}, errors.New("the token wasn't signed by this GitLab")
	}

	var claims struct {
		Iss          string   `json:"iss"`
		Aud          audience `json:"aud"`
		Exp          float64  `json:"exp"`
		Nbf          float64  `json:"nbf"`
		ProjectID    number   `json:"project_id"`
		ProjectPath  string   `json:"project_path"`
		Ref          string   `json:"ref"`
		RefProtected flag     `json:"ref_protected"`
		UserLogin    string   `json:"user_login"`
	}
	if err := decode(parts[1], &claims); err != nil {
		return Pipeline{}, fmt.Errorf("the token's claims: %w", err)
	}
	now := i.now()
	switch {
	case strings.TrimSuffix(claims.Iss, "/") != i.issuer:
		return Pipeline{}, fmt.Errorf("the token was issued by %q, not %s", claims.Iss, i.issuer)
	case !claims.Aud.has(i.audience):
		return Pipeline{}, fmt.Errorf("the token is meant for %v, not %s; set the job's id_tokens aud to RAS's address", []string(claims.Aud), i.audience)
	case claims.Exp == 0 || now.After(time.Unix(int64(claims.Exp), 0).Add(leeway)):
		return Pipeline{}, errors.New("the token has expired")
	case now.Add(leeway).Before(time.Unix(int64(claims.Nbf), 0)):
		return Pipeline{}, errors.New("the token isn't valid yet")
	case claims.ProjectID == "" || claims.ProjectPath == "":
		return Pipeline{}, errors.New("the token doesn't name a project")
	}
	return Pipeline{ProjectID: string(claims.ProjectID), Project: claims.ProjectPath, Ref: claims.Ref, Protected: bool(claims.RefProtected), User: claims.UserLogin}, nil
}

// key returns the public key with the given ID, fetching GitLab's keys when
// they are old or the ID is new.
func (i *Identity) key(ctx context.Context, id string) (*rsa.PublicKey, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	age := i.now().Sub(i.fetched)
	if key, ok := i.keys[id]; ok && age < keysFor {
		return key, nil
	}
	if _, known := i.keys[id]; !known && i.keys != nil && age < refetchAfter {
		return nil, errors.New("the token is signed with a key this GitLab doesn't publish")
	}
	// Asked at most once a minute, answered or not: a GitLab that is down
	// must not make every pipeline wait for its own try.
	if i.now().Sub(i.tried) < refetchAfter {
		if key, ok := i.keys[id]; ok {
			return key, nil
		}
		return nil, errors.New("GitLab's signing keys couldn't be fetched a moment ago; try again in a minute")
	}
	i.tried = i.now()
	keys, err := i.fetch(ctx)
	if err != nil {
		// GitLab being away must not lock out pipelines whose key is already known.
		if key, ok := i.keys[id]; ok {
			return key, nil
		}
		return nil, fmt.Errorf("fetch GitLab's signing keys: %w", err)
	}
	i.keys, i.fetched = keys, i.now()
	if key, ok := keys[id]; ok {
		return key, nil
	}
	return nil, errors.New("the token is signed with a key this GitLab doesn't publish")
}

// fetch reads the keys GitLab signs ID tokens with.
func (i *Identity) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, i.issuer+"/oauth/discovery/keys", nil)
	if err != nil {
		return nil, err
	}
	res, err := i.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitLab answered %s", res.Status)
	}
	var set struct {
		Keys []struct{ Kty, Kid, N, E string }
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&set); err != nil {
		return nil, err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		n, errN := base64.RawURLEncoding.DecodeString(k.N)
		e, errE := base64.RawURLEncoding.DecodeString(k.E)
		if k.Kty != "RSA" || errN != nil || errE != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		exponent := 0
		for _, b := range e {
			exponent = exponent<<8 | int(b)
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: exponent}
	}
	if len(keys) == 0 {
		return nil, errors.New("GitLab published no RSA keys")
	}
	return keys, nil
}

// decode reads one base64url part of a token as JSON.
func decode(part string, into any) error {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// audience is a token's aud claim, which is one name or a list of them.
type audience []string

func (a *audience) UnmarshalJSON(raw []byte) error {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		*a = audience{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return err
	}
	*a = many
	return nil
}

func (a audience) has(want string) bool {
	for _, name := range a {
		if strings.TrimSuffix(name, "/") == want {
			return true
		}
	}
	return false
}

// number is a claim that holds a number, which GitLab writes as text.
type number string

func (n *number) UnmarshalJSON(raw []byte) error {
	*n = number(strings.Trim(string(raw), `"`))
	return nil
}

// flag is a claim that GitLab writes as the text "true" or "false".
type flag bool

func (f *flag) UnmarshalJSON(raw []byte) error {
	*f = flag(strings.Trim(string(raw), `"`) == "true")
	return nil
}
