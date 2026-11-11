package gitlab

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/Jenish-1235/ras/first-attempt/internal/plan"
)

// The images the jobs RAS adds run in.
const (
	dockerImage = "docker:29-cli"
	shellImage  = "alpine:3.22"
)

// Run is one run of a project's pipeline.
type Run struct {
	Service string   // what RAS calls the service, for a repository that is one service
	Takes   []string // the services RAS takes from this project; one it doesn't know is built and not released
	RAS     string   // where the jobs reach RAS; their ID token is issued for it
	Release bool     // whether this run may release: it is on the protected default branch
}

// Render writes the pipeline for the services a run touches: for each one
// its checks, then its build, then handing the build to RAS. The result is
// JSON, which GitLab reads as the YAML it is.
//
// Each service is its own chain of jobs, so a service whose checks fail
// holds back only itself. A run that may not release still builds, so a
// broken Dockerfile is found before the merge, but it pushes nothing and
// hands nothing over.
func Render(services []plan.Service, run Run) ([]byte, error) {
	pipeline := job{"stages": []string{"verify", "build", "release"}}
	if len(services) == 0 {
		// GitLab refuses a pipeline with no jobs.
		pipeline["nothing to do"] = job{"stage": "verify", "image": shellImage,
			"script": []string{"echo 'No service changed in this push, so there is nothing to check or release.'"}}
	}
	for _, service := range services {
		u := unit{service: service, run: run}
		if u.released() && (u.name() == "" || run.RAS == "") {
			return nil, errors.New("a pipeline that releases needs the service it builds and RAS's address")
		}
		u.addTo(pipeline)
	}
	return json.MarshalIndent(pipeline, "", "  ")
}

// job is one job of a pipeline, or the pipeline itself: GitLab's keys and
// their values.
type job map[string]any

// unit is one service in one run: what its jobs are made from.
type unit struct {
	service plan.Service
	run     Run
}

// name is what RAS calls the service: its folder's name, or, for a
// repository that is one service, the name RAS gave the run.
func (u unit) name() string {
	if u.service.Name != "" {
		return u.service.Name
	}
	return u.run.Service
}

// released reports whether this run hands the service's build to RAS: the
// run may release, and RAS takes the service from this project. A folder of
// the repository that RAS was never told is a service is only built.
func (u unit) released() bool {
	return u.run.Release && (u.service.Name == "" || slices.Contains(u.run.Takes, u.service.Name))
}

// title names one of the service's jobs. A repository that is one service
// needs no prefix.
func (u unit) title(what string) string {
	if u.service.Name == "" {
		return what
	}
	return u.service.Name + " " + what
}

// inFolder makes a job's commands run in the service's folder, which is
// also what the service is built from.
func (u unit) inFolder(j job) job {
	if u.service.Dir != "" && u.service.Dir != "." {
		j["script"] = append([]string{"cd " + quote(u.service.Dir)}, j["script"].([]string)...)
	}
	return j
}

// addTo puts the service's jobs in the pipeline: its checks, then its build
// once they pass, then the hand-over once it is built.
func (u unit) addTo(pipeline job) {
	p := u.service.Plan
	checks := []string{}
	for _, step := range p.Steps {
		pipeline[u.title(step.Name)] = u.inFolder(check(step))
		checks = append(checks, u.title(step.Name))
	}
	if p.Build == nil {
		pipeline[u.title("understand")] = cannotBuild(p.Unknown)
		return
	}
	build := u.buildOnly()
	if u.released() {
		build = u.buildAndPush()
		release := u.handOver()
		release["needs"] = []string{u.title("build")}
		pipeline[u.title("release")] = release
	}
	build["needs"] = checks
	pipeline[u.title("build")] = u.inFolder(build)
}

// check is one of the plan's checks as a job, with what it needs beside it.
// A check RAS can't trust must not pass: it says what to do and fails.
func check(step plan.Step) job {
	j := job{"stage": "verify", "image": step.Image, "script": step.Commands}
	if step.Blocked != "" {
		j["script"] = []string{"echo " + quote(step.Blocked), "exit 1"}
	}
	if len(step.Env) > 0 {
		j["variables"] = step.Env
	}
	var beside []job
	for _, backing := range step.Beside {
		b := job{"name": backing.Image, "alias": backing.Name}
		if len(backing.Env) > 0 {
			b["variables"] = backing.Env
		}
		beside = append(beside, b)
	}
	if len(beside) > 0 {
		j["services"] = beside
	}
	return j
}

// cannotBuild is the one job of a service RAS can't build. GitLab refuses a
// pipeline with no jobs, and such a service must not look as if all is well.
func cannotBuild(unknown []string) job {
	script := []string{"echo 'RAS read this and could not tell how to build it:'"}
	for _, gap := range unknown {
		script = append(script, "echo "+quote("- "+gap))
	}
	return job{"stage": "verify", "image": shellImage, "script": append(script, "exit 1")}
}

// image is one image a service's build makes: the service's own, or one of
// its parts.
type image struct {
	under      string // where it sits below the project's image: "", "cart", "migrate" or "cart/migrate"
	part       string // "" for the service
	dockerfile string
}

// images lists what the service's build makes: its own image, then its
// parts. In a repository of several services each sits under the project's
// image by its service's name, and a part under its service.
func (u unit) images() []image {
	b := u.service.Plan.Build
	all := []image{{under: u.service.Name, dockerfile: b.Dockerfile}}
	for _, part := range b.Parts {
		all = append(all, image{under: path.Join(u.service.Name, part.Name), part: part.Name, dockerfile: part.Dockerfile})
	}
	return all
}

// tag is where the image is pushed.
func (i image) tag() string {
	if i.under == "" {
		return `"$CI_REGISTRY_IMAGE:$CI_COMMIT_SHORT_SHA"`
	}
	return fmt.Sprintf(`"$CI_REGISTRY_IMAGE/%s:$CI_COMMIT_SHORT_SHA"`, i.under)
}

// digestFile is the file the build leaves the image's digest in.
func (i image) digestFile() string {
	if i.part == "" {
		return "image.txt"
	}
	return "image-" + i.part + ".txt"
}

func (i image) build() string {
	return fmt.Sprintf("docker build --file %s --build-arg \"VERSION=$CI_COMMIT_SHORT_SHA\" --tag %s .", quote(i.dockerfile), i.tag())
}

// buildOnly builds every image and pushes none.
func (u unit) buildOnly() job {
	var script []string
	for _, i := range u.images() {
		script = append(script, i.build())
	}
	return job{"stage": "build", "image": dockerImage, "script": script}
}

// buildAndPush builds and pushes every image, and keeps each one's digest
// for the release job. The digest is what gets released: a tag can be moved
// after it was tested.
func (u unit) buildAndPush() job {
	script := []string{`echo "$CI_REGISTRY_PASSWORD" | docker login --username "$CI_REGISTRY_USER" --password-stdin "$CI_REGISTRY"`}
	var digests []string
	for _, i := range u.images() {
		script = append(script, i.build(), "docker push "+i.tag(),
			"docker inspect --format '{{index .RepoDigests 0}}' "+i.tag()+" > "+i.digestFile())
		digests = append(digests, path.Join(u.service.Dir, i.digestFile()))
	}
	return job{"stage": "build", "image": dockerImage, "script": script, "artifacts": job{"paths": digests}}
}

// handOver gives RAS the service's image and every part, by digest, and
// follows the release. No secret is stored in GitLab: the job proves which
// project and branch it runs for, and RAS checks GitLab's signature.
func (u unit) handOver() job {
	at := func(i image) string { return path.Join(u.service.Dir, i.digestFile()) }
	all := u.images()
	release := fmt.Sprintf(`ras release -service %s -image "$(cat %s)"`, quote(u.name()), at(all[0]))
	for _, i := range all[1:] {
		release += fmt.Sprintf(` -part %s="$(cat %s)"`, i.part, at(i))
	}
	return job{
		"stage": "release", "image": shellImage,
		"variables": job{"RAS_URL": u.run.RAS},
		"id_tokens": job{"RAS_ID_TOKEN": job{"aud": u.run.RAS}},
		"script": []string{
			`case "$(uname -m)" in aarch64) arch=arm64 ;; *) arch=amd64 ;; esac`,
			`wget -q -O /usr/local/bin/ras "$RAS_URL/cli/ras-linux-$arch" && chmod +x /usr/local/bin/ras`,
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
    - wget -q -O /usr/local/bin/ras "$RAS_URL/cli/ras-linux-$arch" && chmod +x /usr/local/bin/ras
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
