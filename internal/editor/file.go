package editor

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// ErrConflict: the file changed on disk since the editor read or wrote
// it, and the editor's text differs; it is asking what to do.
var ErrConflict = errors.New("the file changed on disk")

// disk is the file as the editor last saw it.
type disk struct {
	exists bool
	mod    time.Time
	size   int64
	text   string
}

// Open is an editor on the file at path (empty if there is none yet).
func Open(path string, o Options) (*Editor, error) {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	e := New(string(b), o)
	e.path = path
	e.disk = stat(path, string(b))
	return e, nil
}

// Path is the file's path.
func (e *Editor) Path() string { return e.path }

func stat(path, text string) disk {
	fi, err := os.Stat(path)
	if err != nil {
		return disk{text: text}
	}
	return disk{exists: true, mod: fi.ModTime(), size: fi.Size(), text: text}
}

// onDisk reads the file again if it changed; changed is false when it is
// as the editor last saw it.
func (e *Editor) onDisk() (text string, changed bool, err error) {
	fi, err := os.Stat(e.path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil // gone: saving puts it back
	}
	if err != nil {
		return "", false, err
	}
	if e.disk.exists && fi.ModTime().Equal(e.disk.mod) && fi.Size() == e.disk.size {
		return e.disk.text, false, nil
	}
	b, err := os.ReadFile(e.path)
	if err != nil {
		return "", false, err
	}
	return string(b), string(b) != e.disk.text, nil
}

// Save writes the file if it has changes. When the file changed on disk
// underneath (and differs from the editor's text) it does not write: it
// returns ErrConflict and asks in the bar.
func (e *Editor) Save() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.save(false)
}

func (e *Editor) save(force bool) error {
	if e.path == "" {
		return nil
	}
	text := e.contents()
	if !force {
		disk, changed, err := e.onDisk()
		if err != nil {
			return err
		}
		if changed {
			if disk == text {
				// Someone wrote what we have: nothing to do.
				e.disk = stat(e.path, disk)
				e.savedID = e.hist.top()
				return nil
			}
			if !e.modified() {
				// No changes of ours: take theirs.
				e.reloadFrom(disk, false)
				return nil
			}
			e.ask = true
			return ErrConflict
		}
		if !e.modified() && e.disk.exists {
			return nil
		}
	}
	if err := writeAtomic(e.path, []byte(text)); err != nil {
		return err
	}
	e.disk = stat(e.path, text)
	e.savedID = e.hist.top()
	e.ask = false
	return nil
}

func (e *Editor) saveNote() tea.Cmd {
	wasMod := e.modified()
	switch err := e.save(false); {
	case errors.Is(err, ErrConflict):
		return nil // the bar asks
	case err != nil:
		return e.setNote("Could not save: "+err.Error(), false)
	case !wasMod:
		return e.setNote("Saved · no changes", true)
	}
	return e.setNote("Saved "+filepath.Base(e.path), true)
}

// writeAtomic writes path through a temporary file in the same folder, so
// the file is never half written.
func writeAtomic(path string, b []byte) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".leet-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmp)
		}
	}()
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return nil
}

// reloadFrom puts the disk's text in, as one step (ctrl+z brings yours
// back).
func (e *Editor) reloadFrom(text string, undoable bool) {
	if undoable {
		e.begin("", false)
		e.edit(Pos{0, 0}, e.buf.end(), stripCR(text))
		e.commit()
	} else {
		cur := e.cur
		top := e.top
		e.setText(text)
		e.hist = history{next: e.hist.next}
		e.cur, e.top = e.buf.clamp(cur), top
	}
	e.anchor = nil
	e.disk = stat(e.path, text)
	e.savedID = e.hist.top()
	e.ask = false
	e.afterMove(false)
}

func stripCR(s string) string {
	b := []byte(s)
	out := b[:0]
	for i := 0; i < len(b); i++ {
		if b[i] == '\r' && i+1 < len(b) && b[i+1] == '\n' {
			continue
		}
		out = append(out, b[i])
	}
	return string(out)
}

// Check looks at the file on disk (when the editor is shown again): with
// no changes of yours a newer file is loaded; with changes, the editor
// asks. It reports whether it is asking.
func (e *Editor) Check() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.path == "" {
		return false
	}
	disk, changed, err := e.onDisk()
	if err != nil || !changed {
		return e.ask
	}
	text := e.contents()
	switch {
	case disk == text:
		e.disk = stat(e.path, disk)
	case !e.modified():
		e.reloadFrom(disk, false)
	default:
		e.ask = true
	}
	return e.ask
}

func (e *Editor) askKey(k Key) tea.Cmd {
	switch {
	case k.Code == CodeRune && !k.Ctrl && !k.Alt && (k.Rune == 'y' || k.Rune == 'Y' || k.Rune == 'k'):
		if err := e.save(true); err != nil {
			return e.setNote("Could not save: "+err.Error(), false)
		}
		return e.setNote("Saved yours over the file on disk", true)
	case k.Code == CodeRune && !k.Ctrl && !k.Alt && (k.Rune == 'r' || k.Rune == 'R' || k.Rune == 'l'):
		disk, _, err := e.onDisk()
		if err != nil {
			return e.setNote(err.Error(), false)
		}
		e.reloadFrom(disk, true)
		return e.setNote("Loaded the file from disk · ctrl+z brings yours back", true)
	case k.Code == CodeEsc, k.Code == CodeRune && !k.Ctrl && (k.Rune == 'n' || k.Rune == 'N'):
		e.ask = false
		return e.setNote("Not saved: the file on disk is newer", false)
	}
	return nil
}

// Close saves (it is the last chance: on a dropped session, quitting,
// closing the problem). If the file changed on disk underneath, the
// editor's text goes beside it as <file>.unsaved rather than over it.
func (e *Editor) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	err := e.save(false)
	if errors.Is(err, ErrConflict) {
		err = writeAtomic(e.path+".unsaved", []byte(e.contents()))
		e.ask = false
	}
	if err == nil {
		e.closed = true
	}
	return err
}
