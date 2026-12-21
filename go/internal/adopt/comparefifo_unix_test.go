//go:build unix

package adopt

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"zonewiki/internal/reformat"
)

// adoptFifoOnOpen: the folder as Compare reads it, but a file that the
// walk saw regular is swapped for a pipe no one writes to just before
// it is opened (a swap after Check).
type adoptFifoOnOpen struct {
	fs.FS
	dir, rel string
}

func (f adoptFifoOnOpen) Open(name string) (fs.File, error) {
	if name == f.rel {
		p := filepath.Join(f.dir, filepath.FromSlash(name))
		if err := errors.Join(syscall.Unlink(p), syscall.Mkfifo(p, 0o600)); err != nil {
			return nil, err
		}
	}
	return f.FS.Open(name)
}

// TestAdoptCompareFifoSwappedInRefuses: a pipe swapped in where the
// walk saw a file is refused at once, never waited on (carry b of 8d's
// review: Compare runs under the settings lock from 8h on).
func TestAdoptCompareFifoSwappedInRefuses(t *testing.T) {
	folder, staged := compareFolderAndStage(t)
	tree := compareTree(folder)
	done := make(chan error, 1)
	go func() {
		done <- compareTrees(adoptTree{folder, adoptFifoOnOpen{tree.fsys, folder, "index.md"}}, compareTree(staged), false)
	}()
	select {
	case err := <-done:
		var refused reformat.Refused
		if !errors.As(err, &refused) || !strings.Contains(err.Error(), "can't be compared") {
			t.Errorf("Compare of a pipe: %v; want refused, can't be compared", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Compare waits on a pipe swapped in for a file")
	}
}
