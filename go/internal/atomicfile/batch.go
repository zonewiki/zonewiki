// A batch of writes (StageSynced, StageNew): every file's
// bytes written and synced first, many at a time, then each put under its
// name (Staged.Place), so that a write of many files (an import) waits for
// the disk about once instead of once a file.

package atomicfile

import (
	"io"
	"os"
	"strings"
	"sync"
)

// stagers: how many files a batch writes and syncs at once: enough for the
// disk to take their syncs together (one flush of btrfs' log or ext4's
// journal for many), few enough not to hold many files open.
const stagers = 32

// Staged: a file's new bytes in a temp file beside it (TempGlob), synced
// to disk, not yet under its name: Place puts it there, Drop takes it
// away. Either is called once.
type Staged struct {
	tmp, path string
	create    bool        // Place links, never writing over a file (CreateFrom)
	Size      int64       // how many bytes it holds
	Info      os.FileInfo // the temp as written: once placed, the same file under its name, but for its ctime
}

// StageSynced: WriteSynced of texts[i] to paths[i], up to the rename: each
// text in a temp file beside its target (a link written through, the
// target's mode kept, as Write), synced to disk, stagers at once.
// staged[i] is file i's, or errs[i] why it has none (its temp taken away).
//
// The order holds what WriteSynced's does after a crash of the host: a
// file is under its name (Place) only once its bytes are on disk, so no
// target is ever empty or cut off, whichever of the renames were done; the
// renames themselves are made durable by the folders' sync (SyncDirs,
// once each, in the write's Land) before git commits them.
func StageSynced(paths, texts []string) (staged []*Staged, errs []error) {
	return stageAll(len(paths), func(i int) (*Staged, error) {
		return stage(paths[i], strings.NewReader(texts[i]), 0, true)
	})
}

// StageTexts: StageSynced, each temp synced to disk only when synced
// (the git store's Land, where ZONE_SYNC is off: as Write, up to the
// rename).
func StageTexts(paths, texts []string, synced bool) (staged []*Staged, errs []error) {
	return stageAll(len(paths), func(i int) (*Staged, error) {
		return stage(paths[i], strings.NewReader(texts[i]), 0, synced)
	})
}

// StageNew: CreateFrom of what open(i) reads to paths[i] (synced when
// synced), up to the link, stagers at once, as StageSynced: Place then
// links each under its name, an error (os.ErrExist) where one is there.
func StageNew(paths []string, open func(i int) (io.ReadCloser, error), synced bool) (staged []*Staged, errs []error) {
	return stageAll(len(paths), func(i int) (*Staged, error) {
		r, err := open(i)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return stageNew(paths[i], r, 0o666, synced)
	})
}

// StageWritten: as StageTexts for one file, its bytes what write writes
// into the temp (a Landing's Body): Place renames it onto path.
func StageWritten(path string, write func(io.Writer) error, synced bool) (*Staged, error) {
	return stageBy(path, 0, synced, func(tmp *os.File) error { return write(tmp) })
}

// stageAll: one(i) for each i below n, stagers at once.
func stageAll(n int, one func(i int) (*Staged, error)) ([]*Staged, []error) {
	staged, errs := make([]*Staged, n), make([]error, n)
	sideBySide(n, func(i int) { staged[i], errs[i] = one(i) })
	return staged, errs
}

// sideBySide: one(i) for each i below n, stagers at once; every one has
// ended when it returns.
func sideBySide(n int, one func(i int)) {
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(stagers, n) {
		wg.Go(func() {
			for i := range next {
				one(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}

// stage: r's bytes in a temp file beside the file Write writes for path
// (resolveTarget), with mode mode (0: the target's), synced when synced.
// A failure leaves no temp file.
func stage(path string, r io.Reader, mode os.FileMode, synced bool) (*Staged, error) {
	return stageBy(path, mode, synced, func(tmp *os.File) error {
		_, err := io.Copy(tmp, r)
		return err
	})
}

// stageBy: stage, the temp's bytes those write writes into it.
func stageBy(path string, mode os.FileMode, synced bool, write func(tmp *os.File) error) (*Staged, error) {
	path, mode, err := resolveTarget(path, mode)
	if err != nil {
		return nil, err
	}
	perm := os.FileMode(0o666)
	if mode != 0 {
		perm = 0o600 // others never read it, before its chmod either
	}
	tmp, err := createTemp(path, perm)
	if err != nil {
		return nil, err
	}
	err = write(tmp)
	var n int64
	if err == nil {
		n, err = tmp.Seek(0, io.SeekCurrent)
	}
	if err == nil && mode != 0 {
		err = tmp.Chmod(mode) // before the sync: the mode on disk with the text
	}
	return closeStaged(tmp, &Staged{tmp: tmp.Name(), path: path, Size: n}, err, synced)
}

// stageNew: r's bytes in a temp file beside path, made as a new file
// (0o666 less the umask), synced when synced, for Place to link.
func stageNew(path string, r io.Reader, perm os.FileMode, synced bool) (*Staged, error) {
	tmp, err := createTemp(path, perm)
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(tmp, r)
	return closeStaged(tmp, &Staged{tmp: tmp.Name(), path: path, create: true, Size: n}, err, synced)
}

// closeStaged: tmp synced when synced and closed after err, the write so
// far: s, or the error with tmp taken away.
func closeStaged(tmp *os.File, s *Staged, err error, synced bool) (*Staged, error) {
	if err == nil && synced {
		err = SyncFile(tmp)
	}
	if err == nil {
		s.Info, err = tmp.Stat()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	return s, nil
}

// Place: the staged file under its name, renamed onto it (StageSynced) or
// linked there (StageNew), asking the fault point at write first as
// a synced write does; its temp is gone either way.
func (s *Staged) Place() error { return s.place("write") }

// place: Place, the fault point asked at step ("": not asked).
func (s *Staged) place(step string) error {
	err := beforeRename(s.tmp)
	if err == nil && step != "" {
		err = fault(step, s.path)
	}
	switch {
	case err != nil:
	case s.create:
		err = os.Link(s.tmp, s.path)
	default:
		err = os.Rename(s.tmp, s.path)
		if err == nil {
			return nil
		}
	}
	os.Remove(s.tmp)
	return err
}

// Drop: the staged file's temp taken away, never put under its name.
func (s *Staged) Drop() { os.Remove(s.tmp) }
