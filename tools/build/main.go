// Command build compiles musicTUI the same way on every platform: it builds the
// Rust player-bridge, drops it into bridge-bin/ so //go:embed picks it up, and
// links the Go binary with the version stamped in.
//
// Windows has no make, and the Makefile's mkdir -p / cp / cd && … are POSIX
// shell, so `make build` was Unix-only. That left Windows with no supported way
// to build from a clone: `go build` alone silently produces a binary with no
// audio engine. This runs anywhere Go runs, and the Makefile delegates to it so
// the two can't drift.
//
//	go run ./tools/build          # -> dist/musicTUI[.exe] with the bridge embedded
//	go run ./tools/build test     # go test ./...  +  cargo test
//	go run ./tools/build clean
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const appName = "musicTUI"

func main() {
	task := "build"
	if len(os.Args) > 1 {
		task = os.Args[1]
	}

	root, err := repoRoot()
	if err != nil {
		fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		fatal(err)
	}

	switch task {
	case "build", "gui":
		err = build(task == "gui")
	case "test":
		err = test()
	case "clean":
		err = clean()
	default:
		err = fmt.Errorf("unknown task %q (want: build, gui, test, clean)", task)
	}
	if err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "\nbuild: %v\n", err)
	os.Exit(1)
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// repoRoot walks up from the working directory looking for go.mod, so the
// script works from any subdirectory.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod found; run this from inside the repository")
		}
		dir = parent
	}
}

// requireTool turns a missing toolchain into an actionable message rather than
// an "executable file not found in $PATH" a few frames down.
func requireTool(name, why, install string) error {
	if _, err := exec.LookPath(name); err != nil {
		return fmt.Errorf("%s not found on PATH (needed to %s)\n  install: %s", name, why, install)
	}
	return nil
}

// requireWorkingTool verifies both that a tool is on PATH and that invoking it
// succeeds. Version managers such as mise place shims on PATH that pass
// LookPath but fail at runtime when no default version is configured.
func requireWorkingTool(name, versionArg, why, install, miseTool string) error {
	if err := requireTool(name, why, install); err != nil {
		return err
	}
	out, err := exec.Command(name, versionArg).CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	if strings.Contains(msg, "mise ERROR") {
		return fmt.Errorf("%s is shimmed by mise, but no version is active:\n  %s\n\n  fix with: mise use -g %s\n  or run:   ./install.sh", name, msg, miseTool)
	}
	if msg != "" {
		return fmt.Errorf("%s failed (%s %s):\n  %s\n  install: %s", name, name, versionArg, msg, install)
	}
	return fmt.Errorf("%s failed (%s %s): %w\n  install: %s", name, name, versionArg, err, install)
}

func detectLinuxDistroFamily(osRelease string) string {
	var id, idLike string
	for _, line := range strings.Split(osRelease, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ID=") {
			id = strings.ToLower(strings.Trim(strings.TrimPrefix(line, "ID="), `"'`))
		} else if strings.HasPrefix(line, "ID_LIKE=") {
			idLike = strings.ToLower(strings.Trim(strings.TrimPrefix(line, "ID_LIKE="), `"'`))
		}
	}
	combined := " " + id + " " + idLike + " "
	switch {
	case strings.Contains(combined, " arch ") || strings.Contains(combined, " omarchy ") || strings.Contains(combined, " manjaro ") || strings.Contains(combined, " endeavouros ") || strings.Contains(combined, " cachyos "):
		return "arch"
	case strings.Contains(combined, " debian ") || strings.Contains(combined, " ubuntu ") || strings.Contains(combined, " pop ") || strings.Contains(combined, " linuxmint "):
		return "debian"
	case strings.Contains(combined, " fedora ") || strings.Contains(combined, " rhel ") || strings.Contains(combined, " centos ") || strings.Contains(combined, " rocky ") || strings.Contains(combined, " alma "):
		return "fedora"
	default:
		return ""
	}
}

func linuxDepsHint(family string, gui bool) string {
	archCmd := "sudo pacman -S --needed base-devel pkgconf alsa-lib"
	debCmd := "sudo apt-get update && sudo apt-get install -y build-essential pkg-config libasound2-dev"
	fedCmd := "sudo dnf install -y gcc gcc-c++ make pkgconf-pkg-config alsa-lib-devel"
	if gui {
		archCmd += " gtk3 webkit2gtk-4.1"
		debCmd += " libgtk-3-dev libwebkit2gtk-4.1-dev"
		fedCmd += " gtk3-devel webkit2gtk4.1-devel"
	}
	switch family {
	case "arch":
		return fmt.Sprintf("  Arch / Omarchy: %s\n  Or run the guided installer: ./install.sh", archCmd)
	case "debian":
		return fmt.Sprintf("  Debian / Ubuntu: %s\n  Or run the guided installer: ./install.sh", debCmd)
	case "fedora":
		return fmt.Sprintf("  Fedora: %s\n  Or run the guided installer: ./install.sh", fedCmd)
	default:
		return fmt.Sprintf("  Arch / Omarchy:  %s\n  Debian / Ubuntu: %s\n  Fedora:          %s\n  Or run the guided installer: ./install.sh", archCmd, debCmd, fedCmd)
	}
}

func checkLinuxDeps(gui bool) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	var missing []string
	if _, err := exec.LookPath("cc"); err != nil {
		if _, err2 := exec.LookPath("gcc"); err2 != nil {
			if _, err3 := exec.LookPath("clang"); err3 != nil {
				missing = append(missing, "C compiler (cc / gcc / clang)")
			}
		}
	}
	hasPkgConfig := false
	if _, err := exec.LookPath("pkg-config"); err != nil {
		missing = append(missing, "pkg-config")
	} else {
		hasPkgConfig = true
	}
	if hasPkgConfig {
		pkgs := []string{"alsa"}
		if gui {
			pkgs = append(pkgs, "gtk+-3.0", "webkit2gtk-4.1")
		}
		for _, pkg := range pkgs {
			if err := exec.Command("pkg-config", "--exists", pkg).Run(); err != nil {
				missing = append(missing, pkg+" (pkg-config)")
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	osRelease, _ := os.ReadFile("/etc/os-release")
	family := detectLinuxDistroFamily(string(osRelease))
	target := "musicTUI"
	if gui {
		target = "musicGUI"
	}
	return fmt.Errorf("missing Linux build dependencies for %s: %s\n\n%s",
		target, strings.Join(missing, ", "), linuxDepsHint(family, gui))
}

func run(dir, name string, args ...string) error {
	return runTee(dir, nil, name, args...)
}

// runTee streams the child's output as usual, and additionally copies stderr
// into tee (when non-nil) so a caller can inspect it to explain a failure.
func runTee(dir string, tee io.Writer, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if tee != nil {
		cmd.Stderr = io.MultiWriter(os.Stderr, tee)
	}
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// msvcHint is the fix for the single most likely Windows build failure: rustup
// installs Rust but not the C++ toolchain its default target links against.
const msvcHint = `Rust's default Windows target (x86_64-pc-windows-msvc) links with link.exe,
  which ships with the Visual Studio C++ build tools. rustup does not install them.

  Install them, then open a NEW terminal and re-run this command:
    winget install --id Microsoft.VisualStudio.2022.BuildTools --override "--wait --quiet --add Microsoft.VisualStudio.Workload.VCTools --includeRecommended"

  Or switch Rust to the GNU toolchain, which needs no Visual Studio:
    rustup toolchain install stable-gnu
    rustup default stable-gnu`

// rustTargetsMSVC reports whether rustc will link with link.exe. Unknown means
// "don't block the build": a wrong guess here must never stop a working setup.
func rustTargetsMSVC() bool {
	out, err := exec.Command("rustc", "-vV").Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "host:") {
			return strings.Contains(line, "msvc")
		}
	}
	return false
}

// msvcAvailable reports whether the MSVC C++ toolchain can be located. rustc
// finds it through the VS Installer's vswhere, not $PATH; except inside a
// Developer Prompt, where link.exe is on PATH directly.
func msvcAvailable() bool {
	if _, err := exec.LookPath("link.exe"); err == nil {
		return true
	}
	programFiles := os.Getenv("ProgramFiles(x86)")
	if programFiles == "" {
		programFiles = `C:\Program Files (x86)`
	}
	vswhere := filepath.Join(programFiles, "Microsoft Visual Studio", "Installer", "vswhere.exe")
	if _, err := os.Stat(vswhere); err != nil {
		return false
	}
	out, err := exec.Command(vswhere, "-products", "*", "-latest",
		"-requires", "Microsoft.VisualStudio.Component.VC.Tools.x86.x64",
		"-property", "installationPath").Output()
	return err == nil && strings.TrimSpace(string(out)) != ""
}

// version mirrors the Makefile: v0.3.0-6-gabc1234, or -dirty when the tree has
// uncommitted changes, so `musicTUI --version` names the exact build.
func version() string {
	out, err := exec.Command("git", "describe", "--tags", "--always", "--dirty").Output()
	if err != nil {
		return "dev"
	}
	if v := strings.TrimSpace(string(out)); v != "" {
		return v
	}
	return "dev"
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func buildBridge() error {
	if err := requireWorkingTool("cargo", "--version", "build the Rust audio engine",
		"https://rustup.rs  (Windows also needs the Visual Studio C++ build tools)", "rust@latest"); err != nil {
		return err
	}

	// Check before compiling, not after: the linker is the last thing cargo
	// reaches, so without this the user waits through the whole dependency
	// tree only to fail on `link.exe not found`.
	if runtime.GOOS == "windows" && rustTargetsMSVC() && !msvcAvailable() {
		return fmt.Errorf("the MSVC C++ toolchain (link.exe) was not found\n\n  %s", msvcHint)
	}

	fmt.Println("==> building player-bridge (Rust, release)")
	var stderr bytes.Buffer
	if err := runTee("bridge", &stderr, "cargo", "build", "--bin", "player-bridge", "--release"); err != nil {
		out := stderr.String()
		switch {
		case strings.Contains(out, "link.exe") || strings.Contains(out, "msvc linker"):
			return fmt.Errorf("%w\n\n  %s", err, msvcHint)
		case runtime.GOOS == "linux":
			osRelease, _ := os.ReadFile("/etc/os-release")
			family := detectLinuxDistroFamily(string(osRelease))
			return fmt.Errorf("%w\n  on Linux this usually means ALSA headers are missing:\n%s", err, linuxDepsHint(family, false))
		}
		return err
	}

	bridge := "player-bridge" + exeSuffix()
	if err := os.MkdirAll("bridge-bin", 0o755); err != nil {
		return err
	}
	src := filepath.Join("bridge", "target", "release", bridge)
	dst := filepath.Join("bridge-bin", bridge)
	if err := copyFile(src, dst); err != nil {
		return fmt.Errorf("embed bridge: %w", err)
	}
	fmt.Printf("    embedded %s\n", dst)
	return nil
}

func build(gui bool) error {
	if err := requireWorkingTool("go", "version", "compile musicTUI", "https://go.dev/dl/", "go@latest"); err != nil {
		return err
	}
	if err := checkLinuxDeps(gui); err != nil {
		return err
	}
	if err := buildBridge(); err != nil {
		return err
	}

	if err := os.MkdirAll("dist", 0o755); err != nil {
		return err
	}
	name := appName
	args := []string{"build"}
	if gui {
		name = "musicGUI"
		args = append(args, "-tags", "musicgui,desktop,production,webkit2_41")
	}
	out := filepath.Join("dist", name+exeSuffix())
	v := version()

	fmt.Printf("==> building %s (Go, bridge embedded)\n", name)
	flags := "-s -w -X main.Version=" + v
	if gui && runtime.GOOS == "windows" {
		flags += " -H windowsgui"
	}
	args = append(args, "-ldflags", flags, "-o", out, ".")
	if err := run(".", "go", args...); err != nil {
		return err
	}

	abs, err := filepath.Abs(out)
	if err != nil {
		abs = out
	}
	fmt.Printf("\nBuilt: %s %s (audio engine embedded)\n", abs, v)
	if !gui {
		warnStaleRootBinary(out)
	}
	return nil
}

// warnStaleRootBinary flags a musicTUI[.exe] left in the repo root by a bare
// `go build`. It is gitignored, so it lurks invisibly, and running it instead
// of dist/ reports version "dev" and "No audio engine available"; the two
// symptoms of a build that skipped the Rust bridge.
func warnStaleRootBinary(out string) {
	stale := appName + exeSuffix()
	info, err := os.Stat(stale)
	if err != nil || info.IsDir() {
		return
	}
	fmt.Printf("\nWarning: a stale %q sits in the repository root.\n", stale)
	fmt.Println("  It came from a bare `go build`, so it has no audio engine and reports")
	fmt.Printf("  version \"dev\". Run %s instead, or remove it with:\n", out)
	fmt.Println("      go run ./tools/build clean")
}

func test() error {
	fmt.Println("==> go test ./...")
	if err := run(".", "go", "test", "./..."); err != nil {
		return err
	}
	if _, err := exec.LookPath("cargo"); err != nil {
		fmt.Println("\ncargo not found; skipping the Rust bridge tests")
		return nil
	}
	fmt.Println("\n==> cargo test (bridge)")
	return run("bridge", "cargo", "test")
}

// clean removes build output but keeps bridge-bin/.gitkeep, which //go:embed
// needs in order to match at all on a fresh clone. The root-level binaries a
// bare `go build` leaves behind go too; they're gitignored build output, and
// leaving them lets a stale, engine-less binary shadow dist/.
func clean() error {
	if err := os.RemoveAll("dist"); err != nil {
		return err
	}
	stale := []string{
		filepath.Join("bridge-bin", "player-bridge"),
		filepath.Join("bridge-bin", "player-bridge.exe"),
		appName,
		appName + ".exe",
	}
	for _, path := range stale {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	fmt.Println("Cleaned dist/, bridge-bin/ and any stale root binary")
	return nil
}
