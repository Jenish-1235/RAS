package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// scp is the short form of an SSH remote: git@gitlab.example.com:group/project.git.
var scp = regexp.MustCompile(`^[A-Za-z0-9._-]+@([A-Za-z0-9.-]+):(.+)$`)

// Remote reads a git remote's address into the GitLab it is on and the
// project's path there. A remote reached over SSH is taken to have its API
// on HTTPS at the same name. Credentials in the address are dropped.
func Remote(address string) (forge, project string, ok bool) {
	address = strings.TrimSpace(address)
	host, path, scheme := "", "", "https"
	if short := scp.FindStringSubmatch(address); short != nil {
		host, path = short[1], short[2]
	} else {
		u, err := url.Parse(address)
		if err != nil || u.Host == "" {
			return "", "", false
		}
		switch u.Scheme {
		case "http", "https":
			host, scheme = u.Host, u.Scheme
		case "ssh":
			host = u.Hostname() // the port is SSH's, not the API's
		default:
			return "", "", false
		}
		path = u.Path
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if path == "" {
		return "", "", false
	}
	return scheme + "://" + host, path, true
}

// Project is one project on a GitLab.
type Project struct {
	ID   string // its number, which never passes to another project
	Path string // what it is called, such as "platform/links"
}

// Projects reads and changes projects as one person: Token is that person's
// own, with the api scope. It is how a project is pointed at RAS from the
// person's machine, so RAS itself never holds a credential for the forge.
type Projects struct {
	URL   string // the GitLab's address
	Token string
}

// Find returns the project at path.
func (p Projects) Find(ctx context.Context, path string) (Project, error) {
	var found struct {
		ID   int64  `json:"id"`
		Path string `json:"path_with_namespace"`
	}
	if err := p.call(ctx, http.MethodGet, url.PathEscape(path), nil, &found); err != nil {
		return Project{}, err
	}
	return Project{ID: strconv.FormatInt(found.ID, 10), Path: found.Path}, nil
}

// UsePipeline makes the project's pipeline the one at address, which is
// RAS's, and makes the project's ID lead the subject of its ID tokens.
// GitLab refuses an ID token to a project at a path another project once
// held unless the ID leads, and the ID is what RAS knows a project by.
func (p Projects) UsePipeline(ctx context.Context, id, address string) error {
	return p.call(ctx, http.MethodPut, url.PathEscape(id), map[string]any{
		"ci_config_path":                   address,
		"ci_id_token_sub_claim_components": []string{"project_id", "ref_type", "ref"},
	}, nil)
}

// call asks GitLab's API about one project and decodes the answer into out.
func (p Projects) call(ctx context.Context, method, project string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(p.URL, "/")+"/api/v4/projects/"+project, body)
	if err != nil {
		return err
	}
	req.Header.Set("PRIVATE-TOKEN", p.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("can't reach GitLab at %s: %w", p.URL, err)
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("GitLab at %s refused the token; it needs the api scope", p.URL)
	case res.StatusCode == http.StatusForbidden:
		return fmt.Errorf("GitLab at %s won't let this token change the project; it needs the Maintainer role there", p.URL)
	case res.StatusCode == http.StatusNotFound:
		return fmt.Errorf("GitLab at %s shows this token no such project", p.URL)
	case res.StatusCode >= 300:
		return fmt.Errorf("GitLab at %s answered %s", p.URL, res.Status)
	case out == nil:
		return nil
	}
	return json.Unmarshal(raw, out)
}
