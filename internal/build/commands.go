package build

import (
	"bytes"
	"encoding/xml"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// PkgbuildOptions describe one pkgbuild invocation.
type PkgbuildOptions struct {
	Root           string // staged root mirroring absolute install paths
	Identifier     string
	Version        string
	ScriptsDir     string // optional
	ComponentPlist string // optional
	PreserveOwners bool   // --ownership preserve (needs root) vs recommended
	PayloadFree    bool
	Output         string
}

// PkgbuildArgs builds the argument list for pkgbuild.
func PkgbuildArgs(o PkgbuildOptions) []string {
	var a []string
	if o.PayloadFree {
		a = append(a, "--nopayload")
	} else {
		own := "recommended"
		if o.PreserveOwners {
			own = "preserve"
		}
		a = append(a, "--root", o.Root, "--install-location", "/", "--ownership", own)
		if o.ComponentPlist != "" {
			a = append(a, "--component-plist", o.ComponentPlist)
		}
	}
	a = append(a, "--identifier", o.Identifier, "--version", o.Version)
	if o.ScriptsDir != "" {
		a = append(a, "--scripts", o.ScriptsDir)
	}
	return append(a, o.Output)
}

// ProductbuildArgs wraps a component package in a distribution (product) archive.
func ProductbuildArgs(identifier, version, component, output string) []string {
	return []string{"--identifier", identifier, "--version", version, "--package", component, output}
}

// ProductsignArgs signs an installer package with a Developer ID Installer identity.
func ProductsignArgs(identity, in, out string) []string {
	return []string{"--sign", identity, in, out}
}

// HdiutilArgs creates a compressed read-only disk image from a folder.
func HdiutilArgs(volname, srcFolder, output string) []string {
	return []string{"create", "-volname", volname, "-srcfolder", srcFolder, "-ov", "-format", "UDZO", output}
}

// FindApps returns root-relative paths of .app bundles under root, without
// descending into bundles.
func FindApps(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && strings.HasSuffix(d.Name(), ".app") && p != root {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
			return fs.SkipDir
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// ComponentPlist renders a pkgbuild component property list that marks
// every bundle non-relocatable, so Installer never "moves" an app to a copy
// it finds elsewhere on disk.
func ComponentPlist(apps []string) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<array>
`)
	for _, a := range apps {
		b.WriteString("\t<dict>\n")
		b.WriteString("\t\t<key>BundleHasStrictIdentifier</key>\n\t\t<true/>\n")
		b.WriteString("\t\t<key>BundleIsRelocatable</key>\n\t\t<false/>\n")
		b.WriteString("\t\t<key>BundleIsVersionChecked</key>\n\t\t<false/>\n")
		b.WriteString("\t\t<key>BundleOverwriteAction</key>\n\t\t<string>upgrade</string>\n")
		b.WriteString("\t\t<key>RootRelativeBundlePath</key>\n\t\t<string>")
		xml.EscapeText(&b, []byte(a))
		b.WriteString("</string>\n\t</dict>\n")
	}
	b.WriteString("</array>\n</plist>\n")
	return b.Bytes()
}

// SplitValidApps separates bundles that have Contents/Info.plist in the
// staged root from ones that do not. pkgbuild rejects a component plist
// entry whose bundle has no Info.plist, so only valid bundles are listed.
func SplitValidApps(root string, apps []string) (valid, invalid []string) {
	for _, a := range apps {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(a), "Contents", "Info.plist"))
		if err == nil && info.Mode().IsRegular() {
			valid = append(valid, a)
		} else {
			invalid = append(invalid, a)
		}
	}
	return valid, invalid
}
