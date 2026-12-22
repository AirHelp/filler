package templates_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AirHelp/filler/templates"
)

const (
	symlinkTestTemplate = `value={{ getEnv "SYMLINK_TEST" }}`
	symlinkTestRendered = "value=rendered"
)

func writeFile(t *testing.T, path string, content string, perms os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), perms); err != nil {
		t.Fatal(err)
	}
	// os.WriteFile is subject to umask, so set the exact mode.
	if err := os.Chmod(path, perms); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target string, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create symlinks: %v", err)
		}
		t.Fatal(err)
	}
}

func assertContent(t *testing.T, path string, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s: got content %q, want %q", path, got, want)
	}
}

func assertSymlink(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("%s is no longer a symlink", path)
	}
}

func assertSymlinkRefused(t *testing.T, err error, path string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error when the output path is a symlink")
	}
	if !strings.Contains(err.Error(), "symlink") || !strings.Contains(err.Error(), path) {
		t.Errorf("error should name the symlink %s, got: %v", path, err)
	}
}

func TestInPlaceRefusesSymlink(t *testing.T) {
	t.Setenv("SYMLINK_TEST", "rendered")

	for _, singleFile := range []bool{false, true} {
		src := t.TempDir()
		victim := filepath.Join(t.TempDir(), "victim")
		writeFile(t, victim, symlinkTestTemplate, 0600)
		link := filepath.Join(src, "config.yaml")
		symlink(t, victim, link)

		toScan := src
		if singleFile {
			toScan = link
		}

		err := templates.SearchAndFill(toScan, "tpl", false, true)
		assertSymlinkRefused(t, err, link)
		assertContent(t, victim, symlinkTestTemplate)
		assertSymlink(t, link)
	}
}

func TestExtensionModeRefusesSymlinkedOutput(t *testing.T) {
	t.Setenv("SYMLINK_TEST", "rendered")

	src := t.TempDir()
	victim := filepath.Join(t.TempDir(), "victim")
	writeFile(t, victim, "original", 0600)
	template := filepath.Join(src, "config.yaml.tpl")
	writeFile(t, template, symlinkTestTemplate, 0644)
	output := filepath.Join(src, "config.yaml")
	symlink(t, victim, output)

	// deleteFile is on: a refused write must not remove the template either.
	err := templates.SearchAndFill(src, "tpl", true, false)
	assertSymlinkRefused(t, err, output)
	assertContent(t, victim, "original")
	assertSymlink(t, output)
	assertContent(t, template, symlinkTestTemplate)
}

func TestExtensionModeRefusesDanglingSymlinkedOutput(t *testing.T) {
	t.Setenv("SYMLINK_TEST", "rendered")

	src := t.TempDir()
	missing := filepath.Join(t.TempDir(), "missing")
	writeFile(t, filepath.Join(src, "config.yaml.tpl"), symlinkTestTemplate, 0644)
	output := filepath.Join(src, "config.yaml")
	symlink(t, missing, output)

	err := templates.SearchAndFill(src, "tpl", false, false)
	assertSymlinkRefused(t, err, output)
	if _, err := os.Lstat(missing); !os.IsNotExist(err) {
		t.Errorf("symlink target must not be created, Lstat error: %v", err)
	}
}

// Files in a mounted Kubernetes ConfigMap or Secret are symlinks (through
// ..data), so reading a template through a symlink has to keep working.
func TestExtensionModeReadsSymlinkedTemplate(t *testing.T) {
	t.Setenv("SYMLINK_TEST", "rendered")

	src := t.TempDir()
	if err := os.Mkdir(filepath.Join(src, "..rev1"), 0755); err != nil {
		t.Fatal(err)
	}
	realTemplate := filepath.Join(src, "..rev1", "config.yaml.tpl")
	writeFile(t, realTemplate, symlinkTestTemplate, 0644)
	symlink(t, "..rev1", filepath.Join(src, "..data"))
	link := filepath.Join(src, "config.yaml.tpl")
	symlink(t, filepath.Join("..data", "config.yaml.tpl"), link)

	if err := templates.SearchAndFill(src, "tpl", false, false); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(src, "config.yaml")
	assertContent(t, output, symlinkTestRendered)
	assertContent(t, realTemplate, symlinkTestTemplate)
	assertSymlink(t, link)
}

func TestRegularFileKeepsPermissions(t *testing.T) {
	t.Setenv("SYMLINK_TEST", "rendered")

	for _, inPlace := range []bool{false, true} {
		src := t.TempDir()
		template := filepath.Join(src, "config.yaml.tpl")
		writeFile(t, template, symlinkTestTemplate, 0600)

		if err := templates.SearchAndFill(src, "tpl", false, inPlace); err != nil {
			t.Fatal(err)
		}

		output := template
		if !inPlace {
			output = filepath.Join(src, "config.yaml")
		}
		assertContent(t, output, symlinkTestRendered)
		info, err := os.Stat(output)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Errorf("inPlace=%v: got mode %v, want 0600", inPlace, info.Mode().Perm())
		}
	}
}

// An existing output is truncated and keeps its own mode.
func TestExtensionModeOverwritesExistingRegularOutput(t *testing.T) {
	t.Setenv("SYMLINK_TEST", "rendered")

	src := t.TempDir()
	writeFile(t, filepath.Join(src, "config.yaml.tpl"), symlinkTestTemplate, 0644)
	output := filepath.Join(src, "config.yaml")
	writeFile(t, output, strings.Repeat("old content ", 10), 0600)

	if err := templates.SearchAndFill(src, "tpl", false, false); err != nil {
		t.Fatal(err)
	}
	assertContent(t, output, symlinkTestRendered)
	info, err := os.Stat(output)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Errorf("got mode %v, want 0600", info.Mode().Perm())
	}
}
