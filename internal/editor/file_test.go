package editor

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func openFile(t *testing.T, text string) (*Editor, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "two-sum.py")
	if text != "" {
		if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	e, err := Open(path, Options{Lang: "python3"})
	if err != nil {
		t.Fatal(err)
	}
	return e, path
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSave(t *testing.T) {
	e, path := openFile(t, "x = 1\n")
	if e.Modified() {
		t.Fatal("modified on open")
	}
	keys(e, "ctrl+end")
	typ(e, "y = 2")
	if !e.Modified() {
		t.Fatal("not modified after typing")
	}
	keys(e, "ctrl+s")
	if got := read(t, path); got != "x = 1\ny = 2" {
		t.Errorf("saved %q", got)
	}
	if e.Modified() {
		t.Error("modified after saving")
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v: the file's own mode should be kept", fi.Mode().Perm())
	}
	ents, _ := os.ReadDir(filepath.Dir(path))
	if len(ents) != 1 {
		t.Errorf("left behind: %v", ents)
	}
	// Undo back to the saved text is unmodified again; past it, modified.
	typ(e, "3")
	keys(e, "ctrl+z")
	if e.Modified() {
		t.Error("undone to the saved text, still modified")
	}
	keys(e, "ctrl+z")
	if !e.Modified() {
		t.Error("undone past the save, not modified")
	}
}

func TestSaveNewFile(t *testing.T) {
	e, path := openFile(t, "")
	typ(e, "pass")
	if err := e.Save(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "pass" {
		t.Errorf("%q", got)
	}
}

func TestSaveKeepsCRLF(t *testing.T) {
	e, path := openFile(t, "a\r\nb\r\n")
	keys(e, "end")
	typ(e, "!")
	if err := e.Save(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "a!\r\nb\r\n" {
		t.Errorf("%q", got)
	}
}

// bump writes the file behind the editor's back, with a new mtime.
func bump(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(path, later, later)
}

func TestConflictAsks(t *testing.T) {
	e, path := openFile(t, "mine = 0\n")
	typ(e, "# ")
	bump(t, path, "theirs = 1\n")
	if err := e.Save(); !errors.Is(err, ErrConflict) {
		t.Fatalf("save over a newer file: %v", err)
	}
	if got := read(t, path); got != "theirs = 1\n" {
		t.Fatalf("overwrote the newer file: %q", got)
	}
	if !e.Asking() {
		t.Fatal("not asking")
	}
	// Keys go to the question: r loads the disk's, and ctrl+z brings mine back.
	typ(e, "r")
	if e.Text() != "theirs = 1\n" || e.Asking() || e.Modified() {
		t.Fatalf("after r: %q asking=%v modified=%v", e.Text(), e.Asking(), e.Modified())
	}
	keys(e, "ctrl+z")
	if e.Text() != "# mine = 0\n" {
		t.Errorf("undo after loading: %q", e.Text())
	}
	// y keeps mine over the disk's.
	bump(t, path, "theirs = 2\n")
	keys(e, "ctrl+s")
	if !e.Asking() {
		t.Fatal("not asking the second time")
	}
	typ(e, "y")
	if got := read(t, path); got != "# mine = 0\n" {
		t.Errorf("y: %q", got)
	}
	// esc leaves both as they are.
	typ(e, "x")
	bump(t, path, "theirs = 3\n")
	keys(e, "ctrl+s", "esc")
	if e.Asking() || read(t, path) != "theirs = 3\n" {
		t.Error("esc should leave the disk's file")
	}
}

func TestNewerFileWithNoChangesLoads(t *testing.T) {
	e, path := openFile(t, "a\n")
	bump(t, path, "b\n")
	if e.Check() {
		t.Fatal("asked with nothing to lose")
	}
	if e.Text() != "b\n" {
		t.Errorf("not loaded: %q", e.Text())
	}
	typ(e, "x")
	bump(t, path, "c\n")
	if !e.Check() {
		t.Error("changes of mine and a newer file: should ask")
	}
}

func TestCloseSaves(t *testing.T) {
	e, path := openFile(t, "a\n")
	typ(e, "b")
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "ba\n" {
		t.Errorf("%q", got)
	}
	// With a newer file on disk, close keeps both.
	e2, path2 := openFile(t, "a\n")
	typ(e2, "mine")
	bump(t, path2, "theirs\n")
	if err := e2.Close(); err != nil {
		t.Fatal(err)
	}
	if read(t, path2) != "theirs\n" || read(t, path2+".unsaved") != "minea\n" {
		t.Errorf("disk %q, unsaved %q", read(t, path2), read(t, path2+".unsaved"))
	}
}
