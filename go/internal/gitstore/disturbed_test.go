package gitstore

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// disturbedHand: a person's edits, by the page's path, each failing the test.
type disturbedHand struct{ t *testing.T }

func (h disturbedHand) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

// replaces: a new file with the edit renamed over path, as an editor does.
func (h disturbedHand) replaces(path string) {
	h.must(os.WriteFile(path+".hand", []byte("# Hand!\n"), 0o644))
	h.must(os.Rename(path+".hand", path))
}

// keepsTimes: the edit written into the file at path, as long as what it
// held, its mtime put back: only its ctime tells.
func (h disturbedHand) keepsTimes(path string) {
	st, err := os.Lstat(path)
	h.must(err)
	time.Sleep(20 * time.Millisecond) // past a coarse clock's tick
	h.must(os.WriteFile(path, []byte("# Hand!\n"), 0o644))
	h.must(os.Chtimes(path, st.ModTime(), st.ModTime()))
}

// loops: path's folder set aside, a link to itself in its place: path can't
// be looked at.
func (h disturbedHand) loops(path string) {
	dir := filepath.Dir(path)
	h.must(os.Rename(dir, dir+".was"))
	h.must(os.Symlink(filepath.Base(dir), dir))
}

// upload: a write of a page's file.
func (h disturbedHand) upload(rel string) storage.Write {
	return storage.Write{Rel: rel, Size: 3, Body: func(w io.Writer) error { _, err := io.WriteString(w, "png"); return err }}
}

// An edit by hand of a file a landing placed or took away, made before its
// commit, refuses it (storage.ErrPutBack), and may still be in git's index or
// in a commit git calls failed: a sync is due, also where the file can't be looked at,
// which alone says nothing of a change: written, not committed (storage.ErrUnsure),
// also where a second look would have told, and where the sync before the commit
// failed, however the files lie. A
// landing nobody disturbed owes nothing, or every save would cost a sync.
func TestGitstoreALandingDisturbedByHandIsDue(t *testing.T) {
	text := storagetest.Text("# Saved\n")
	save := []storage.Write{{Rel: "main/a.md", Text: text}}
	remove := []storage.Write{{Rel: "main/a.md"}}
	move := []storage.Write{{Rel: "main/c.md", From: "main/a.md"}}
	moveText := []storage.Write{{Rel: "main/c.md", From: "main/a.md", Text: text}}
	rounds := []storage.Write{{Rel: "main/a.md", Text: text, Durable: true}, {Rel: "main/c.md", From: "main/a.md"}}
	two := []storage.Write{{Rel: "main/a.md", Text: text}, {Rel: "main/b.md", Text: text}}
	const every = "every file"
	const placing = "main/b.md" // the edit comes as this write is placed, not before the commit
	for name, c := range map[string]struct {
		writes []storage.Write
		hand   func(h disturbedHand, path string) // nil: nobody's
		rel    string                             // whose file
		during string                             // placing, or "": before the commit
		fails  bool                               // git calls the commit failed
		blind  string                             // the file that can't be looked at, every: none can
		once   bool                               // but for its first look alone
		unseen bool                               // none was seen changed
		stops  storage.Step                       // the step that fails, the edit made as it does
		bare   bool                               // a wiki without a history
		also   []string                           // the landing's Also
	}{
		"a save":                           {writes: save},
		"a new page":                       {writes: []storage.Write{{Rel: "main/new/d.md", Text: text}}},
		"a delete":                         {writes: remove},
		"a move":                           {writes: move},
		"a move with a text":               {writes: moveText},
		"written, then moved":              {writes: rounds},
		"two saves":                        {writes: two},
		"a save called failed":             {writes: save, fails: true},
		"a save, replaced":                 {writes: save, hand: disturbedHand.replaces, rel: "main/a.md"},
		"a save, written into":             {writes: save, hand: disturbedHand.keepsTimes, rel: "main/a.md"},
		"a save, replaced while placing":   {writes: two, hand: disturbedHand.replaces, rel: "main/a.md", during: placing},
		"a delete, the file back":          {writes: remove, hand: disturbedHand.replaces, rel: "main/a.md"},
		"a delete called failed, the same": {writes: remove, hand: disturbedHand.replaces, rel: "main/a.md", fails: true},
		"a delete that can't be looked at": {writes: remove, hand: disturbedHand.loops, rel: "main/a.md", unseen: true},
		"a save, unseen once":              {writes: save, blind: "main/a.md", once: true, unseen: true},
		"a save, unseen":                   {writes: save, blind: every, unseen: true},
		"a delete, unseen":                 {writes: remove, blind: every, unseen: true},
		"a move, unseen":                   {writes: move, blind: every, unseen: true},
		"an upload, unseen":                {writes: []storage.Write{disturbedHand{t}.upload("main/_assets/p.png")}, blind: every, unseen: true},
		"a save called failed, unseen":     {writes: save, blind: every, unseen: true, fails: true},
		"unseen once, then replaced":       {writes: save, hand: disturbedHand.replaces, rel: "main/a.md", blind: "main/a.md", once: true},
		"a sync that fails, replaced":      {writes: save, hand: disturbedHand.replaces, rel: "main/a.md", stops: storage.StepSync},
		"a sync that fails":                {writes: save, unseen: true, stops: storage.StepSync},
		"a sync that fails, unseen":        {writes: save, blind: every, unseen: true, stops: storage.StepSync},
		"a step that fails, replaced":      {writes: save, hand: disturbedHand.replaces, rel: "main/a.md", stops: storage.StepCommit},
		"a step that fails, unseen":        {writes: save, blind: every, unseen: true, stops: storage.StepCommit},
		"no history":                       {writes: save, bare: true},
		"no history, a folder beside it":   {writes: save, also: []string{"main"}, bare: true}, // no commit takes it, so it isn't looked at
		"no history, replaced":             {writes: save, hand: disturbedHand.replaces, rel: "main/a.md", bare: true},
		"no history, unseen":               {writes: save, blind: every, unseen: true, bare: true},
		"unseen beside one replaced":       {writes: two, hand: disturbedHand.replaces, rel: "main/a.md", blind: "main/b.md"},
		"a move, the old name back":        {writes: move, hand: disturbedHand.replaces, rel: "main/a.md"},
		"a move, the new name replaced":    {writes: move, hand: disturbedHand.replaces, rel: "main/c.md"},
		"a move with a text, replaced":     {writes: moveText, hand: disturbedHand.replaces, rel: "main/c.md"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var st *Store
			edit := func() {
				if c.hand != nil {
					c.hand(disturbedHand{t}, filepath.Join(st.root, filepath.FromSlash(c.rel)))
				}
			}
			at := storage.StepCommit
			if c.bare || c.stops != "" {
				at = cmp.Or(c.stops, storage.StepSync)
			}
			hooks := storage.Hooks{Step: func(step storage.Step, _ storage.Landing) error {
				if step == at && c.during == "" {
					edit()
				}
				if step == c.stops {
					return syscall.EIO
				}
				return nil
			}}
			st, _ = gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
			blinded := false
			st.failAt = func(what, path string) error {
				if what == "look" {
					if c.blind != "" && !(c.once && blinded) && (c.blind == every || path == filepath.Join(st.root, filepath.FromSlash(c.blind))) {
						blinded = true
						return syscall.EIO
					}
					return nil
				}
				if c.during != "" && path == filepath.Join(st.root, filepath.FromSlash(c.during)) {
					edit()
				}
				return nil
			}
			due := false
			st.opts.Git, st.opts.Sync, st.opts.KeptUnsynced = &keptGit{Git: st.opts.Git, fails: c.fails}, true, &due
			if c.bare {
				st.opts.Git, st.opts.NoHistory = nil, true
			}
			d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Land", Writes: c.writes, Also: c.also})
			if refused := c.fails || c.hand != nil || c.unseen; (err != nil) != refused {
				t.Fatal(err)
			}
			if back := c.hand != nil && !c.unseen; errors.Is(err, storage.ErrPutBack) != back || back && len(d.Changed) > 0 {
				t.Errorf("%+v, %v; want ErrPutBack %v", d, err, back)
			}
			if c.unseen && (!errors.Is(err, storage.ErrUnsure) || !errors.Is(err, storage.ErrNotCommitted) || errors.Is(err, storage.ErrChanged) ||
				errors.Is(err, storage.ErrTakeBack) || len(d.Written) != len(c.writes) || d.Version != "" || c.blind != "" && !strings.Contains(err.Error(), ": "+syscall.EIO.Error())) {
				t.Errorf("%+v, %v; want all written, not committed, as they aren't known to be there for good, and why", d, err)
			}
			if want := (c.hand != nil || c.blind == every) && c.stops == "" && !c.bare; due != want { // git has read none of it where it stopped
				t.Errorf("due: %v, want %v", due, want)
			}
		})
	}
}

// What the look before a commit can't tell is no change: a file without a stamp
// that holds none of the landing's texts, one that can't be read, one of Also's
// that couldn't be looked at. A stamp that differs tells a move changed, a text that
// reads otherwise a save.
func TestGitstoreWhatCantBeToldIsNoChange(t *testing.T) {
	t.Parallel()
	save := storage.Landing{Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# Saved\n")}}}
	move := storage.Landing{Writes: []storage.Write{{Rel: "main/c.md", From: "main/a.md"}}}
	also := storage.Landing{Also: []string{"main/a.md"}}
	module := func(h disturbedHand, path string) { // a repository of its own there
		h.must(os.Remove(path))
		h.must(os.MkdirAll(filepath.Join(path, ".git"), 0o755))
	}
	seenAgain := func(h disturbedHand, path string) {
		h.must(os.Remove(filepath.Dir(path)))
		h.must(os.Rename(filepath.Dir(path)+".was", filepath.Dir(path)))
	}
	other := map[string]storage.Stamp{"main/a.md": {}, "main/c.md": {}} // as before a chmod
	unreadable := func(h disturbedHand, path string) { gitLandUnreadable(h.t, path, 0) }
	for name, c := range map[string]struct {
		l     storage.Landing
		at    map[string]storage.Stamp
		hand  func(h disturbedHand, path string) // of main/a.md
		want  error
		first func(h disturbedHand, path string) // before the first look
	}{
		"a save, no stamp":               {save, nil, nil, nil, nil},
		"a save, no stamp, unread":       {save, nil, unreadable, storage.ErrUnsure, nil},
		"a save, another stamp":          {save, other, nil, nil, nil},
		"a save, no stamp, edited":       {save, nil, disturbedHand.keepsTimes, storage.ErrPutBack, nil},
		"a move, no stamp":               {move, nil, nil, storage.ErrUnsure, nil},
		"a move, another stamp":          {move, other, nil, storage.ErrPutBack, nil},
		"there already":                  {also, nil, nil, nil, nil},
		"there already, not to see":      {also, nil, disturbedHand.loops, storage.ErrUnsure, nil},
		"there already, now a folder":    {also, nil, func(h disturbedHand, path string) { h.must(os.Remove(path)); h.must(os.Mkdir(path, 0o755)) }, storage.ErrPutBack, nil},
		"there already, seen again":      {also, nil, seenAgain, storage.ErrUnsure, disturbedHand.loops},
		"a repository there":             {also, nil, nil, nil, module},
		"a repository there, not to see": {also, nil, unreadable, storage.ErrUnsure, module},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
			p, err := st.plan(c.l)
			if err == nil {
				err = p.stage(false)
			}
			if err == nil {
				err = p.lookBefore()
			}
			if err == nil {
				_, err = p.place()
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.first != nil {
				c.first(disturbedHand{t}, filepath.Join(st.root, "main", "a.md"))
			}
			still := stillLies(st.root, c.l, func() ([]string, []unseenFile) { return p.disturbed(c.at) })
			if c.hand != nil {
				c.hand(disturbedHand{t}, filepath.Join(st.root, "main", "a.md"))
			}
			if err := still(); !errors.Is(err, c.want) || (err == nil) != (c.want == nil) {
				t.Errorf("%v, want %v", err, c.want)
			}
		})
	}
}

// A landing refused over an edit by hand is answered once that edit is on
// disk, its text before its name, or a power cut could bring the refused
// text back; where the disk refuses, it stays refused and says so. One nobody
// disturbed syncs nothing after its commit.
func TestGitstoreAHandsEditIsSyncedBeforeTheRefusal(t *testing.T) {
	text := []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# Saved\n")}}
	land := func(st *Store) (storage.Landed, error) {
		return st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: text})
	}
	lay := func(st *Store) (storage.Landed, error) {
		return LandPaths(&st.opts, st.root, storage.Landing{User: "alice", Message: "Save"}, []string{"main/a.md"})
	}
	replaces := disturbedHand.replaces
	removes := func(h disturbedHand, path string) { h.must(os.Remove(path)) }
	pipes := func(h disturbedHand, path string) {
		h.must(os.Remove(path))
		h.must(syscall.Mkfifo(path, 0o600)) // its opening would wait for a writer
	}
	links := func(h disturbedHand, path string) {
		out := filepath.Join(h.t.TempDir(), "out.md")
		h.must(os.WriteFile(out, []byte("elsewhere\n"), 0o600))
		h.must(os.Remove(path))
		h.must(os.Symlink(out, path))
	}
	folders := []string{".", "main"}
	for name, c := range map[string]struct {
		land   func(st *Store) (storage.Landed, error)
		hand   func(h disturbedHand, path string) // nil: nobody's
		file   bool                               // the hand's file is synced, first
		broken bool                               // the disk refuses the folder's sync
	}{
		"nobody":                     {land: land},
		"replaced":                   {land: land, hand: replaces, file: true},
		"removed":                    {land: land, hand: removes},
		"a pipe there":               {land: land, hand: pipes},
		"a link out of the wiki":     {land: land, hand: links},
		"replaced, the disk refuses": {land: land, hand: replaces, file: true, broken: true},
		"in place already, replaced": {land: lay, hand: replaces, file: true},
		"deleted, made again by hand": {land: func(st *Store) (storage.Landed, error) {
			return st.Land(context.Background(), storage.Landing{User: "alice", Message: "Delete", Writes: []storage.Write{{Rel: "main/a.md"}}})
		}, hand: func(h disturbedHand, path string) {
			h.must(os.MkdirAll(filepath.Dir(path), 0o755))
			h.must(os.WriteFile(path, []byte("# Hand!\n"), 0o644))
		}, file: true},
	} {
		t.Run(name, func(t *testing.T) {
			var st *Store
			var mu sync.Mutex
			var after []string // synced since the commit's step, .git's aside
			over := false
			st, _ = gitLandStore(t, storagetest.Rules(), storage.Hooks{Step: func(step storage.Step, _ storage.Landing) error {
				if step == storage.StepCommit {
					if over = true; c.hand != nil {
						c.hand(disturbedHand{t}, filepath.Join(st.root, "main", "a.md"))
					}
				}
				return nil
			}}, map[string]string{"main/a.md": "# A\n"})
			st.opts.Sync = true
			was := atomicfile.SyncFile
			t.Cleanup(func() { atomicfile.SyncFile = was })
			atomicfile.SyncFile = func(f *os.File) error {
				mu.Lock()
				defer mu.Unlock()
				rel, err := filepath.Rel(st.root, f.Name())
				if !over || strings.HasPrefix(rel, ".git") {
					return err
				}
				if after = append(after, filepath.ToSlash(rel)); c.broken && rel == "main" {
					return errors.New("the disk refuses")
				}
				return err
			}
			d, err := c.land(st)
			if c.hand == nil {
				if err != nil || d.Version == "" || after != nil {
					t.Errorf("%+v, %v, synced %q after the commit; want a save, nothing synced", d, err, after)
				}
				return
			}
			if !errors.Is(err, storage.ErrPutBack) || !errors.Is(err, storage.ErrChanged) || d.Version != "" || strings.Contains(err.Error(), "the disk refuses") != c.broken {
				t.Errorf("%+v, %v; want it refused as changed, a failed sync said", d, err)
			}
			if c.file && len(after) > 0 && after[0] == "main/a.md" {
				after = after[1:]
			} else if c.file {
				t.Errorf("synced %q, want the hand's file first", after)
			}
			if slices.Sort(after); !slices.Equal(after, folders) {
				t.Errorf("synced %q, want the folders %q once each", after, folders)
			}
		})
	}
}

// disturbedAtCommit: a git before whose commit edit is made, after the
// landing's last look at its files (stillLies).
type disturbedAtCommit struct {
	Git
	edit func()
}

func (g disturbedAtCommit) RunGitPaths(paths []string, args ...string) gitrepo.Result {
	if slices.Contains(args, "commit") {
		g.edit()
	}
	return g.Git.RunGitPaths(paths, args...)
}

// The write after a delete disturbed as git commits it syncs the commit that
// took the edit in before it writes over it.
func TestGitstoreAnEditWithinADeleteIsSyncedBeforeAWriteOverIt(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
	due, git := false, st.opts.Git
	st.opts.Git = disturbedAtCommit{git, func() {
		st.opts.Git = git
		disturbedHand{t}.replaces(filepath.Join(st.root, "main", "a.md"))
	}}
	st.opts.Sync, st.opts.KeptUnsynced = true, &due
	st.opts.SyncWhole = gitrepo.Repo{Dir: st.root, Sync: true}.SyncWhole
	branch := syncNamesGit(t, st, "symbolic-ref", "HEAD")
	var held []string // what the page held at each sync of the branch
	syncNamesSeen(t, st, func(rel string) error {
		if rel == branch {
			b, _ := os.ReadFile(filepath.Join(st.root, "main", "a.md"))
			held = append(held, string(b))
		}
		return nil
	})
	if _, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Delete a", Writes: []storage.Write{{Rel: "main/a.md"}}}); !errors.Is(err, storage.ErrPutBack) {
		t.Fatalf("%v, want ErrPutBack: the page is there", err)
	}
	if got := syncNamesGit(t, st, "show", "HEAD:main/a.md"); got != "# Hand!" {
		t.Fatalf("the delete's commit holds %q", got)
	}
	for _, text := range []string{"# Over it\n", "# Again\n"} { // the second: nothing due any more
		if _, err := syncNamesLand(st, text); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(held, []string{"# Hand!\n"}) || due {
		t.Errorf("the page at each sync of the branch: %q, due %v", held, due)
	}
}

// Files put back between the last look and git commit leave it nothing to
// commit: the failure says that they didn't stay (storage.ErrPutBack), never
// that they are written, or a move would take its old copies away.
func TestGitstoreFilesPutBackAsGitCommitsArentWritten(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	git := st.opts.Git
	st.opts.Git = disturbedAtCommit{git, func() {
		if err := os.WriteFile(filepath.Join(st.root, "main", "a.md"), []byte("# A\n"), 0o644); err != nil {
			t.Error(err)
		}
	}}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# Saved\n")}}})
	if !errors.Is(err, storage.ErrPutBack) || errors.Is(err, storage.ErrNotCommitted) || len(d.Written) > 0 {
		t.Errorf("%+v, %v; want ErrPutBack, nothing written", d, err)
	}
}

// A chmod or a backup's hard link before the commit changes a file's stamp,
// not its text: the save is committed. One whose text changed, its times and
// size kept, isn't.
func TestGitstoreAStampAloneChangedIsASave(t *testing.T) {
	for name, c := range map[string]struct {
		hand  func(path string) error
		saved bool
	}{
		"a chmod":     {func(path string) error { return os.Chmod(path, 0o600) }, true},
		"a hard link": {func(path string) error { return os.Link(path, filepath.Join(t.TempDir(), "backup")) }, true},
		"another text": {func(path string) error {
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			return errors.Join(os.WriteFile(path, []byte("# Hand!\n"), 0o644), os.Chtimes(path, info.ModTime(), info.ModTime()))
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			var st *Store
			st, _ = gitLandStore(t, storagetest.Rules(), storage.Hooks{Step: func(step storage.Step, _ storage.Landing) error {
				if step == storage.StepCommit {
					return c.hand(filepath.Join(st.root, "main", "a.md"))
				}
				return nil
			}}, map[string]string{"main/a.md": "# A\n"})
			d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# Saved\n")}}})
			if (err == nil && d.Version != "") != c.saved || !c.saved && !errors.Is(err, storage.ErrPutBack) {
				t.Errorf("%+v, %v; want saved %v", d, err, c.saved)
			}
		})
	}
}
