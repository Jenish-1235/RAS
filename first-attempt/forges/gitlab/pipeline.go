package gitlab

import (
	"encoding/json"
	"errors"
	"fmt"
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
	Service string // the service this project's build belongs to
	RAS     string // where the jobs reach RAS; their ID token is issued for it
	Release bool   // whether this run may release: it is on the protected default branch
}

// Render writes a plan as a GitLab pipeline: the checks, then the build,
// then handing the build to RAS. The result is JSON, which GitLab reads as
// the YAML it is.
//
// A run that may not release still builds, so a broken Dockerfile is found
// before the merge, but it pushes nothing and hands nothing over.
func Render(p plan.Plan, run Run) ([]byte, error) {
	if run.Release && (run.Service == "" || run.RAS == "") {
		return nil, errors.New("a pipeline that releases needs the service it builds and RAS's address")
	}
	pipeline := job{"stages": []string{"verify", "build", "release"}}
	for _, step := range p.Steps {
		pipeline[step.Name] = check(step)
	}
	switch {
	case p.Build == nil:
		pipeline["understand"] = cannotBuild(p.Unknown)
	case run.Release:
		pipeline["build"], pipeline["release"] = buildAndPush(*p.Build), handOver(*p.Build, run)
	default:
		pipeline["build"] = buildOnly(*p.Build)
	}
	return json.MarshalIndent(pipeline, "", "  ")
}

// job is one job of a pipeline, or the pipeline itself: GitLab's keys and
// their values.
type job map[string]any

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
	for _, service := range step.Beside {
		s := job{"name": service.Image, "alias": service.Name}
		if len(service.Env) > 0 {
			s["variables"] = service.Env
		}
		beside = append(beside, s)
	}
	if len(beside) > 0 {
		j["services"] = beside
	}
	return j
}

// cannotBuild is the one job of a pipeline for a repository RAS can't build.
// GitLab refuses a pipeline with no jobs, and such a repository must not
// look as if all is well.
func cannotBuild(unknown []string) job {
	script := []string{"echo 'RAS read this repository and could not tell how to build it:'"}
	for _, gap := range unknown {
		script = append(script, "echo "+quote("- "+gap))
	}
	return job{"stage": "verify", "image": shellImage, "script": append(script, "exit 1")}
}

// image is one image a build makes: the service's own, or one of its parts.
type image struct {
	part       string // "" for the service
	dockerfile string
}

// images lists what a build makes: the service's image, then its parts.
func images(b plan.Build) []image {
	all := []image{{dockerfile: b.Dockerfile}}
	for _, part := range b.Parts {
		all = append(all, image{part: part.Name, dockerfile: part.Dockerfile})
	}
	return all
}

// tag is where the image is pushed: the project's own image for the
// service, and a name under it for a part.
func (i image) tag() string {
	if i.part == "" {
		return `"$CI_REGISTRY_IMAGE:$CI_COMMIT_SHORT_SHA"`
	}
	return fmt.Sprintf(`"$CI_REGISTRY_IMAGE/%s:$CI_COMMIT_SHORT_SHA"`, i.part)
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

// buildOnly builds every image and pushes none. It is what a run that may
// not release does, so that a broken Dockerfile is found before the merge.
func buildOnly(b plan.Build) job {
	var script []string
	for _, i := range images(b) {
		script = append(script, i.build())
	}
	return job{"stage": "build", "image": dockerImage, "script": script}
}

// buildAndPush builds and pushes every image, and keeps each one's digest
// for the release job. The digest is what gets released: a tag can be moved
// after it was tested.
func buildAndPush(b plan.Build) job {
	script := []string{`echo "$CI_REGISTRY_PASSWORD" | docker login --username "$CI_REGISTRY_USER" --password-stdin "$CI_REGISTRY"`}
	var digests []string
	for _, i := range images(b) {
		script = append(script, i.build(), "docker push "+i.tag(),
			"docker inspect --format '{{index .RepoDigests 0}}' "+i.tag()+" > "+i.digestFile())
		digests = append(digests, i.digestFile())
	}
	return job{"stage": "build", "image": dockerImage, "script": script, "artifacts": job{"paths": digests}}
}

// handOver gives RAS the service's image and every part, by digest, and
// follows the release. No secret is stored in GitLab: the job proves which
// project and branch it runs for, and RAS checks GitLab's signature.
func handOver(b plan.Build, run Run) job {
	release := fmt.Sprintf(`ras release -service %s -image "$(cat image.txt)"`, quote(run.Service))
	for _, i := range images(b)[1:] {
		release += fmt.Sprintf(` -part %s="$(cat %s)"`, i.part, i.digestFile())
	}
	return job{
		"stage": "release", "image": shellImage,
		"variables": job{"RAS_URL": run.RAS},
		"id_tokens": job{"RAS_ID_TOKEN": job{"aud": run.RAS}},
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
  id_tokens:
    RAS_ID_TOKEN:
      aud: {ras}
  script:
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
