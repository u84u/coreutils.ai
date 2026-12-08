package fsroot

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	errs "github.com/u84u/coreutils.ai/internal/errors"
)

func TestValidatePathEmpty(t *testing.T) {
	_, err := ValidatePath("")
	if err == nil || !errs.IsCode(err, CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for empty path, got %v", err)
	}
}

func TestValidatePathNUL(t *testing.T) {
	_, err := ValidatePath("a\x00b")
	if err == nil || !errs.IsCode(err, CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for NUL path, got %v", err)
	}
}

func TestValidatePathAbsolute(t *testing.T) {
	cases := []string{"/foo", "/abs/path"}
	for _, c := range cases {
		_, err := ValidatePath(c)
		if err == nil || !errs.IsCode(err, CodePathOutsideWorkspace) {
			t.Fatalf("expected PATH_OUTSIDE_WORKSPACE for %q, got %v", c, err)
		}
	}
}

func TestValidatePathVolumeWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("volume-qualified paths are a Windows concept")
	}
	cases := []string{`C:\foo`, `C:foo`, `\\server\share\file`}
	for _, c := range cases {
		_, err := ValidatePath(c)
		if err == nil || !errs.IsCode(err, CodePathOutsideWorkspace) {
			t.Fatalf("expected PATH_OUTSIDE_WORKSPACE for %q, got %v", c, err)
		}
	}
}

func TestValidatePathTraversal(t *testing.T) {
	// Forward-slash traversal is rejected on every platform.
	cases := []string{"..", "a/../b", "a/../../b", "foo/.."}
	for _, c := range cases {
		_, err := ValidatePath(c)
		if err == nil || !errs.IsCode(err, CodePathOutsideWorkspace) {
			t.Fatalf("expected PATH_OUTSIDE_WORKSPACE for %q, got %v", c, err)
		}
	}
	// Backslash is a separator only on Windows.
	if runtime.GOOS == "windows" {
		cases := []string{"..\\foo", "a\\..\\b"}
		for _, c := range cases {
			_, err := ValidatePath(c)
			if err == nil || !errs.IsCode(err, CodePathOutsideWorkspace) {
				t.Fatalf("expected PATH_OUTSIDE_WORKSPACE for %q, got %v", c, err)
			}
		}
	}
}

func TestValidatePathMalformed(t *testing.T) {
	_, err := ValidatePath("a//b")
	if err == nil || !errs.IsCode(err, CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for empty segment, got %v", err)
	}
}

func TestValidatePathValid(t *testing.T) {
	cases := map[string]string{
		".":              ".",
		"README.md":      "README.md",
		"src/main.go":    "src/main.go",
		"foo/./bar":      "foo/bar",
		"unicode/文件.txt": "unicode/文件.txt",
	}
	for in, want := range cases {
		out, err := ValidatePath(in)
		if err != nil {
			t.Fatalf("ValidatePath(%q) unexpected error: %v", in, err)
		}
		if out != want {
			t.Fatalf("ValidatePath(%q) = %q, want %q", in, out, want)
		}
	}
}

func TestValidatePathWindowsSeparators(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("backslash-as-separator is Windows-specific")
	}
	out, err := ValidatePath("sub\\dir\\file.txt")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "sub/dir/file.txt" {
		t.Fatalf("expected POSIX normalization, got %q", out)
	}
}

func TestValidatePathBackslashFilenameLinux(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("backslash is a separator on Windows")
	}
	out, err := ValidatePath("a\\b")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "a\\b" {
		t.Fatalf("expected backslash preserved, got %q", out)
	}
}

func TestRootOpenClose(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer root.Close()

	f, err := root.Open("hello.txt")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	f.Close()

	info, err := root.Stat("hello.txt")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Name() != "hello.txt" {
		t.Fatalf("unexpected name: %s", info.Name())
	}

	entries, err := root.ReadDir(".", 1024)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
}

func TestRootRejectsAbsolute(t *testing.T) {
	dir := t.TempDir()
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, err = root.Open("/etc/hostname")
	if err == nil {
		t.Fatal("expected error for absolute path")
	}
}

func TestRootInRootSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.txt")
	if err := os.WriteFile(target, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink("real.txt", link); err != nil {
		t.Skipf("symlink creation not supported: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	f, err := root.Open("link.txt")
	if err != nil {
		t.Fatalf("in-root symlink should open: %v", err)
	}
	f.Close()
}

func TestRootOutOfRootSymlink(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(filepath.Dir(dir), "outside-secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "escape.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink creation not supported: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, err = root.Open("escape.txt")
	if err == nil {
		t.Fatal("expected error when opening out-of-root symlink through root")
	}
}

func TestRootConcurrent(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer root.Close()

	done := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			if _, err := root.ReadDir(".", 1024); err != nil {
				done <- err
				return
			}
			if _, err := root.Stat("hello.txt"); err != nil {
				done <- err
				return
			}
			done <- nil
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err != nil {
			t.Fatalf("concurrent root use failed: %v", err)
		}
	}
}
