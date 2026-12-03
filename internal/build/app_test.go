package build

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectApp(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "Cool Tool.app")
	os.MkdirAll(filepath.Join(app, "Contents"), 0o755)
	os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(`<?xml version="1.0"?>
<plist version="1.0"><dict>
	<key>CFBundleIdentifier</key>
	<string>com.example.cooltool</string>
	<key>CFBundleShortVersionString</key>
	<string>4.2.1</string>
</dict></plist>`), 0o644)

	a, err := InspectApp(app + "/")
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Cool Tool" || a.Version != "4.2.1" || a.BundleID != "com.example.cooltool" {
		t.Fatalf("%+v", a)
	}
	if a.InstallPath() != "/Applications/Cool Tool.app" {
		t.Fatal(a.InstallPath())
	}
	if _, err := InspectApp(dir); err == nil {
		t.Error("non-.app accepted")
	}
}
