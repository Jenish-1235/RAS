package plan

import (
	"io/fs"
	"path"
	"slices"
	"strings"
)

// maxDepth is how far below the root a service's folder may be.
const maxDepth = 3

// Service is one thing a repository releases: the folder it lives in and
// what RAS made of that folder.
type Service struct {
	Name string `json:"name"` // the folder's name; empty when the repository is the service
	Dir  string `json:"dir"`  // its folder in the repository; "." for the root
	Plan Plan   `json:"plan"`
}

// Services finds everything a repository releases. A repository with a
// Dockerfile of its own is one service. Otherwise every folder that has
// one is a service, named after the folder, and nothing is looked for
// inside a service: what is in its folder belongs to it.
//
// A repository whose code is at its root is one service however many
// Dockerfiles are kept below it, when none of their folders holds code.
//
// A repository where no Dockerfile is found anywhere is still returned as
// one service, with a plan that says so.
func Services(repo fs.FS) []Service {
	root := Read(repo)
	if root.Build != nil {
		return []Service{{Dir: ".", Plan: root}}
	}
	var found []Service
	var look func(dir string, depth int)
	look = func(dir string, depth int) {
		entries, err := fs.ReadDir(repo, dir)
		if err != nil {
			return // a folder that can't be read holds nothing RAS can release
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() || strings.HasPrefix(name, ".") || slices.Contains(notCode, name) {
				continue
			}
			folder := path.Join(dir, name)
			inside, err := fs.Sub(repo, folder)
			if err != nil {
				continue
			}
			if first(inside, dockerfiles...) != "" {
				found = append(found, Service{Name: name, Dir: folder, Plan: Read(inside)})
			} else if depth < maxDepth {
				look(folder, depth+1)
			}
		}
	}
	look(".", 1)
	if len(found) == 0 {
		return []Service{{Dir: ".", Plan: root}}
	}
	slices.SortFunc(found, func(a, b Service) int { return strings.Compare(a.Dir, b.Dir) })
	if whole, packaged := packaged(repo, found); packaged {
		return []Service{{Dir: ".", Plan: whole}}
	}
	return found
}

// packaged reads a repository whose code is at its root and whose
// Dockerfiles are kept in folders with no code of their own, such as
// packaging/docker: each is a way to build the one service the repository
// is, not a service. The build is the first that exposes a port, and the
// others are named for a person to choose between.
func packaged(repo fs.FS, folders []Service) (Plan, bool) {
	whole := checked(repo)
	if len(whole.Languages) == 0 || slices.ContainsFunc(folders, func(s Service) bool { return len(s.Plan.Languages) > 0 }) {
		return Plan{}, false
	}
	chosen := folders[0]
	for _, s := range folders {
		if s.Plan.Build.Port != 0 {
			chosen = s
			break
		}
	}
	whole.builtFrom(repo, path.Join(chosen.Dir, chosen.Plan.Build.Dockerfile))
	var others []string
	for _, s := range folders {
		if s.Dir != chosen.Dir {
			others = append(others, path.Join(s.Dir, s.Plan.Build.Dockerfile))
		}
	}
	if len(others) > 0 {
		whole.Unknown = append(whole.Unknown, "build.dockerfile: RAS took "+whole.Build.Dockerfile+", the first that exposes a port. "+strings.Join(others, ", ")+" build this repository too. Say which one is released.")
	}
	return whole, true
}

// notCode names folders that hold no service of the repository's own.
var notCode = []string{"vendor", "node_modules", "testdata", "third_party"}
