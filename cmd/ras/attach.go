package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/forges/gitlab"
	"github.com/Jenish-1235/ras/internal/config"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/manifest"
	"github.com/Jenish-1235/ras/internal/plan"
)

// proposed is the branch RAS puts drafted manifests on.
const proposed = "ras/describe-services"

// terminal is where a person answers RAS's questions, and whether a person
// is there: only when standard input is a terminal. A pipeline or an agent
// gets every question in the merge request instead.
var terminal = func() (io.Reader, bool) {
	info, err := os.Stdin.Stat()
	return os.Stdin, err == nil && info.Mode()&os.ModeCharDevice != 0
}

// errStopped is a person stopping partway through RAS's questions.
var errStopped = errors.New("you stopped before the last question, so nothing was sent anywhere: no branch and no merge request")

// runAttach is `ras attach`: put a repository under RAS in one step. It
// tells RAS which services the checkout's manifests describe and makes the
// project's pipeline RAS's. How each service runs is not said here: every
// build brings that with it, from the manifest of its own commit.
//
// A repository that describes no service yet gets a merge request with a
// drafted manifest for each, and nothing else is changed: its pipeline
// stays its own until its people have reviewed and merged what RAS wrote.
func runAttach(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("attach", flag.ContinueOnError)
	dir := flags.String("dir", ".", "a checkout of the repository")
	only := flags.String("stages", "", "the stages of the platform's path these services go through, separated by commas, when not all of them")
	reason := flags.String("reason", "", "why, when an agent attaches under a grant")
	draft := flags.Bool("draft", false, "open a merge request with a manifest for each service that has none, in a repository that already describes some")
	if err := flags.Parse(args); err != nil {
		return err
	}
	settings, err := config.ClientFromEnv()
	if err != nil {
		return err
	}
	token, err := config.ForgeTokenFromEnv()
	if err != nil {
		return err
	}
	repo := os.DirFS(*dir)
	found, err := manifest.Find(repo)
	if err != nil {
		return err
	}
	forge, err := trusted(ctx, client{settings, out})
	if err != nil {
		return err
	}
	projectPath, err := remote(ctx, *dir, forge)
	if err != nil {
		return err
	}
	projects := gitlab.Projects{URL: forge, Token: token}
	project, err := projects.Find(ctx, projectPath)
	if err != nil {
		return err
	}

	// Only what RAS can build is worth proposing: a draft with no
	// Dockerfile behind it describes nothing. It is said, never dropped
	// without a word.
	all, read := plan.Drafts(repo, path.Base(project.Path))
	drafts := slices.DeleteFunc(all, func(d plan.Draft) bool {
		unbuildable := d.Manifest.Build.Dockerfile == "" && d.Manifest.Image == ""
		if unbuildable {
			read = append(read, fmt.Sprintf("%s (%s): RAS found no Dockerfile for it, so it can't build or release it. Add one, then run ras attach -draft.", d.Manifest.Service, d.Dir))
		}
		return unbuildable
	})
	for _, line := range read {
		if strings.Contains(line, "can't build or release it") {
			fmt.Fprintf(out, "Not drafted: %s\n", line)
		}
	}
	switch {
	case len(found) == 0 && len(drafts) == 0:
		return fmt.Errorf("RAS found no service in %s: no %s and no Dockerfile", project.Path, manifest.File)
	case len(found) == 0 || (*draft && len(drafts) > 0):
		opened, err := request(ctx, out, client{settings, out}, projects, project, drafts, read)
		if err != nil || !opened {
			return err
		}
	case len(drafts) > 0:
		fmt.Fprintf(out, "%s without a %s, so not attached: %s. `ras attach -draft` opens a merge request with one for each.\n\n", count(len(drafts), "folder"), manifest.File, strings.Join(drafted(drafts), ", "))
	}
	if len(found) == 0 {
		fmt.Fprintf(out, "\nNothing is attached yet and the project's pipeline is untouched. Merge it, pull, and run `ras attach` again.\n")
		return nil
	}

	origin := &engine.Origin{ID: project.ID, Path: project.Path}
	var stagesOf []string
	if *only != "" {
		stagesOf = strings.Split(*only, ",")
	}
	services := make([]engine.Service, len(found))
	for i, s := range found {
		services[i] = engine.Service{Name: s.Service, Origin: origin, Stages: stagesOf}
		// The name it asks to be reached by, so RAS refuses a taken one now.
		if s.Listens.Public || s.Listens.Internal {
			services[i].Host, services[i].Internal = cmp.Or(s.Listens.Host, s.Service), s.Listens.Internal
		}
	}
	var reply struct{ Services []engine.Service }
	in := map[string]any{"services": services, "reason": *reason}
	if err := (client{settings, out}).call(ctx, http.MethodPost, "/api/attachments", in, &reply); err != nil {
		return err
	}
	fmt.Fprintf(out, "Attached %s to RAS: %s, released along %s.\n\n", project.Path, count(len(services), "service"), strings.Join(stages(reply.Services), ", "))
	for _, s := range reply.Services {
		fmt.Fprintf(out, "  %-26s reached on port %d of each machine\n", s.Name, s.Port)
	}
	manifests := make([]manifest.Manifest, len(found))
	for i, f := range found {
		manifests[i] = f.Manifest
	}
	if secrets := placed(manifests, project.ID); len(secrets) > 0 {
		fmt.Fprintf(out, "\nBefore its first release, put each of these on every machine of its stages; a release is refused where one is missing:\n")
		for _, line := range secrets {
			fmt.Fprintf(out, "  %s\n", line)
		}
	}

	address := strings.TrimSuffix(settings.URL, "/") + "/forge/gitlab/pipeline.yml"
	if err := projects.UsePipeline(ctx, project, address); err != nil {
		return fmt.Errorf("RAS has the services, but the project still runs its old pipeline: %w. In the project's CI/CD settings, set the CI/CD configuration file to %s", err, address)
	}
	if project.PipelinesOff {
		fmt.Fprintf(out, "\nThe project's CI/CD was switched off, so RAS switched it on, for the project's members only.")
	}
	fmt.Fprintf(out, "\nThe project's pipeline is now RAS's. The next push to its default branch is checked, built and released.\n")
	return nil
}

// request opens the merge request that gives each drafted service its
// manifest, and says where it is and what in it is still to be decided.
// A person at a terminal is first asked what RAS knows the answers to, and
// their answers are in it with their name. What RAS read of the repository
// as a whole comes first: it belongs to no one service.
func request(ctx context.Context, out io.Writer, ras client, projects gitlab.Projects, project gitlab.Project, drafts []plan.Draft, read []string) (opened bool, err error) {
	open, err := projects.Opened(ctx, project, proposed)
	if err != nil {
		return false, err
	}
	if open != "" {
		fmt.Fprintf(out, "A merge request with the manifests RAS drafted is already open:\n  %s\n", open)
		return true, nil
	}
	var answered []string
	if in, person := terminal(); person {
		if answered, err = settle(drafts, in, out); err != nil {
			return false, err
		}
	}
	drafts = slices.DeleteFunc(drafts, func(d plan.Draft) bool { return !d.Wanted() })
	if len(drafts) == 0 {
		fmt.Fprintf(out, "You left every drafted service out, so no merge request was opened.\n")
		return false, nil
	}
	proposal := gitlab.Proposal{Branch: proposed, Title: "Describe each service in a " + manifest.File, Files: map[string]string{}}
	var body strings.Builder
	fmt.Fprintf(&body, "RAS read this repository and drafted a `%s` for each service: what it is built from, what is checked before it is built, and where it listens.\n\n", manifest.File)
	fmt.Fprintf(&body, "From the merge on, RAS follows these files and guesses nothing, so review them like code. Until then nothing about this project changes.\n")
	if len(answered) > 0 {
		var view struct{ Me struct{ Name string } }
		if err := ras.call(ctx, http.MethodGet, "/api/state", nil, &view); err != nil {
			return false, err
		}
		fmt.Fprintf(&body, "\n### Answered when attaching\n")
		list(&body, "What "+cmp.Or(view.Me.Name, "the person who attached")+" answered, already written into the files", answered)
	}
	manifests := make([]manifest.Manifest, len(drafts))
	for i, d := range drafts {
		manifests[i] = d.Manifest
	}
	if secrets := placed(manifests, project.ID); len(secrets) > 0 {
		fmt.Fprintf(&body, "\n### Secrets a person puts on the machines\n")
		list(&body, "Before the first release, put each on every machine of its stages; a release is refused where one is missing", secrets)
	}
	if len(read) > 0 {
		fmt.Fprintf(&body, "\n### The repository\n")
		list(&body, "What RAS read, and what it left out", read)
	}
	for _, d := range drafts {
		content, err := d.Manifest.Write()
		if err != nil {
			return false, err
		}
		proposal.Files[d.File()] = string(content)
		fmt.Fprintf(&body, "\n### %s (`%s`)\n", d.Manifest.Service, d.File())
		list(&body, "What RAS guessed, and why", d.Guessed)
		list(&body, "What a person has to decide before merging", d.Asked())
	}
	proposal.Description = body.String()
	address, fresh, err := projects.Propose(ctx, project, proposal)
	if err != nil {
		return false, err
	}
	if !fresh {
		fmt.Fprintf(out, "A merge request with the manifests RAS drafted is already open:\n  %s\n", address)
		return true, nil
	}
	fmt.Fprintf(out, "%s in %s had no %s. RAS drafted one for each and opened a merge request:\n  %s\n\n", count(len(drafts), "service"), project.Path, manifest.File, address)
	for _, d := range drafts {
		fmt.Fprintf(out, "  %-26s %s\n", d.Manifest.Service, d.File())
		for _, ask := range d.Asked() {
			fmt.Fprintf(out, "      to decide: %s\n", ask)
		}
	}
	return true, nil
}

// settle asks a person at the terminal each question RAS can take an
// answer to there and then (one of its choices, or a value such as a
// path), once even when several drafts share it, and writes each answer
// into the drafts. Enter leaves a question for the merge request. It
// returns each question with the answer given. Nothing has been sent when
// it returns, so a person who stops partway changes nothing anywhere.
func settle(drafts []plan.Draft, in io.Reader, out io.Writer) ([]string, error) {
	var questions []plan.Question
	seen := map[string]bool{}
	for _, d := range drafts {
		for _, q := range d.Asks {
			if (len(q.Choices) > 0 || q.TakesValue()) && !seen[q.Text] {
				seen[q.Text] = true
				questions = append(questions, q)
			}
		}
	}
	if len(questions) == 0 {
		return nil, nil
	}
	// What a person picks from comes before what they type: which service
	// is the way in matters more than its health page.
	slices.SortStableFunc(questions, func(a, b plan.Question) int { return cmp.Compare(len(b.Choices), len(a.Choices)) })
	fmt.Fprintf(out, "RAS has %s it can ask you now. Press Enter on any to leave it for your team in the merge request.\n", count(len(questions), "question"))
	lines := bufio.NewScanner(in)
	var answered []string
	for _, q := range questions {
		given, err := reply(q, drafts, lines, out)
		if err != nil {
			return nil, err
		}
		if given == "" {
			continue
		}
		for i := range drafts {
			drafts[i].Asks = slices.DeleteFunc(drafts[i].Asks, func(asked plan.Question) bool { return asked.Text == q.Text })
		}
		answered = append(answered, fmt.Sprintf("%s **%s**", q.Text, given))
	}
	fmt.Fprintln(out)
	return answered, nil
}

// reply asks one question, writes a person's answer into the drafts and
// returns it, or "" when they left it for the team. An answer that can't
// be taken is asked again once, then left.
func reply(q plan.Question, drafts []plan.Draft, lines *bufio.Scanner, out io.Writer) (string, error) {
	fmt.Fprintf(out, "\n%s\n", q.Text)
	prompt := "Type it, or Enter to leave it: "
	if !q.TakesValue() {
		for i, c := range q.Choices {
			fmt.Fprintf(out, "  %d. %s\n", i+1, c.Answer)
		}
		prompt = fmt.Sprintf("Answer 1-%d, or Enter to leave it: ", len(q.Choices))
	}
	for range 2 {
		fmt.Fprint(out, prompt)
		if !lines.Scan() {
			if err := lines.Err(); err != nil {
				return "", err
			}
			return "", errStopped
		}
		given := strings.TrimSpace(lines.Text())
		switch n, err := strconv.Atoi(given); {
		case given == "":
			return "", nil
		case q.TakesValue():
			if err := q.Give(drafts, given); err != nil {
				fmt.Fprintf(out, "%v.\n", err)
				continue
			}
			return given, nil
		case err == nil && n >= 1 && n <= len(q.Choices):
			q.Choices[n-1].Apply(drafts)
			return q.Choices[n-1].Answer, nil
		}
		fmt.Fprintf(out, "%q isn't one of the answers.\n", given)
	}
	fmt.Fprintln(out, "Left for your team.")
	return "", nil
}

// placed lists the secrets a person must put on the machines before a
// service's first release, and where: those a machine doesn't make for
// itself. A machine keeps each under the project's GitLab ID, so services
// of one repository that name a secret share it.
func placed(manifests []manifest.Manifest, project string) []string {
	users := map[string][]string{}
	for _, m := range manifests {
		for _, key := range slices.Sorted(maps.Keys(m.Settings)) {
			if s := m.Settings[key]; s.Secret != "" && !s.Generate && !slices.Contains(users[s.Secret], m.Service) {
				users[s.Secret] = append(users[s.Secret], m.Service)
			}
		}
	}
	var lines []string
	for _, secret := range slices.Sorted(maps.Keys(users)) {
		lines = append(lines, fmt.Sprintf("%s (for %s): on a machine, the file /etc/ras/secrets/%s/%s, readable only by root; on a cluster, the key %s of the Secret ras-secrets in the namespace ras-%s", secret, strings.Join(users[secret], ", "), project, secret, secret, project))
	}
	return lines
}

// list writes a titled list in Markdown, or nothing when it is empty.
func list(to io.Writer, title string, lines []string) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(to, "\n%s:\n", title)
	for _, line := range lines {
		fmt.Fprintf(to, "- %s\n", line)
	}
}

// drafted names the services RAS drafted a manifest for.
func drafted(drafts []plan.Draft) []string {
	names := make([]string, len(drafts))
	for i, d := range drafts {
		names[i] = d.Manifest.Service
	}
	return names
}

// trusted asks RAS which GitLab it takes pipelines from. The person's own
// GitLab token is sent there and nowhere else: never to wherever a
// checkout's origin happens to point.
func trusted(ctx context.Context, ras client) (string, error) {
	var forge struct{ URL string }
	if err := ras.call(ctx, http.MethodGet, "/api/forge", nil, &forge); err != nil {
		return "", fmt.Errorf("RAS didn't say which GitLab it takes pipelines from, so your GitLab token was sent nowhere: %w", err)
	}
	if err := config.Secure(forge.URL); err != nil {
		return "", fmt.Errorf("the GitLab RAS takes pipelines from: %w", err)
	}
	return strings.TrimSuffix(forge.URL, "/"), nil
}

// remote returns the path of the checkout's project on forge. Its origin's
// address isn't repeated in an error, since it may hold credentials.
func remote(ctx context.Context, dir, forge string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	address, err := exec.CommandContext(ctx, "git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", fmt.Errorf("%s isn't a checkout with a remote called origin, so RAS can't tell which project it is", dir)
	}
	project, ok := gitlab.ProjectOn(forge, string(address))
	if !ok {
		return "", fmt.Errorf("the origin of %s isn't a project on %s, the GitLab RAS takes pipelines from, so your GitLab token was sent nowhere. Point origin at the project there (git remote set-url origin %s/<group>/<project>.git) and run ras attach again", dir, forge, forge)
	}
	return project, nil
}

// stages names the stages the first of the services goes through. Services
// attached together take the same path unless one says otherwise.
func stages(services []engine.Service) []string {
	if len(services) == 0 {
		return nil
	}
	names := make([]string, len(services[0].Path))
	for i, stage := range services[0].Path {
		names[i] = stage.Name
	}
	return names
}

// count writes a number of things: "1 service", "3 services".
func count(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}
