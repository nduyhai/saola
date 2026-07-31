package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

type tarEntry struct {
	Name     string
	Typeflag byte
	Body     string
	Linkname string
}

func buildTarGz(t *testing.T, entries []tarEntry) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)

	for _, e := range entries {
		typeflag := e.Typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     e.Name,
			Typeflag: typeflag,
			Mode:     0o644,
			Size:     int64(len(e.Body)),
			Linkname: e.Linkname,
		}
		if typeflag == tar.TypeDir {
			hdr.Mode = 0o755
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("WriteHeader(%q): %v", e.Name, err)
		}
		if typeflag == tar.TypeReg && e.Body != "" {
			if _, err := tw.Write([]byte(e.Body)); err != nil {
				t.Fatalf("Write body for %q: %v", e.Name, err)
			}
		}
	}

	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip Close: %v", err)
	}
	return &buf
}

func TestExtractTarGzStripsTopLevelDirAndNests(t *testing.T) {
	archive := buildTarGz(t, []tarEntry{
		{Name: "skill-go-2.1.0/", Typeflag: tar.TypeDir},
		{Name: "skill-go-2.1.0/SKILL.md", Body: "hello"},
		{Name: "skill-go-2.1.0/nested/", Typeflag: tar.TypeDir},
		{Name: "skill-go-2.1.0/nested/file.md", Body: "world"},
	})

	dest := t.TempDir()
	if err := ExtractTarGz(archive, dest); err != nil {
		t.Fatalf("ExtractTarGz() error = %v, want nil", err)
	}

	got, err := os.ReadFile(filepath.Join(dest, "SKILL.md"))
	if err != nil {
		t.Fatalf("read SKILL.md: %v", err)
	}
	if string(got) != "hello" {
		t.Errorf("SKILL.md = %q, want %q", got, "hello")
	}

	got, err = os.ReadFile(filepath.Join(dest, "nested", "file.md"))
	if err != nil {
		t.Fatalf("read nested/file.md: %v", err)
	}
	if string(got) != "world" {
		t.Errorf("nested/file.md = %q, want %q", got, "world")
	}
}

func TestExtractTarGzEmptyArchive(t *testing.T) {
	archive := buildTarGz(t, []tarEntry{
		{Name: "skill-go-2.1.0/", Typeflag: tar.TypeDir},
	})

	dest := t.TempDir()
	if err := ExtractTarGz(archive, dest); err != nil {
		t.Fatalf("ExtractTarGz() error = %v, want nil", err)
	}

	entries, err := os.ReadDir(dest)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("dest has %d entries, want 0", len(entries))
	}
}

func TestExtractTarGzRejectsPathTraversal(t *testing.T) {
	archive := buildTarGz(t, []tarEntry{
		{Name: "skill-go-2.1.0/../../evil.txt", Body: "pwned"},
	})

	dest := t.TempDir()
	if err := ExtractTarGz(archive, dest); err == nil {
		t.Fatal("ExtractTarGz() error = nil, want error for path traversal entry")
	}

	if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(dest)), "evil.txt")); err == nil {
		t.Fatal("evil.txt was written outside dest — path traversal not blocked")
	}
}

func TestExtractTarGzRejectsSymlink(t *testing.T) {
	archive := buildTarGz(t, []tarEntry{
		{Name: "skill-go-2.1.0/evil-link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
	})

	dest := t.TempDir()
	if err := ExtractTarGz(archive, dest); err == nil {
		t.Fatal("ExtractTarGz() error = nil, want error for symlink entry")
	}
}
