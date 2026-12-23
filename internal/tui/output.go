package tui

import (
	"os"
	"sync"
)

// SyncOutput is the program's terminal with writes taken one at a time, so
// images sent straight to the terminal (Options.Send) never land in the
// middle of a frame. It is still an *os.File underneath, so Bubble Tea can
// read the size and set raw mode.
type SyncOutput struct {
	*os.File
	mu sync.Mutex
}

// NewSyncOutput wraps f.
func NewSyncOutput(f *os.File) *SyncOutput { return &SyncOutput{File: f} }

func (o *SyncOutput) Write(b []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.File.Write(b)
}

// Send writes b as one piece (for Options.Send).
func (o *SyncOutput) Send(b []byte) { _, _ = o.Write(b) }
