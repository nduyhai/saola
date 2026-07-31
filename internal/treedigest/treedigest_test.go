package treedigest

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestHashEmptyTreeIsDeterministic(t *testing.T) {
	dir := t.TempDir()

	got, err := Hash(dir)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	// sha256 of the empty string, since an empty tree contributes no lines.
	const wantEmpty = "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if got != wantEmpty {
		t.Errorf("Hash(empty) = %q, want %q", got, wantEmpty)
	}
}

func TestHashOneFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), "hello")

	got, err := Hash(dir)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if got == "" {
		t.Fatal("Hash returned empty digest")
	}

	got2, err := Hash(dir)
	if err != nil {
		t.Fatalf("Hash (again): %v", err)
	}
	if got != got2 {
		t.Errorf("Hash is not stable across repeated calls: %q != %q", got, got2)
	}
}

func TestHashNestedDirectories(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "top.txt"), "top")
	writeFile(t, filepath.Join(dir, "a", "b", "deep.txt"), "deep")

	got, err := Hash(dir)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if got == "" {
		t.Fatal("Hash returned empty digest")
	}
}

func TestHashDeterministicRegardlessOfCreationOrder(t *testing.T) {
	dirA := t.TempDir()
	writeFile(t, filepath.Join(dirA, "a.txt"), "A")
	writeFile(t, filepath.Join(dirA, "b.txt"), "B")
	writeFile(t, filepath.Join(dirA, "sub", "c.txt"), "C")

	dirB := t.TempDir()
	writeFile(t, filepath.Join(dirB, "sub", "c.txt"), "C")
	writeFile(t, filepath.Join(dirB, "b.txt"), "B")
	writeFile(t, filepath.Join(dirB, "a.txt"), "A")

	gotA, err := Hash(dirA)
	if err != nil {
		t.Fatalf("Hash(dirA): %v", err)
	}
	gotB, err := Hash(dirB)
	if err != nil {
		t.Fatalf("Hash(dirB): %v", err)
	}
	if gotA != gotB {
		t.Errorf("Hash depends on filesystem creation order: %q != %q", gotA, gotB)
	}
}

func TestHashChangesWhenFileContentModified(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), "original")
	before, err := Hash(dir)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	writeFile(t, filepath.Join(dir, "a.txt"), "modified")
	after, err := Hash(dir)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	if before == after {
		t.Error("Hash did not change when file content was modified")
	}
}

func TestHashChangesWhenFileAdded(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), "a")
	before, err := Hash(dir)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	writeFile(t, filepath.Join(dir, "b.txt"), "b")
	after, err := Hash(dir)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	if before == after {
		t.Error("Hash did not change when a file was added")
	}
}

func TestHashChangesWhenFileRemoved(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), "a")
	writeFile(t, filepath.Join(dir, "b.txt"), "b")
	before, err := Hash(dir)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	if err := os.Remove(filepath.Join(dir, "b.txt")); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	after, err := Hash(dir)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	if before == after {
		t.Error("Hash did not change when a file was removed")
	}
}

func TestHashEmptyDirectoryDoesNotAffectDigest(t *testing.T) {
	dirWithEmpty := t.TempDir()
	writeFile(t, filepath.Join(dirWithEmpty, "a.txt"), "a")
	if err := os.MkdirAll(filepath.Join(dirWithEmpty, "empty", "nested"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	dirWithoutEmpty := t.TempDir()
	writeFile(t, filepath.Join(dirWithoutEmpty, "a.txt"), "a")

	gotWith, err := Hash(dirWithEmpty)
	if err != nil {
		t.Fatalf("Hash(dirWithEmpty): %v", err)
	}
	gotWithout, err := Hash(dirWithoutEmpty)
	if err != nil {
		t.Fatalf("Hash(dirWithoutEmpty): %v", err)
	}

	if gotWith != gotWithout {
		t.Errorf("empty directories affected the digest: %q != %q", gotWith, gotWithout)
	}
}

func TestHashRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "real.txt"), "real")

	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(filepath.Join(dir, "real.txt"), link); err != nil {
		t.Skipf("symlink creation unsupported in this environment: %v", err)
	}

	if _, err := Hash(dir); err == nil {
		t.Fatal("Hash succeeded on a tree containing a symlink, want error")
	}
}
