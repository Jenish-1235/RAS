package gitlab

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/Jenish-1235/ras/internal/manifest"
)

// The images the jobs RAS adds run in.
const (
	dockerImage = "docker:29-cli"
	shellImage  = "alpine:3.22"
)

// Run is one run of a project's pipeline.
type Run struct {
	Takes   []string // the services RAS takes from this project; one it doesn't know is built and not released
	RAS     string   // where the jobs reach RAS; their ID token is issued for it
	Release bool     // whether this run may release: it is on the protected default branch
}

// Render writes the pipeline for the services a run touches, as their
// manifests describe them: for each one its checks, then its build, then
// handing the build to RAS. The result is JSON, which GitLab reads as the
// YAML it is.
//
// Each service is its own chain of jobs, so a service whose checks fail
// holds back only itself. A run that may not release still builds, so a
// broken Dockerfile is found before the merge, but it pushes nothing and
// hands nothing over.
//
// A hand-over waits for those of the services it needs, released in the
// same run, to end. Each one follows its release to the end, and RAS holds
// back a stage until what the service needs is live there: a hand-over
// started early would hold a runner doing nothing, and enough of them
// would hold every runner while what they wait for never starts. When one
// it needs fails, it is skipped, and the next run releases it.
func Render(services []manifest.Located, run Run) ([]byte, error) {
	pipeline := job{"stages": []string{"verify", "build", "release"}}
	if len(services) == 0 {
		// GitLab refuses a pipeline with no jobs.
		pipeline["nothing to do"] = job{"stage": "verify", "image": shellImage,
			"script": []string{"echo 'No service changed in this push, so there is nothing to check or release.'"}}
	}
	released := map[string][]string{} // each service released in this run, and those of them it needs
	for _, service := range services {
		if u := (unit{service: service, run: run}); u.released() {
			released[service.Service] = nil
		}
	}
	for _, service := range services {
		if _, ok := released[service.Service]; ok {
			released[service.Service] = needed(service.Manifest, released)
		}
	}
	if circle := circular(released); circle != "" {
		return nil, fmt.Errorf("%s need each other, so neither could start first", circle)
	}
	for _, service := range services {
		u := unit{service: service, run: run, after: released[service.Service]}
		if u.released() && run.RAS == "" {
			return nil, errors.New("a pipeline that releases needs RAS's address")
		}
		u.addTo(pipeline)
	}
	// This runs as the child of the entry pipeline, and in a merge
	// request's pipeline GitLab adds no job without rules of its own: the
	// child would have no jobs, and GitLab would fail the merge request's
	// pipeline for it. So the child is always made, and every job is in it.
	pipeline["workflow"] = job{"rules": []job{{"when": "always"}}}
	for _, value := range pipeline {
		if j, ok := value.(job); ok && j["stage"] != nil {
			j["rules"] = []job{{"when": "on_success"}}
		}
	}
	return json.MarshalIndent(pipeline, "", "  ")
}

// needed lists the services of released that m needs live before it starts,
// by name: those it takes an address from and those it names in Needs.
func needed(m manifest.Manifest, released map[string][]string) []string {
	var names []string
	for _, s := range m.Settings {
		names = append(names, s.From)
	}
	names = append(names, m.Needs...)
	slices.Sort(names)
	return slices.DeleteFunc(slices.Compact(names), func(name string) bool {
		_, here := released[name]
		return !here || name == m.Service // a service may take its own address
	})
}

// circular returns two services that need each other, through any others,
// as "a and b", or "" when none do. GitLab would refuse such a pipeline in
// words of its own.
func circular(needs map[string][]string) string {
	const (
		unseen = iota
		open
		done
	)
	state := map[string]int{}
	var visit func(name string) string
	visit = func(name string) string {
		state[name] = open
		for _, next := range needs[name] {
			switch state[next] {
			case open:
				return next + " and " + name
			case unseen:
				if found := visit(next); found != "" {
					return found
				}
			}
		}
		state[name] = done
		return ""
	}
	for _, name := range slices.Sorted(maps.Keys(needs)) {
		if state[name] == unseen {
			if found := visit(name); found != "" {
				return found
			}
		}
	}
	return ""
}

// job is one job of a pipeline, or the pipeline itself: GitLab's keys and
// their values.
type job map[string]any

// unit is one service in one run: what its jobs are made from.
type unit struct {
	service manifest.Located
	run     Run
	after   []string // the services released in the same run that this one needs
}

// released reports whether this run hands the service's build to RAS: the
// run may release, and RAS takes the service from this project. A service
// RAS was never told about is only built.
func (u unit) released() bool {
	return u.run.Release && slices.Contains(u.run.Takes, u.service.Service)
}

// title names one of the service's jobs.
func (u unit) title(what string) string { return u.service.Service + " " + what }

// addTo puts the service's jobs in the pipeline: its checks, then its build
// once they pass, then the hand-over once it is built.
func (u unit) addTo(pipeline job) {
	checks := []string{}
	// In the order of their names, so the same manifest always makes the
	// same pipeline.
	for _, name := range slices.Sorted(maps.Keys(u.service.Checks)) {
		pipeline[u.title(name)] = u.check(u.service.Checks[name])
		checks = append(checks, u.title(name))
	}
	made, build := "build", u.buildOnly()
	switch {
	case u.service.Image != "":
		made, build = "pin", u.pin()
	case u.released():
		build = u.buildAndPush()
	}
	if u.released() {
		release := u.handOver()
		needs := []any{u.title(made)}
		for _, other := range u.after {
			needs = append(needs, job{"job": other + " release", "artifacts": false})
		}
		release["needs"] = needs
		pipeline[u.title("release")] = release
	}
	build["needs"] = checks
	pipeline[u.title(made)] = build
}

// pin fetches a ready-made image and keeps its digest for the release job.
// The digest is what gets released: a tag such as redis:7 can point at
// something else tomorrow. A run that may not release still fetches it, so
// a name that doesn't exist is found before the merge.
func (u unit) pin() job {
	image, file := quote(u.service.Image), u.images()[0].digestFile()
	return job{"stage": "build", "image": dockerImage, "artifacts": job{"paths": []string{file}}, "script": []string{
		"docker pull --quiet " + image,
		"docker inspect --format '{{index .RepoDigests 0}}' " + image + " > " + file,
	}}
}

// check is one of the manifest's checks as a job, run in the service's
// folder with what it needs beside it.
func (u unit) check(c manifest.Check) job {
	script := c.Run
	if u.service.Dir != "." {
		script = append([]string{"cd " + quote(u.service.Dir)}, script...)
	}
	j := job{"stage": "verify", "image": c.Image, "script": script}
	if len(c.Env) > 0 {
		j["variables"] = c.Env
	}
	var beside []job
	for _, b := range c.Beside {
		service := job{"name": b.Image, "alias": b.Name}
		if len(b.Env) > 0 {
			service["variables"] = b.Env
		}
		beside = append(beside, service)
	}
	if len(beside) > 0 {
		j["services"] = beside
	}
	return j
}

// image is one image a service's build makes: the service's own, or the
// one a job of it runs.
type image struct {
	under      string // where it sits below the project's image: "cart" or "cart/migrate"
	job        string // "" for the service itself
	dockerfile string // from the repository's root
	context    string // the folder the build may read, from the repository's root
}

// images lists what the service's build makes: its own image, then each
// job's. Each sits under the project's image by the service's name, and a
// job's under its service.
func (u unit) images() []image {
	s := u.service
	all := []image{{under: s.Service, dockerfile: s.Dockerfile(), context: s.Context()}}
	for _, name := range slices.Sorted(maps.Keys(s.Jobs)) {
		if len(s.Jobs[name].Command) > 0 {
			continue // it runs the service's own image; nothing more is built
		}
		all = append(all, image{under: path.Join(s.Service, name), job: name, dockerfile: s.JobDockerfile(name), context: s.Context()})
	}
	return all
}

// tag is where the image is pushed.
func (i image) tag() string {
	return fmt.Sprintf(`"$CI_REGISTRY_IMAGE/%s:$CI_COMMIT_SHORT_SHA"`, i.under)
}

// digestFile is the file the build leaves the image's digest in, at the
// repository's root.
func (i image) digestFile() string {
	return "image-" + strings.ReplaceAll(i.under, "/", "-") + ".txt"
}

// here works out the machine the job runs on, for the builds after it.
const here = `case "$(uname -m)" in aarch64|arm64) arch=arm64 ;; *) arch=amd64 ;; esac`

// build builds the image for the machine the job runs on, and says so: a
// Dockerfile that names a platform of its own when it isn't told one would
// otherwise build for a machine that isn't this one.
func (i image) build() string {
	return fmt.Sprintf(`docker build --file %s --build-arg "VERSION=$CI_COMMIT_SHORT_SHA" --build-arg "BUILDPLATFORM=linux/$arch" --build-arg TARGETOS=linux --build-arg "TARGETARCH=$arch" --tag %s %s`,
		quote(i.dockerfile), i.tag(), quote(i.context))
}

// buildOnly builds every image and pushes none.
func (u unit) buildOnly() job {
	script := []string{here}
	for _, i := range u.images() {
		script = append(script, i.build())
	}
	return job{"stage": "build", "image": dockerImage, "script": script}
}

// buildAndPush builds and pushes every image, and keeps each one's digest
// for the release job. The digest is what gets released: a tag can be moved
// after it was tested.
func (u unit) buildAndPush() job {
	script := []string{here, `echo "$CI_REGISTRY_PASSWORD" | docker login --username "$CI_REGISTRY_USER" --password-stdin "$CI_REGISTRY"`}
	var digests []string
	for _, i := range u.images() {
		script = append(script, i.build(), "docker push "+i.tag(),
			"docker inspect --format '{{index .RepoDigests 0}}' "+i.tag()+" > "+i.digestFile())
		digests = append(digests, i.digestFile())
	}
	return job{"stage": "build", "image": dockerImage, "script": script, "artifacts": job{"paths": digests}}
}

// handOver gives RAS the service's image and the image of each of its
// jobs, by digest, and follows the release. No secret is stored in GitLab:
// the job proves which project and branch it runs for, and RAS checks
// GitLab's signature.
func (u unit) handOver() job {
	all := u.images()
	release := fmt.Sprintf(`ras release -service %s -image "$(cat %s)"`, quote(u.service.Service), all[0].digestFile())
	for _, i := range all[1:] {
		release += fmt.Sprintf(` -part %s="$(cat %s)"`, i.job, i.digestFile())
	}
	return job{
		"stage": "release", "image": shellImage,
		"variables": job{"RAS_URL": u.run.RAS},
		"id_tokens": job{"RAS_ID_TOKEN": job{"aud": u.run.RAS}},
		"script": []string{
			`case "$(uname -m)" in aarch64) arch=arm64 ;; *) arch=amd64 ;; esac`,
			`wget -q -O /tmp/ras "$RAS_URL/cli/ras-linux-$arch"`,
			`want=$(wget -q -O - "$RAS_URL/cli/SHA256SUMS" | awk -v file="ras-linux-$arch" '$2 == file { print $1 }')`,
			`[ -n "$want" ] && [ "$(sha256sum < /tmp/ras | cut -d' ' -f1)" = "$want" ] || { echo "the ras program that was fetched does not match its checksum" >&2; exit 1; }`,
			`install -m 755 /tmp/ras /usr/local/bin/ras`,
			release + " -wait",
		},
	}
}

// Entry is the one pipeline every attached project shares. A project whose
// CI/CD configuration file is the address RAS serves this at has no
// pipeline file of its own: the first job reads the repository and writes
// the pipeline, and the second runs what it wrote.
//
// Only a run on a branch needs to prove itself, and only a protected one is
// believed. A merge request's run asks RAS for nothing but the program.
func Entry(ras string) []byte {
	return []byte(strings.ReplaceAll(entry, "{ras}", ras))
}

const entry = `# Served by RAS. Nobody writes or edits this: the plan job reads the
# repository and writes the pipeline that the run job then runs.
workflow:
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
    - if: $CI_COMMIT_BRANCH && $CI_OPEN_MERGE_REQUESTS
      when: never
    - if: $CI_COMMIT_BRANCH

stages: [plan, run]

plan:
  stage: plan
  image: ` + shellImage + `
  variables:
    RAS_URL: {ras}
    # Deep enough to hold the commit before this push, so RAS can tell which
    # services the push changed. When it can't, it treats them all as changed.
    GIT_DEPTH: "100"
  id_tokens:
    RAS_ID_TOKEN:
      aud: {ras}
  script:
    - apk add --quiet --no-cache git
    - case "$(uname -m)" in aarch64) arch=arm64 ;; *) arch=amd64 ;; esac
    - wget -q -O /tmp/ras "$RAS_URL/cli/ras-linux-$arch"
    - want=$(wget -q -O - "$RAS_URL/cli/SHA256SUMS" | awk -v file="ras-linux-$arch" '$2 == file { print $1 }')
    - test -n "$want" && test "$(sha256sum < /tmp/ras | cut -d' ' -f1)" = "$want" || { echo "the ras program that was fetched does not match its checksum" >&2; exit 1; }
    - install -m 755 /tmp/ras /usr/local/bin/ras
    - ras plan
    - ras plan -pipeline gitlab > pipeline.yml
  artifacts:
    paths: [pipeline.yml]

run:
  stage: run
  trigger:
    include:
      - artifact: pipeline.yml
        job: plan
    strategy: depend
`

// quote makes text safe as one word of a shell command.
func quote(text string) string {
	out := []byte{'\''}
	for i := 0; i < len(text); i++ {
		if text[i] == '\'' {
			out = append(out, `'\''`...)
			continue
		}
		out = append(out, text[i])
	}
	return string(append(out, '\''))
}
