package archiver

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDestRender(t *testing.T) {
	a, err := New("{{.Edition}}/{{.Author}}/{{.WorkNumber}}.{{.Ext}}", false)
	if err != nil {
		t.Fatal(err)
	}
	d, err := a.Dest(ParsedInput{Edition: "5", Author: "张三", WorkNumber: "1", Ext: "jpg"})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Clean("5/张三/1.jpg")
	if d != want {
		t.Errorf("got %q want %q", d, want)
	}
}

func TestArchiveCopy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	if err := os.WriteFile(src, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := New("{{.Edition}}/{{.Author}}/{{.WorkNumber}}.{{.Ext}}", false)
	rel, err := a.Dest(ParsedInput{Edition: "5", Author: "z", WorkNumber: "1", Ext: "txt"})
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "out", rel)
	res, err := a.Archive(src, dest)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Copied {
		t.Error("expected copied flag")
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello" {
		t.Errorf("content: got %q", got)
	}
	if _, err := os.Stat(src); err != nil {
		t.Error("source should remain after copy")
	}
}

func TestArchiveConflict(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dst := filepath.Join(dir, "dst.txt")
	os.WriteFile(src, []byte("new"), 0o644)
	os.WriteFile(dst, []byte("old"), 0o644)
	a, _ := New("x", false)
	_, err := a.Archive(src, dst)
	if !IsConflict(err) {
		t.Fatalf("expected conflict error, got %v", err)
	}
	got, _ := os.ReadFile(dst)
	if string(got) != "old" {
		t.Error("destination should be unchanged without overwrite flag")
	}
}

func TestArchiveOverwrite(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dst := filepath.Join(dir, "dst.txt")
	os.WriteFile(src, []byte("new"), 0o644)
	os.WriteFile(dst, []byte("old"), 0o644)
	a, _ := New("x", true)
	if _, err := a.Archive(src, dst); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dst)
	if string(got) != "new" {
		t.Errorf("content after overwrite: got %q", got)
	}
}

func TestRollback(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "a", "b", "1.txt")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := New("x", false)
	res := a.Rollback([]Mapping{{Source: "s", Dest: dst}})
	if len(res.Removed) != 1 {
		t.Fatalf("removed: got %d want 1", len(res.Removed))
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Error("destination should be removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); !os.IsNotExist(err) {
		t.Error("empty parent dirs should be cleaned up")
	}
}

func TestRollbackMissing(t *testing.T) {
	dir := t.TempDir()
	a, _ := New("x", false)
	res := a.Rollback([]Mapping{{Source: "s", Dest: filepath.Join(dir, "nope.txt")}})
	if len(res.Missing) != 1 {
		t.Fatalf("missing: got %d want 1", len(res.Missing))
	}
}

func TestBadTemplate(t *testing.T) {
	if _, err := New("{{.Edition", false); err == nil {
		t.Fatal("expected template parse error")
	}
}
