// Package build stages a curated payload and exports it with Apple's tools
// (pkgbuild, productbuild, productsign, hdiutil). Command construction is
// pure and unit-tested; execution goes through the Runner interface.
package build

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Format selects the export artefacts.
type Format string

const (
	FormatPKG  Format = "pkg"
	FormatDMG  Format = "dmg"
	FormatBoth Format = "pkg+dmg"
)

// Formats in UI cycle order.
var Formats = []Format{FormatPKG, FormatDMG, FormatBoth}

// WantsPKG / WantsDMG report which artefacts a format produces.
func (f Format) WantsPKG() bool { return f == FormatPKG || f == FormatBoth }
func (f Format) WantsDMG() bool { return f == FormatDMG || f == FormatBoth }

// Settings are the package metadata chosen on the settings screen.
type Settings struct {
	Name            string `yaml:"name"`
	Identifier      string `yaml:"identifier"`
	Version         string `yaml:"version"`
	SigningIdentity string `yaml:"signing_identity,omitempty"` // blank = unsigned
	PayloadFree     bool   `yaml:"payload_free,omitempty"`     // scripts-only package
	OutputDir       string `yaml:"output_dir"`
	Format          Format `yaml:"format"`
	// UserHome selects where user-home files go on install (nil = FEU + FUT).
	UserHome *UserHomeTargets `yaml:"user_home,omitempty"`
	// ScriptsDir holds optional "preinstall" / "postinstall" files.
	ScriptsDir string `yaml:"-"`
}

var nonIdent = regexp.MustCompile(`[^a-z0-9.-]+`)

// DefaultIdentifier derives com.snapdunk.<name>.
func DefaultIdentifier(name string) string {
	s := nonIdent.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-")
	s = strings.Trim(s, ".-")
	if s == "" {
		s = "package"
	}
	return "com.snapdunk." + s
}

// DefaultSettings returns settings for a new project.
func DefaultSettings(name, outDir string) Settings {
	return Settings{
		Name:       name,
		Identifier: DefaultIdentifier(name),
		Version:    "1.0",
		OutputDir:  outDir,
		Format:     FormatPKG,
	}
}

var identRe = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
var versionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.\-+]*$`)

// Validate checks the settings before export.
func (s Settings) Validate() error {
	var errs []string
	if strings.TrimSpace(s.Name) == "" || strings.ContainsAny(s.Name, "/:") {
		errs = append(errs, "name is required and must not contain / or :")
	}
	if !identRe.MatchString(s.Identifier) {
		errs = append(errs, "identifier must be reverse-DNS, e.g. com.example.app")
	}
	if !versionRe.MatchString(s.Version) {
		errs = append(errs, "version must be like 1.0 or 2.3.1")
	}
	if s.OutputDir == "" {
		errs = append(errs, "output folder is required")
	}
	if s.PayloadFree {
		if !s.Format.WantsPKG() || s.Format.WantsDMG() {
			errs = append(errs, "a payload-free package can only be exported as .pkg")
		}
		if len(s.Scripts()) == 0 {
			errs = append(errs, "a payload-free package needs a preinstall or postinstall script")
		}
	}
	if err := s.HomeTargets().Validate(); err != nil {
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// ScriptNames are the installer scripts snapdunk manages.
var ScriptNames = []string{"preinstall", "postinstall"}

// ScriptTemplate is written when a script is first opened in the editor.
func ScriptTemplate(name string) string {
	return fmt.Sprintf(`#!/bin/sh
# %s — runs as root during installation.
# $1 = package path, $2 = target location, $3 = target volume
# Exit non-zero to fail the install.

exit 0
`, name)
}

// Scripts returns the paths of non-empty scripts that differ from the template.
func (s Settings) Scripts() map[string]string {
	out := map[string]string{}
	if s.ScriptsDir == "" {
		return out
	}
	for _, n := range ScriptNames {
		p := filepath.Join(s.ScriptsDir, n)
		b, err := os.ReadFile(p)
		if err != nil || strings.TrimSpace(string(b)) == "" || string(b) == ScriptTemplate(n) {
			continue
		}
		out[n] = p
	}
	return out
}

// OutputBase returns "<Name>-<Version>" for artefact file names.
func (s Settings) OutputBase() string {
	n := strings.ReplaceAll(strings.TrimSpace(s.Name), " ", "_")
	return n + "-" + s.Version
}
