// Package project saves and restores a snapdunk session as a directory:
//
//	<DataDir>/projects/<name>/
//	  project.yaml      settings, mode, roots and tree selections
//	  before.json.gz    baseline snapshot
//	  after.json.gz     second snapshot
//	  scripts/          preinstall / postinstall
//
// so a reboot between the two snapshots loses nothing.
package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jessejwatson/snapdunk/internal/build"
	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/tree"
)

// Stage records how far a project has progressed.
type Stage string

const (
	StageNew      Stage = "new"      // created, no snapshot yet
	StageBaseline Stage = "baseline" // first snapshot taken; waiting for the install
	StageDiffed   Stage = "diffed"   // both snapshots taken
	StageApp      Stage = "app"      // built from a .app, no snapshots
)

// NodeState is the saved user choice for one tree path.
type NodeState struct {
	Included bool           `yaml:"included"`
	Manual   bool           `yaml:"manual,omitempty"`
	Source   string         `yaml:"source,omitempty"`
	Perm     *tree.PermEdit `yaml:"perm,omitempty"`
}

// Project is the persisted session.
type Project struct {
	Name         string               `yaml:"name"`
	Created      time.Time            `yaml:"created"`
	Updated      time.Time            `yaml:"updated"`
	Stage        Stage                `yaml:"stage"`
	Mode         snapshot.Mode        `yaml:"mode"`
	Checksum     bool                 `yaml:"checksum"`
	Roots        []string             `yaml:"roots"`
	RootOverride bool                 `yaml:"root_override,omitempty"`
	AppSource    string               `yaml:"app_source,omitempty"`
	Package      build.Settings       `yaml:"package"`
	Nodes        map[string]NodeState `yaml:"nodes,omitempty"`

	Dir string `yaml:"-"`
}

// Root returns the projects directory.
func Root() string { return filepath.Join(config.DataDir(), "projects") }

// DirFor returns the directory for a project name.
func DirFor(name string) string { return filepath.Join(Root(), name) }

// ErrExists is returned by Create when the name is taken.
var ErrExists = errors.New("a project with that name already exists")

// Create makes a new project directory.
func Create(name string) (*Project, error) {
	dir := DirFor(name)
	if _, err := os.Stat(dir); err == nil {
		return nil, ErrExists
	}
	if err := config.MkdirAllOwned(filepath.Join(dir, "scripts")); err != nil {
		return nil, err
	}
	now := time.Now()
	p := &Project{Name: name, Created: now, Updated: now, Stage: StageNew, Dir: dir}
	p.Package = build.DefaultSettings(name, config.DesktopDir())
	p.Package.ScriptsDir = p.ScriptsDir()
	return p, p.Save()
}

// ScriptsDir is where installer scripts are kept.
func (p *Project) ScriptsDir() string { return filepath.Join(p.Dir, "scripts") }

func (p *Project) snapPath(which string) string { return filepath.Join(p.Dir, which+".json.gz") }

// Save writes project.yaml.
func (p *Project) Save() error {
	p.Updated = time.Now()
	b, err := yaml.Marshal(p)
	if err != nil {
		return err
	}
	path := filepath.Join(p.Dir, "project.yaml")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	config.ChownToInvoker(path)
	return nil
}

// Load reads a project directory.
func Load(dir string) (*Project, error) {
	b, err := os.ReadFile(filepath.Join(dir, "project.yaml"))
	if err != nil {
		return nil, err
	}
	var p Project
	if err := yaml.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	p.Dir = dir
	p.Package.ScriptsDir = p.ScriptsDir()
	return &p, nil
}

// List returns all saved projects, most recently updated first. Unreadable
// directories are skipped.
func List() ([]*Project, error) {
	ents, err := os.ReadDir(Root())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Project
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if p, err := Load(filepath.Join(Root(), e.Name())); err == nil {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}

// SaveSnapshot stores the "before" or "after" snapshot.
func (p *Project) SaveSnapshot(which string, s *snapshot.Snapshot) error {
	path := p.snapPath(which)
	if err := snapshot.Save(path, s); err != nil {
		return err
	}
	config.ChownToInvoker(path)
	return nil
}

// LoadSnapshot reads the "before" or "after" snapshot.
func (p *Project) LoadSnapshot(which string) (*snapshot.Snapshot, error) {
	return snapshot.Load(p.snapPath(which))
}

// CaptureTree records the user's choices so they survive a restart.
func (p *Project) CaptureTree(root *tree.Node) {
	p.Nodes = map[string]NodeState{}
	root.Walk(func(n *tree.Node) bool {
		if !n.HasEntry && n.Perm == nil {
			return true
		}
		p.Nodes[n.Path] = NodeState{Included: n.Included, Manual: n.Manual, Source: n.Source, Perm: n.Perm}
		return true
	})
}

// ApplyTree restores saved choices onto a freshly built tree. Manually added
// paths are re-read from disk; ones that vanished are reported.
func (p *Project) ApplyTree(root *tree.Node) (warnings []string) {
	paths := make([]string, 0, len(p.Nodes))
	for path := range p.Nodes {
		paths = append(paths, path)
	}
	sort.Strings(paths) // parents before children
	for _, path := range paths {
		st := p.Nodes[path]
		n := root.Find(path)
		if st.Manual {
			src := st.Source
			if src == "" {
				src = path
			}
			e, err := snapshot.StatEntry(src)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("manually added %s is gone: %v", src, err))
				continue
			}
			n = root.AddManual(path, st.Source, e)
		}
		if n == nil {
			continue
		}
		if n.Selectable() {
			n.Included = st.Included
		}
		n.Perm = st.Perm
	}
	return warnings
}
