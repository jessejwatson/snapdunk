package build

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPkgbuildArgs(t *testing.T) {
	got := PkgbuildArgs(PkgbuildOptions{
		Root: "/tmp/s/root", Identifier: "com.x.demo", Version: "1.2",
		ScriptsDir: "/tmp/s/scripts", ComponentPlist: "/tmp/s/c.plist",
		PreserveOwners: true, Output: "/tmp/s/component.pkg",
	})
	want := []string{"--root", "/tmp/s/root", "--install-location", "/", "--ownership", "preserve",
		"--component-plist", "/tmp/s/c.plist", "--identifier", "com.x.demo", "--version", "1.2",
		"--scripts", "/tmp/s/scripts", "/tmp/s/component.pkg"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	got = PkgbuildArgs(PkgbuildOptions{Root: "/r", Identifier: "a.b", Version: "1", Output: "o.pkg"})
	want = []string{"--root", "/r", "--install-location", "/", "--ownership", "recommended",
		"--identifier", "a.b", "--version", "1", "o.pkg"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("non-root: got %q", got)
	}

	got = PkgbuildArgs(PkgbuildOptions{PayloadFree: true, Root: "/ignored", ComponentPlist: "/ignored",
		Identifier: "a.b", Version: "1", ScriptsDir: "/s", Output: "o.pkg"})
	want = []string{"--nopayload", "--identifier", "a.b", "--version", "1", "--scripts", "/s", "o.pkg"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("payload-free: got %q", got)
	}
}

func TestOtherArgs(t *testing.T) {
	if got := ProductbuildArgs("a.b", "2", "c.pkg", "out.pkg"); !reflect.DeepEqual(got,
		[]string{"--identifier", "a.b", "--version", "2", "--package", "c.pkg", "out.pkg"}) {
		t.Errorf("productbuild %q", got)
	}
	if got := ProductsignArgs("Developer ID Installer: X (T)", "in.pkg", "out.pkg"); !reflect.DeepEqual(got,
		[]string{"--sign", "Developer ID Installer: X (T)", "in.pkg", "out.pkg"}) {
		t.Errorf("productsign %q", got)
	}
	if got := HdiutilArgs("My App", "/s/root", "/o/My_App-1.dmg"); !reflect.DeepEqual(got,
		[]string{"create", "-volname", "My App", "-srcfolder", "/s/root", "-ov", "-format", "UDZO", "/o/My_App-1.dmg"}) {
		t.Errorf("hdiutil %q", got)
	}
	if got := CommandLine("productsign", []string{"--sign", "Dev ID: X", "a"}); got != "productsign --sign 'Dev ID: X' a" {
		t.Errorf("CommandLine %s", got)
	}
}

func TestFindAppsAndComponentPlist(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{
		"Applications/Foo.app/Contents/Helpers/Inner.app",
		"Applications/Utilities/Bar & Baz.app/Contents",
		"Library/Thing",
	} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	apps, err := FindApps(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Applications/Foo.app", "Applications/Utilities/Bar & Baz.app"}
	if !reflect.DeepEqual(apps, want) {
		t.Fatalf("FindApps = %q", apps)
	}
	pl := string(ComponentPlist(apps))
	if strings.Count(pl, "<key>BundleIsRelocatable</key>\n\t\t<false/>") != 2 {
		t.Errorf("every bundle must be non-relocatable:\n%s", pl)
	}
	if !strings.Contains(pl, "<string>Applications/Utilities/Bar &amp; Baz.app</string>") {
		t.Errorf("path not escaped:\n%s", pl)
	}
}
