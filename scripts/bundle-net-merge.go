//go:build ignore

// Run from the repository root with go run scripts/bundle-net-merge.go [goos] [goarch] [tag].
// The optional engine uses upstream's exact sources and NetPilot's patched Go
// toolchain. A temporary workspace selects the newer dependencies of each module
// without changing either module or mixing NetPilot routing code into upstream.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"netpilot/internal/netmerge/releases"
)

func main() {
	goos, arch, tag := runtime.GOOS, runtime.GOARCH, ""
	if len(os.Args) > 1 {
		goos = os.Args[1]
	}
	if len(os.Args) > 2 {
		arch = os.Args[2]
	}
	if len(os.Args) > 3 {
		tag = os.Args[3]
	}
	if err := bundle(goos, arch, tag); err != nil {
		log.Fatal(err)
	}
}

func bundle(goos, arch, tag string) error {
	ctx := releases.WithDownloadToken(context.Background(), os.Getenv("GH_TOKEN"))
	var err error
	files := map[string][]byte{}
	if goos == "windows" {
		// Keep the official, checksum-verified Wintun driver and its license.
		tag, files, err = releases.Download(ctx, tag, goos, arch)
	} else {
		var r releases.Release
		r, _, err = releases.Resolve(ctx, tag, goos, arch)
		tag = r.Tag
	}
	if err != nil {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "netpilot-engine-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	gobin := filepath.Join(runtime.GOROOT(), "bin", "go")
	command := func(program string, args ...string) *exec.Cmd {
		cmd := exec.Command(program, args...)
		cmd.Dir = tmp
		cmd.Env = append(os.Environ(), "GH_TOKEN=", "GITHUB_TOKEN=", "GOWORK=auto", "GOTOOLCHAIN=local")
		cmd.Stderr = os.Stderr
		return cmd
	}
	// Go verifies the module against its checksum database. Also pin the
	// source used to rebuild v0.4.6, the release made with Go 1.27.4.
	const module = "github.com/net-merge/net-merge"
	raw, err := command(gobin, "mod", "download", "-json", module+"@"+tag).Output()
	if err != nil {
		return fmt.Errorf("fetch upstream %s source: %w (%s)", tag, err, raw)
	}
	var source struct{ Path, Version, Dir, Sum string }
	if json.Unmarshal(raw, &source) != nil || source.Path != module || source.Version != tag || source.Dir == "" || source.Sum == "" {
		return fmt.Errorf("missing upstream source or checksum for %s", tag)
	}
	if tag == "v0.4.6" && source.Sum != "h1:I1ed74lRK4VQteior2R/gY2DMCNajnha31NHsrlFUJE=" {
		return fmt.Errorf("upstream %s checksum mismatch", tag)
	}
	if err := command(gobin, "work", "init", root, source.Dir).Run(); err != nil {
		return err
	}

	cli := releases.CLIName(goos)
	output := filepath.Join(tmp, cli)
	build := func(target, path string) error {
		cmd := command(gobin, "build", "-buildvcs=false", "-trimpath", "-ldflags", "-s -w -X main.version="+strings.TrimPrefix(tag, "v"), "-o", path, "net-merge/cmd/net-merge")
		cgo := "0"
		if goos == "darwin" {
			cgo = "1"
		}
		cmd.Env = append(cmd.Env, "GOOS="+goos, "GOARCH="+target, "CGO_ENABLED="+cgo)
		return cmd.Run()
	}
	if goos == "darwin" {
		for _, target := range []string{"amd64", "arm64"} {
			if err := build(target, output+"-"+target); err != nil {
				return err
			}
		}
		if err := command("lipo", "-create", "-output", output, output+"-amd64", output+"-arm64").Run(); err != nil {
			return err
		}
		if err := command("codesign", "--force", "--sign", "-", output).Run(); err != nil {
			return err
		}
		arch = "universal"
	} else if err := build(arch, output); err != nil {
		return err
	}
	files[cli], err = os.ReadFile(output)
	if err != nil {
		return err
	}
	dir := "internal/netmerge/embedded/bin"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "release.tag"), []byte(tag+" "+goos+"/"+arch+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Printf("Bundled upstream net-merge %s (%s) for %s/%s using %s\n", tag, source.Sum, goos, arch, runtime.Version())
	return nil
}
