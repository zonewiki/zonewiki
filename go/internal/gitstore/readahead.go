// The tree walk under the git store's walk of the pages (walk): what
// filepath.WalkDir would hand out, in its order, from the walk's own
// goroutine alone, while a few helpers read the folders it comes to next.

package gitstore

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

const (
	walkReaders = 4  // the goroutines reading one walk's folders, the walk's own among them
	walkAhead   = 16 // the folders helpers have read, or read now, that the walk hasn't come to
)

// walkFolder: a folder the walk goes into, and what reading it gave.
type walkFolder struct {
	rel, path string // its slash path in the wiki ("." the top), and its path on disk
	entries   []fs.DirEntry
	err       error
	read      chan struct{} // closed when a helper has read it
}

// looked: a page's entry with its file's facts, asked while its folder was
// open.
type looked struct {
	fs.DirEntry
	st  fs.FileInfo
	err error
}

// Info: the facts, or why they couldn't be had.
func (l *looked) Info() (fs.FileInfo, error) { return l.st, l.err }

// tree walks the wiki's folder: visit is asked of the entries as
// filepath.WalkDir would, but a folder is judged when the one it lies in
// is come to, and no folder is reached through a link, one swapped in
// after its listing neither. No helper runs and no folder is open once it
// has returned, or page has panicked.
func (w *walker) tree() error {
	root := w.s.root
	fd, openErr := openRoot(root)
	if openErr == nil {
		defer closeRoot(fd)
	}
	st, err := os.Lstat(root) // after the open, so that a link swapped in before it is seen
	if err != nil {
		return err
	}
	if err := rootFolder(root, fs.FileInfoToDirEntry(st)); err != nil {
		return err
	}
	if openErr != nil {
		return openErr
	}
	w.rootFd = fd
	ctx, cancel := context.WithCancel(w.ctx)
	w.ahead = &readAhead{read: func(f *walkFolder) { w.read(ctx, f) }}
	w.ahead.more.L = &w.ahead.mu
	defer w.ahead.end(cancel)
	if err := w.folder(&walkFolder{rel: ".", path: root}); err != filepath.SkipAll {
		return err
	}
	return nil
}

// folder walks f and what lies below it.
func (w *walker) folder(f *walkFolder) error {
	entries, err := w.ahead.take(f)
	if err != nil {
		if err := w.visit(f.path, nil, err); err != nil {
			return ignoreSkip(err)
		}
	}
	subs, err := w.subfolders(f, entries)
	if err != nil {
		return err
	}
	w.ahead.add(subs)
	for _, d := range entries {
		p := filepath.Join(f.path, d.Name())
		switch {
		case !d.IsDir():
			err = w.visit(p, d, nil)
		case w.ctx.Err() != nil:
			err = w.ctx.Err()
		case len(subs) > 0 && subs[0].path == p:
			sub := subs[0]
			subs = subs[1:]
			err = w.folder(sub)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// subfolders: those of f's entries the walk goes into (pageAt), in order:
// judged before any is read ahead, so that none is read which the name
// rules or the scope refuse (.git).
func (w *walker) subfolders(f *walkFolder, entries []fs.DirEntry) ([]*walkFolder, error) {
	var subs []*walkFolder
	for _, d := range entries {
		if !d.IsDir() {
			continue
		}
		p := filepath.Join(f.path, d.Name())
		switch _, err := w.s.pageAt(w.in, w.s.root, p, d); {
		case err == filepath.SkipDir:
		case err != nil:
			return nil, err
		default:
			subs = append(subs, &walkFolder{rel: f.below(d.Name()), path: p, read: make(chan struct{})})
		}
	}
	return subs, nil
}

// below: the rel of name in f.
func (f *walkFolder) below(name string) string {
	if f.rel == "." {
		return name
	}
	return f.rel + "/" + name
}

// read reads f, on a helper too: its entries sorted as os.ReadDir sorts
// them, and for a walk that wants the files' facts each page of the
// scope's looked at in the open folder (looker). ctx's end leaves the
// facts not yet asked its error.
func (w *walker) read(ctx context.Context, f *walkFolder) {
	dir, err := openBelow(w.rootFd, w.s.root, f.rel)
	if err != nil {
		f.err = err
		return
	}
	defer dir.Close()
	f.entries, f.err = dir.ReadDir(-1)
	slices.SortFunc(f.entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	if w.facts {
		look := looker(dir)
		pages := make([]looked, len(f.entries)) // one allocation, not one a page
		for i, d := range f.entries {
			slug, ok := strings.CutSuffix(d.Name(), ".md")
			if !ok || !d.Type().IsRegular() || !w.in.Covers(f.below(slug)) {
				continue
			}
			l := &pages[i]
			l.DirEntry, l.err = d, ctx.Err()
			if l.err == nil {
				l.st, l.err = look(d)
			}
			f.entries[i] = l
		}
	}
	if err := throughNoLink(dir, f.path); err != nil {
		f.entries, f.err = nil, err
	}
}

// readAhead: the folders one walk is going to come to, and the helpers
// reading them (tree). With one core there is no helper, and the walk
// reads each folder as it comes to it.
type readAhead struct {
	read    func(*walkFolder)
	mu      sync.Mutex    // of what follows, but running
	more    sync.Cond     // next, taken or ended changed
	next    []*walkFolder // not read yet, the one the walk comes to first at the end
	helpers int
	taken   int // by helpers, the walk not having come to them
	ended   bool
	running sync.WaitGroup
}

// add: the walk comes to subs next, in their order, before what it was
// told of earlier. A helper more is started for each that the walk won't
// read at once itself, up to walkReaders and the cores.
func (a *readAhead) add(subs []*walkFolder) {
	if len(subs) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, f := range slices.Backward(subs) {
		a.next = append(a.next, f)
	}
	for most := min(walkReaders, runtime.GOMAXPROCS(0), len(a.next)) - 1; a.helpers < most; a.helpers++ {
		a.running.Go(a.help)
	}
	a.more.Broadcast()
}

// help reads folders ahead until end. The one the walk comes to first is
// left to the walk, which would only wait for it.
func (a *readAhead) help() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for {
		for !a.ended && (len(a.next) < 2 || a.taken >= walkAhead) {
			a.more.Wait()
		}
		if a.ended {
			return
		}
		i := len(a.next) - 2
		f := a.next[i]
		a.next = slices.Delete(a.next, i, i+1)
		a.taken++
		a.mu.Unlock()
		a.read(f)
		close(f.read)
		a.mu.Lock()
	}
}

// take: what is in f, the folder the walk has come to: read here where no
// helper has taken it (it is the last of next then), else waited for. f
// lets go of it.
func (a *readAhead) take(f *walkFolder) ([]fs.DirEntry, error) {
	a.mu.Lock()
	last := len(a.next) - 1
	switch {
	case f.read == nil: // the top, never in next
		a.mu.Unlock()
		a.read(f)
	case last >= 0 && a.next[last] == f:
		a.next = a.next[:last]
		a.mu.Unlock()
		a.read(f)
	default:
		a.mu.Unlock()
		<-f.read
		a.mu.Lock()
		a.taken--
		a.more.Signal()
		a.mu.Unlock()
	}
	entries := f.entries
	f.entries = nil
	return entries, f.err
}

// end stops the helpers (cancel ends what they read) and waits for them.
func (a *readAhead) end(cancel context.CancelFunc) {
	cancel()
	a.mu.Lock()
	a.ended = true
	a.more.Broadcast()
	a.mu.Unlock()
	a.running.Wait()
}
