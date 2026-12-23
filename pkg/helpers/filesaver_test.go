// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT license.

package helpers

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Azure/aks-engine-azurestack/pkg/i18n"
)

const sentinel = "do not overwrite"

func writeSentinel(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(sentinel), 0600); err != nil {
		t.Fatal(err)
	}
}

func expectContent(t *testing.T, path, expected string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != expected {
		t.Fatalf("expected %s to contain %q, got %q", path, expected, b)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links are not available: %s", err)
		}
		t.Fatal(err)
	}
}

func TestSaveFile(t *testing.T) {
	t.Parallel()
	f := &FileSaver{Translator: &i18n.Translator{}}
	dir := filepath.Join(t.TempDir(), "parent", "out")

	for _, content := range []string{"first and longer", "second"} {
		if err := f.SaveFileString(dir, "kubeconfig.east us.json", content); err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		expectContent(t, filepath.Join(dir, "kubeconfig.east us.json"), content)
	}
}

func TestSaveFileRejectsPathTraversal(t *testing.T) {
	t.Parallel()
	f := &FileSaver{Translator: &i18n.Translator{}}
	root := t.TempDir()
	outside := filepath.Join(root, "outside")
	writeSentinel(t, outside)

	files := []string{"", ".", "..", "../outside", `..\outside`, "a/../../outside", "sub/file", outside, "outside\x00"}
	if runtime.GOOS == "windows" {
		files = append(files, "C:outside", "file:stream", "NUL")
	}
	for _, file := range files {
		for _, dir := range []string{"", filepath.Join(root, "out")} {
			if err := f.SaveFileString(dir, file, "pwned"); err == nil {
				t.Errorf("expected an error saving file %q in directory %q", file, dir)
			}
		}
	}
	expectContent(t, outside, sentinel)
	if _, err := os.Stat(filepath.Join(root, "out")); !os.IsNotExist(err) {
		t.Errorf("output directory should not be created if the file name is invalid")
	}
}

func TestSaveFileRejectsLinks(t *testing.T) {
	t.Parallel()
	f := &FileSaver{Translator: &i18n.Translator{}}

	t.Run("target file", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		outside := filepath.Join(root, "outside")
		writeSentinel(t, outside)
		dir := filepath.Join(root, "out")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		symlink(t, outside, filepath.Join(dir, "ca.key"))
		if err := f.SaveFileString(dir, "ca.key", "pwned"); err == nil {
			t.Error("expected an error writing to a symbolic link")
		}
		expectContent(t, outside, sentinel)
	})

	t.Run("dangling target file", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		outside := filepath.Join(root, "outside")
		dir := filepath.Join(root, "out")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		symlink(t, outside, filepath.Join(dir, "ca.key"))
		if err := f.SaveFileString(dir, "ca.key", "pwned"); err == nil {
			t.Error("expected an error writing to a dangling symbolic link")
		}
		if _, err := os.Stat(outside); !os.IsNotExist(err) {
			t.Error("link target should not be created")
		}
	})

	expectDirRejected := func(t *testing.T, outside, link string) {
		t.Helper()
		for _, dir := range []string{link, link + string(filepath.Separator)} {
			if err := f.SaveFileString(dir, "ca.key", "pwned"); err == nil {
				t.Errorf("expected an error writing to linked directory %q", dir)
			}
		}
		if _, err := os.Stat(filepath.Join(outside, "ca.key")); !os.IsNotExist(err) {
			t.Error("file should not be created in the link target")
		}
	}

	t.Run("output directory", func(t *testing.T) {
		t.Parallel()
		outside, link := t.TempDir(), filepath.Join(t.TempDir(), "out")
		symlink(t, outside, link)
		expectDirRejected(t, outside, link)
	})

	t.Run("output directory junction", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "windows" {
			t.Skip("junctions are specific to Windows")
		}
		outside, link := t.TempDir(), filepath.Join(t.TempDir(), "out")
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Fatalf("creating junction: %s: %s", err, out)
		}
		expectDirRejected(t, outside, link)
	})
}

func TestUpdateFileFollowsLinks(t *testing.T) {
	t.Parallel()
	f := &FileSaver{Translator: &i18n.Translator{}}
	root := t.TempDir()
	target, link := filepath.Join(root, "target.json"), filepath.Join(root, "apimodel.json")
	writeSentinel(t, target)
	symlink(t, target, link)
	if err := f.UpdateFile(link, []byte("updated")); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	expectContent(t, target, "updated")
}

func TestCreateSaveSSHRejectsPathTraversal(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	key := filepath.Join(root, "id_rsa")
	writeSentinel(t, key)
	if _, _, err := CreateSaveSSH("../id", filepath.Join(root, "out"), &i18n.Translator{}); err == nil {
		t.Error("expected an error creating an SSH key for user ../id")
	}
	expectContent(t, key, sentinel)
}
