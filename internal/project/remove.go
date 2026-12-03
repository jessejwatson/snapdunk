package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jessejwatson/snapdunk/internal/config"
)

// TrashDir returns the invoking user's Trash (~/.Trash of SUDO_USER under
// sudo). A variable so tests can point it at a temp folder.
var TrashDir = func() string { return filepath.Join(config.UserHome(), ".Trash") }

var (
	// ErrIsOpen is returned when removing the project that is loaded.
	ErrIsOpen = errors.New("this project is open; open another project or go back to the start screen first")
	// ErrNotFound is returned when no project has that name.
	ErrNotFound = errors.New("no saved project with that name")
)

// TrashError means the project could not be moved to the Trash; it was
// left untouched. Callers may offer RemovePermanently instead.
type TrashError struct{ Err error }

func (e *TrashError) Error() string { return "could not move to the Trash: " + e.Err.Error() }
func (e *TrashError) Unwrap() error { return e.Err }

// Info describes a saved project for listings and confirmations.
type Info struct {
	Name    string
	Dir     string
	Updated time.Time
	Size    int64 // bytes on disk (regular files)
}

// ProjectDir validates name and returns its directory. The name must be a
// single path element that resolves to a direct child of Root(), and the
// directory must be a real (non-symlink) folder holding a project.yaml.
func ProjectDir(name string) (string, error) {
	if name == "" || name == "." || strings.Contains(name, "/") || strings.Contains(name, `\`) ||
		strings.Contains(name, "..") || strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("invalid project name %q", name)
	}
	root := filepath.Clean(Root())
	dir := filepath.Join(root, name)
	if filepath.Dir(dir) != root {
		return "", fmt.Errorf("invalid project name %q", name)
	}
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%q: %w", name, ErrNotFound)
	}
	if err != nil {
		return "", err
	}
	if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%s is not a project folder", dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "project.yaml")); err != nil {
		return "", fmt.Errorf("%s has no project.yaml; not removing it", dir)
	}
	return dir, nil
}

// Stat returns name, last modified time and size of a saved project.
func Stat(name string) (Info, error) {
	dir, err := ProjectDir(name)
	if err != nil {
		return Info{}, err
	}
	in := Info{Name: name, Dir: dir}
	if p, err := Load(dir); err == nil {
		in.Updated = p.Updated
	}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			if d.Type().IsRegular() {
				in.Size += fi.Size()
			}
			if fi.ModTime().After(in.Updated) {
				in.Updated = fi.ModTime()
			}
		}
		return nil
	})
	return in, nil
}

// checkRemovable validates name and refuses the open project (openDir is
// the loaded project's directory, or "").
func checkRemovable(name, openDir string) (string, error) {
	dir, err := ProjectDir(name)
	if err != nil {
		return "", err
	}
	if openDir != "" && filepath.Clean(openDir) == dir {
		return "", ErrIsOpen
	}
	return dir, nil
}

// MoveToTrash moves the project folder into the invoking user's Trash and
// returns where it went. Under sudo the moved folder is handed back to the
// invoking user. On failure the project is untouched and the error is a
// *TrashError.
func MoveToTrash(name, openDir string) (string, error) {
	dir, err := checkRemovable(name, openDir)
	if err != nil {
		return "", err
	}
	trash := TrashDir()
	if err := config.MkdirAllOwned(trash); err != nil {
		return "", &TrashError{err}
	}
	dest := filepath.Join(trash, "snapdunk project "+name)
	if _, err := os.Lstat(dest); err == nil {
		dest += " " + time.Now().Format("2006-01-02 15.04.05")
	}
	if err := os.Rename(dir, dest); err != nil {
		return "", &TrashError{err}
	}
	filepath.WalkDir(dest, func(p string, _ fs.DirEntry, err error) error {
		if err == nil {
			config.ChownToInvoker(p)
		}
		return nil
	})
	return dest, nil
}

// RemovePermanently deletes the project folder. Use only after the user
// confirmed it, when MoveToTrash failed.
func RemovePermanently(name, openDir string) error {
	dir, err := checkRemovable(name, openDir)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}
