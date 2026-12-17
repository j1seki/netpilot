package update

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsUpdateMatchesInstallation(t *testing.T) {
	const setup = "netpilot-0.4.5-installer.exe"
	const portable = "netpilot-0.4.5-windows-amd64-portable.zip"
	root := t.TempDir()
	programs := filepath.Join(root, "Program Files")
	t.Setenv("ProgramFiles", programs)
	t.Setenv("ProgramW6432", programs)
	for _, tc := range []struct {
		path, want, other string
	}{
		{filepath.Join(programs, "NetPilot", "netpilot.exe"), setup, portable},
		{filepath.Join(root, "My apps", "netpilot.exe"), portable, setup},
	} {
		installed := installedWithSetup(tc.path)
		release := &Release{Assets: []Asset{{Name: tc.other}, {Name: tc.want}}}
		got, err := windowsAsset(release, installed)
		if err != nil || got.Name != tc.want {
			t.Fatalf("package for %s = %v, %v, want %s", tc.path, got, err, tc.want)
		}
		release.Assets = release.Assets[:1]
		if _, err := windowsAsset(release, installed); err == nil {
			t.Fatalf("selected an incompatible package for %s", tc.path)
		}
	}
}

func TestPortableUpdateRequiresCompletePackage(t *testing.T) {
	files := []string{"netpilot.exe", "wintun.dll", "wintun-LICENSE.txt", "netpilot.ico"}
	for _, tc := range []struct {
		name    string
		include []string
		ok      bool
	}{
		{"full", append(files, "README.md", "user-data.txt"), true},
		{"missing-driver", []string{"netpilot.exe", "wintun-LICENSE.txt", "netpilot.ico"}, false},
		{"duplicate", append(files, "netpilot.exe"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.CreateTemp(t.TempDir(), "*.zip")
			if err != nil {
				t.Fatal(err)
			}
			w := zip.NewWriter(f)
			for _, name := range tc.include {
				out, err := w.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := out.Write([]byte(name)); err != nil {
					t.Fatal(err)
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			dest := t.TempDir()
			if err := extractPortable(f.Name(), dest); (err == nil) != tc.ok {
				t.Fatalf("unexpected result %v", err)
			}
			if tc.ok {
				entries, err := os.ReadDir(dest)
				if err != nil || len(entries) != len(files) {
					t.Fatalf("unexpected portable payload: %v, %v", entries, err)
				}
			}
		})
	}
}
