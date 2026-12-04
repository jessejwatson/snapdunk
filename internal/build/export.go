package build

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/jessejwatson/snapdunk/internal/config"
)

// Exporter runs a full export: stage → permissions → pkg and/or dmg.
type Exporter struct {
	Runner Runner
	IsRoot bool
	GOOS   string // defaults to runtime.GOOS
	Log    func(string)
	// KeepStage leaves the temporary staging folder in place (for debugging).
	KeepStage bool
}

// Result lists what an export produced.
type Result struct {
	Outputs  []string
	Warnings []string
	StageDir string
	// LogPath is the full build log (<output dir>/snapdunk-build.log); it is
	// set even when the export fails.
	LogPath string
}

// LogName is the build log written next to the artefacts.
const LogName = "snapdunk-build.log"

// OutputPaths returns the artefact paths an export with s would write.
func OutputPaths(s Settings) (pkg, dmg string) {
	base := filepath.Join(s.OutputDir, s.OutputBase())
	if s.Format.WantsPKG() {
		pkg = base + ".pkg"
	}
	if s.Format.WantsDMG() {
		dmg = base + ".dmg"
	}
	return pkg, dmg
}

func (x Exporter) log(format string, a ...any) {
	if x.Log != nil {
		x.Log(fmt.Sprintf(format, a...))
	}
}

// Export builds the artefacts described by s from plan p.
func (x Exporter) Export(ctx context.Context, p Plan, s Settings) (res Result, err error) {
	if err := s.Validate(); err != nil {
		return res, err
	}
	goos := x.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	pkgOut, dmgOut := OutputPaths(s)
	var tools []string
	if pkgOut != "" {
		tools = append(tools, "pkgbuild", "productbuild")
		if s.SigningIdentity != "" {
			tools = append(tools, "productsign")
		}
	}
	if dmgOut != "" {
		tools = append(tools, "hdiutil")
	}
	for _, t := range tools {
		if _, err := x.Runner.LookPath(t); err != nil {
			return res, fmt.Errorf("%s not found: exporting .pkg/.dmg requires macOS", t)
		}
	}
	if err := config.MkdirAllOwned(s.OutputDir); err != nil {
		return res, err
	}

	// Full, untruncated log of every command and its output.
	res.LogPath = filepath.Join(s.OutputDir, LogName)
	lf, err := os.Create(res.LogPath)
	if err != nil {
		return res, fmt.Errorf("create build log: %w", err)
	}
	config.ChownToInvoker(res.LogPath)
	defer lf.Close()
	userLog := x.Log
	x.Log = func(l string) {
		fmt.Fprintln(lf, l)
		if userLog != nil {
			userLog(l)
		}
	}
	x.log("snapdunk build log — %s %s (%s), %s", s.Name, s.Version, s.Identifier, time.Now().Format(time.RFC3339))
	defer func() {
		if err != nil {
			fmt.Fprintf(lf, "\nEXPORT FAILED:\n%v\n", err)
		}
	}()

	tmp, err := os.MkdirTemp("", "snapdunk-build-")
	if err != nil {
		return res, err
	}
	// Resolve /var → /private/var (macOS) so every path we hand to the tools
	// is canonical and consistent with the resolved scan roots.
	if real, rerr := filepath.EvalSymlinks(tmp); rerr == nil {
		tmp = real
	}
	res.StageDir = tmp
	if !x.KeepStage {
		defer os.RemoveAll(tmp)
	}
	st := Stager{
		Runner:   x.Runner,
		Log:      x.Log,
		UseDitto: goos == "darwin",
		IsRoot:   x.IsRoot,
		Warn:     func(w string) { res.Warnings = append(res.Warnings, w); x.log("warning: %s", w) },
	}
	strip := func(ctx context.Context, path string, recursive bool) error {
		if goos != "darwin" {
			return nil
		}
		args := []string{"-d", "com.apple.quarantine", path}
		if recursive {
			args = []string{"-dr", "com.apple.quarantine", path}
		}
		// xattr exits non-zero when the attribute is absent; that is fine.
		_ = runLogged(ctx, x.Runner, x.Log, "xattr", args...)
		return nil
	}
	stageInto := func(name string, plan Plan) (string, error) {
		dir := filepath.Join(tmp, name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			return "", err
		}
		if s.PayloadFree {
			return dir, nil
		}
		x.log("Staging %d items into %s", len(plan.Items), dir)
		if err := st.Stage(ctx, plan, dir); err != nil {
			return "", fmt.Errorf("staging: %w", err)
		}
		x.log("Applying permission edits to the staged copy")
		if err := st.ApplyPerms(ctx, plan, dir, strip); err != nil {
			return "", fmt.Errorf("permissions: %w", err)
		}
		return dir, nil
	}

	// User-home files: the .pkg stages them under /Library/Application
	// Support/snapdunk/<id>/userhome and a generated postinstall copies them
	// into real homes. A .dmg keeps them at /Users/<name>/… because Jamf
	// applies FEU/FUT to DMGs at deploy time. With both formats, each gets
	// its own staging root.
	userHome := !s.PayloadFree && p.HasUserHome()
	pkgPlan, userItems := p, []UserItem(nil)
	if userHome && pkgOut != "" {
		pkgPlan, userItems = RemapUserHome(p, s.Identifier)
		x.log("%d user-home item(s) → %s, copied on install to %s",
			len(userItems), UserHomeStage(s.Identifier), s.HomeTargets().Label())
	}

	var stage string
	if pkgOut != "" {
		if stage, err = stageInto("root", pkgPlan); err != nil {
			return res, err
		}
		if userHome && s.HomeTargets().Deferred() {
			if err := writeDeliveryFiles(stage, s, userItems); err != nil {
				return res, err
			}
			x.log("Added deferred delivery: %s and %s", DeliverScriptPath(s.Identifier), DeliverPlistPayloadPath(s.Identifier))
		}
		if userHome && x.IsRoot {
			// The staging copy lives in /Library: keep it root-owned so no
			// local user can alter what gets copied into other homes (or
			// what the delivery daemon runs as root).
			if err := chownTree(StagePath(stage, UserHomeBase(s.Identifier)), 0, 0); err != nil {
				return res, err
			}
		}
		if err := x.buildPKG(ctx, s, tmp, stage, pkgOut, userItems, &res.Warnings); err != nil {
			return res, err
		}
		config.ChownToInvoker(pkgOut)
		res.Outputs = append(res.Outputs, pkgOut)
	}
	if dmgOut != "" {
		dmgStage := stage
		if dmgStage == "" || userHome {
			if dmgStage, err = stageInto("root-dmg", p); err != nil {
				return res, err
			}
		}
		x.log("Creating disk image")
		if err := runLogged(ctx, x.Runner, x.Log, "hdiutil", HdiutilArgs(s.Name, dmgStage, dmgOut)...); err != nil {
			return res, err
		}
		config.ChownToInvoker(dmgOut)
		res.Outputs = append(res.Outputs, dmgOut)
	}
	return res, nil
}

// writeDeliveryFiles adds deliver.sh (0755) and the daemon plist (0644)
// to the package stage for deferred delivery.
func writeDeliveryFiles(stage string, s Settings, items []UserItem) error {
	files := []struct {
		path, body string
		mode       os.FileMode
	}{
		{DeliverScriptPath(s.Identifier), DeliverScript(s.Identifier, s.Version, items), 0o755},
		{DeliverPlistPayloadPath(s.Identifier), DeliverPlist(s.Identifier), 0o644},
	}
	for _, f := range files {
		p := StagePath(stage, f.path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(f.body), f.mode); err != nil {
			return err
		}
		if err := os.Chmod(p, f.mode); err != nil { // umask
			return err
		}
	}
	return nil
}

// chownTree sets uid:gid on root and everything below it (without
// following symlinks).
func chownTree(root string, uid, gid int) error {
	return filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(p, uid, gid)
	})
}

func (x Exporter) buildPKG(ctx context.Context, s Settings, tmp, stage, out string, userItems []UserItem, warnings *[]string) error {
	o := PkgbuildOptions{
		Root:           stage,
		Identifier:     s.Identifier,
		Version:        s.Version,
		PreserveOwners: x.IsRoot,
		PayloadFree:    s.PayloadFree,
		Output:         filepath.Join(tmp, "component.pkg"),
	}
	files := map[string]string{}
	for name, src := range s.Scripts() {
		b, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		files[name] = string(b)
	}
	if len(userItems) > 0 {
		t := s.HomeTargets()
		generated := map[string]string{
			"preinstall":  UserHomeGuard(t),
			"postinstall": UserHomeScript(s.Identifier, t, userItems),
		}
		for _, name := range ScriptNames {
			gen, ok := generated[name]
			if !ok || gen == "" {
				continue
			}
			combined, extra := MergeScript(name, gen, files[name])
			files[name] = combined
			for k, v := range extra {
				files[k] = v
			}
		}
		x.log("Generated preinstall check and postinstall for %d user-home item(s) → %s", len(userItems), t.Label())
	}
	if len(files) > 0 {
		dir := filepath.Join(tmp, "scripts")
		if err := os.Mkdir(dir, 0o755); err != nil {
			return err
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
				return err
			}
		}
		o.ScriptsDir = dir
	}
	if !s.PayloadFree {
		found, err := FindApps(stage)
		if err != nil {
			return err
		}
		apps, invalid := SplitValidApps(stage, found)
		for _, a := range invalid {
			w := fmt.Sprintf("/%s has no Contents/Info.plist, so it is not a valid app bundle; it is packaged as plain files and left out of the component plist", a)
			*warnings = append(*warnings, w)
			x.log("warning: %s", w)
		}
		if len(apps) > 0 {
			o.ComponentPlist = filepath.Join(tmp, "component.plist")
			if err := os.WriteFile(o.ComponentPlist, ComponentPlist(apps), 0o644); err != nil {
				return err
			}
			x.log("Marked %d app bundle(s) non-relocatable", len(apps))
		}
	}
	x.log("Building component package")
	if err := runLogged(ctx, x.Runner, x.Log, "pkgbuild", PkgbuildArgs(o)...); err != nil {
		return err
	}
	product := out
	if s.SigningIdentity != "" {
		product = filepath.Join(tmp, "unsigned.pkg")
	}
	if err := os.Remove(out); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	x.log("Building product archive")
	if err := runLogged(ctx, x.Runner, x.Log, "productbuild", ProductbuildArgs(s.Identifier, s.Version, o.Output, product)...); err != nil {
		return err
	}
	if s.SigningIdentity != "" {
		x.log("Signing with %q", s.SigningIdentity)
		if err := runLogged(ctx, x.Runner, x.Log, "productsign", ProductsignArgs(s.SigningIdentity, product, out)...); err != nil {
			return err
		}
	}
	return nil
}
