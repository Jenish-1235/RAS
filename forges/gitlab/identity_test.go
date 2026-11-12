package gitlab

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const ras = "https://ras.example.com"

// forge is a pretend GitLab: it publishes its keys and signs ID tokens.
type forge struct {
	t       *testing.T
	url     string
	key     *rsa.PrivateKey
	kid     string
	now     time.Time
	fetches int
	down    bool
}

func newForge(t *testing.T) *forge {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &forge{t: t, key: key, kid: "k1", now: time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.fetches++
		if f.down || r.URL.Path != "/oauth/discovery/keys" {
			http.Error(w, "away", http.StatusServiceUnavailable)
			return
		}
		public := f.key.PublicKey
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": f.kid, "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(public.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(public.E)).Bytes()),
		}}})
	}))
	t.Cleanup(server.Close)
	f.url = server.URL
	return f
}

func (f *forge) identity() *Identity {
	return NewIdentity(f.url, ras, func() time.Time { return f.now })
}

// claims is what a job on a protected main branch of platform/links gets.
func (f *forge) claims() map[string]any {
	return map[string]any{
		"iss": f.url, "aud": ras, "exp": f.now.Add(5 * time.Minute).Unix(), "nbf": f.now.Add(-5 * time.Second).Unix(),
		"project_id": "42", "project_path": "platform/links", "ref": "main", "ref_protected": "true", "user_login": "naima",
	}
}

// sign makes a token from claims with the forge's key, or with another one.
func (f *forge) sign(claims map[string]any, key *rsa.PrivateKey, alg string) string {
	f.t.Helper()
	part := func(v any) string {
		raw, err := json.Marshal(v)
		if err != nil {
			f.t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	signed := part(map[string]string{"alg": alg, "kid": f.kid, "typ": "JWT"}) + "." + part(claims)
	sum := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		f.t.Fatal(err)
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func TestAJobOnAProtectedBranchProvesItsProject(t *testing.T) {
	f := newForge(t)
	got, err := f.identity().Verify(context.Background(), f.sign(f.claims(), f.key, "RS256"))
	if err != nil {
		t.Fatal(err)
	}
	want := Pipeline{ProjectID: "42", Project: "platform/links", Ref: "main", Protected: true, User: "naima"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestATokenThatProvesNothingIsRefused(t *testing.T) {
	f := newForge(t)
	stranger, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	change := func(key string, value any) map[string]any {
		claims := f.claims()
		claims[key] = value
		return claims
	}
	valid := f.sign(f.claims(), f.key, "RS256")
	parts := strings.Split(valid, ".")
	otherClaims := strings.Split(f.sign(change("project_path", "platform/payments"), stranger, "RS256"), ".")[1]

	cases := map[string]struct{ token, says string }{
		"signed by someone else":          {f.sign(f.claims(), stranger, "RS256"), "wasn't signed"},
		"claims swapped after signing":    {parts[0] + "." + otherClaims + "." + parts[2], "wasn't signed"},
		"an algorithm the token chose":    {f.sign(f.claims(), f.key, "none"), "RS256"},
		"issued by another GitLab":        {f.sign(change("iss", "https://gitlab.example.org"), f.key, "RS256"), "issued by"},
		"meant for another service":       {f.sign(change("aud", "https://vault.example.com"), f.key, "RS256"), "meant for"},
		"expired":                         {f.sign(change("exp", f.now.Add(-time.Minute).Unix()), f.key, "RS256"), "expired"},
		"without an expiry":               {f.sign(change("exp", 0), f.key, "RS256"), "expired"},
		"not valid yet":                   {f.sign(change("nbf", f.now.Add(time.Hour).Unix()), f.key, "RS256"), "isn't valid yet"},
		"naming no project":               {f.sign(change("project_path", ""), f.key, "RS256"), "project"},
		"without the project's number":    {f.sign(change("project_id", ""), f.key, "RS256"), "project"},
		"not a token at all":              {"glpat-something", "not an ID token"},
		"longer than any token should be": {strings.Repeat("a", maxToken) + ".b.c", "not an ID token"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := f.identity().Verify(context.Background(), c.token)
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("err = %v, want it to say %q", err, c.says)
			}
		})
	}
}

func TestABranchThatIsNotProtectedIsReportedAsSuch(t *testing.T) {
	f := newForge(t)
	claims := f.claims()
	claims["ref"], claims["ref_protected"] = "try-something", "false"
	got, err := f.identity().Verify(context.Background(), f.sign(claims, f.key, "RS256"))
	if err != nil || got.Protected {
		t.Fatalf("got %+v, %v; want an unprotected pipeline and no error", got, err)
	}
}

func TestAnAudienceMayBeAList(t *testing.T) {
	f := newForge(t)
	claims := f.claims()
	claims["aud"] = []string{"https://vault.example.com", ras + "/"}
	if _, err := f.identity().Verify(context.Background(), f.sign(claims, f.key, "RS256")); err != nil {
		t.Fatal(err)
	}
}

func TestKeysAreFetchedOnceAndSurviveGitLabBeingAway(t *testing.T) {
	f := newForge(t)
	id := f.identity()
	token := f.sign(f.claims(), f.key, "RS256")
	for range 3 {
		if _, err := id.Verify(context.Background(), token); err != nil {
			t.Fatal(err)
		}
	}
	if f.fetches != 1 {
		t.Fatalf("GitLab's keys were fetched %d times for three tokens, want once", f.fetches)
	}

	// The keys are old enough to refresh, and GitLab doesn't answer.
	f.down = true
	f.now = f.now.Add(keysFor + time.Minute)
	if _, err := id.Verify(context.Background(), f.sign(f.claims(), f.key, "RS256")); err != nil {
		t.Fatalf("err = %v, want the known key used while GitLab is away", err)
	}
}

func TestMadeUpKeyIDsDoNotBecomeAStreamOfRequests(t *testing.T) {
	f := newForge(t)
	id := f.identity()
	if _, err := id.Verify(context.Background(), f.sign(f.claims(), f.key, "RS256")); err != nil {
		t.Fatal(err)
	}
	f.kid = "made-up"
	bogus := f.sign(f.claims(), f.key, "RS256")
	f.kid = "k1"
	for range 5 {
		if _, err := id.Verify(context.Background(), bogus); err == nil {
			t.Fatal("a token with an unpublished key was accepted")
		}
	}
	if f.fetches != 1 {
		t.Fatalf("GitLab's keys were fetched %d times, want once: unknown key IDs must wait", f.fetches)
	}
}

func TestANewSigningKeyIsPickedUp(t *testing.T) {
	f := newForge(t)
	id := f.identity()
	if _, err := id.Verify(context.Background(), f.sign(f.claims(), f.key, "RS256")); err != nil {
		t.Fatal(err)
	}
	next, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f.key, f.kid = next, "k2"
	f.now = f.now.Add(refetchAfter + time.Second)
	if _, err := id.Verify(context.Background(), f.sign(f.claims(), f.key, "RS256")); err != nil {
		t.Fatalf("err = %v, want the rotated key fetched", err)
	}
}

func TestAGitLabThatIsDownIsAskedForItsKeysAtMostOnceAMinute(t *testing.T) {
	f := newForge(t)
	f.down = true
	id := f.identity()
	for range 5 {
		if _, err := id.Verify(context.Background(), f.sign(f.claims(), f.key, "RS256")); err == nil {
			t.Fatal("a token was taken while GitLab's keys couldn't be read")
		}
	}
	if f.fetches != 1 {
		t.Fatalf("GitLab was asked %d times in a moment, want once: every pipeline would wait for its own try", f.fetches)
	}
	f.down, f.now = false, f.now.Add(2*time.Minute)
	if _, err := id.Verify(context.Background(), f.sign(f.claims(), f.key, "RS256")); err != nil {
		t.Fatalf("a minute later, with GitLab back, the token was refused: %v", err)
	}
}
