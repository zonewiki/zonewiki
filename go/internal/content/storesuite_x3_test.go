package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// The helpers of the history, changes, grep, guides and lookup tests (piece
// x3) that run on either store; storesuite_test.go holds the shared set.

// x3Delete: rel removed as user's version with msg, through the store
// (on git: the file removed and committed by path, as before); its id.
func x3Delete(t testing.TB, cn *Content, user, msg, rel string) string {
	t.Helper()
	if store.OpenStore != nil {
		return storeLand(t, cn, user, msg, map[string]*string{rel: nil})
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := cn.GitCommit(user, msg, p); err != nil {
		t.Fatal(err)
	}
	return storeHead(t, cn)
}

// x3PageThere: the page slug is there, as the store says (on git: its
// file on disk); a failed look fails the test, never "not there".
func x3PageThere(t testing.TB, cn *Content, slug string) bool {
	t.Helper()
	if store.OpenStore == nil {
		return pagefiles.Exists(cn.SafePath(slug))
	}
	_, err := cn.PageStore().Stat(context.Background(), slug)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	} else if err != nil {
		t.Fatal(err)
	}
	return true
}

// x3Version: the version v of the wiki's history, read through its store.
func x3Version(t testing.TB, cn *Content, v string) storage.Change {
	t.Helper()
	c, err := cn.HistoryStore().Change(context.Background(), storage.Version(v))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// x3Files: the rels the version v changed.
func x3Files(t testing.TB, cn *Content, v string) []string {
	t.Helper()
	var rels []string
	for _, f := range x3Version(t, cn, v).Files {
		rels = append(rels, f.Rel)
	}
	return rels
}

// x3Subjects: the first lines of the history's versions, newest first, as
// "author subject".
func x3Subjects(t testing.TB, cn *Content) []string {
	t.Helper()
	var out []string
	err := cn.HistoryStore().Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool {
		subject, _, _ := strings.Cut(c.Message, "\n")
		out = append(out, c.Author+" "+subject)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// x3Draft: text put at rel as a page's text not in a version yet: on git
// the file written on disk, uncommitted; on the SQLite store a draft of
// no writer (as a hand's).
func x3Draft(t testing.TB, cn *Content, rel, text string) {
	t.Helper()
	if store.OpenStore == nil {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		return
	}
	// A copy a setup left on disk (written there and mirrored) goes: the
	// store refuses to commit a rel the wiki's folder holds a file of.
	if err := os.Remove(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	cn.PageStore()
	if _, err := cn.LandWrites(context.Background(), store.Landing{Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// x3ByHand: rel changed by author as a hand does it, outside Zonewiki
// (byHand: on git a commit in a terminal, under another address); on the
// SQLite store a version landed by author through a handle of its own.
func x3ByHand(t *testing.T, cn *Content, rel, author string) {
	t.Helper()
	if store.OpenStore == nil {
		byHand(t, cn, rel, author)
		return
	}
	text := "# P\n\nby hand, " + author + "\n"
	x3HandLand(t, cn, author, "by hand", storage.Write{Rel: rel, Text: &text})
}

// x3HandLand: writes landed on the SQLite store as user's version with
// msg through a handle of its own, as a hand does (any name, an upload
// too, a move by From); its id.
func x3HandLand(t *testing.T, cn *Content, user, msg string, writes ...storage.Write) string {
	t.Helper()
	return x3HandLandAs(t, cn, user, "", msg, writes...)
}

// x3HandLandAs: x3HandLand with the author's address email, as a hand
// committing as "user <email>" gives it.
func x3HandLandAs(t *testing.T, cn *Content, user, email, msg string, writes ...storage.Write) string {
	t.Helper()
	all := func(string) bool { return true }
	s, err := store.OpenStore.Open(filepath.Join(cn.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	l, err := s.Land(context.Background(), storage.Landing{User: user, Email: email, Message: msg, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return string(l.Version)
}

// x3RefuseCommits: on the SQLite store, which runs no git hook, every
// landing refuse takes stopped at its commit step (Store.Steps, as a
// pre-commit or commit-msg hook stops git's commit).
func x3RefuseCommits(t *testing.T, cn *Content, refuse func(store.Landing) bool) {
	t.Helper()
	cn.Store.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && refuse(l) {
			// Named as git's error names the commit, so that a refusal
			// passing it on to who may not read it is seen.
			return fmt.Errorf("refused at the commit step (x3): %s's %q of %v", l.User, l.Message, l.Also)
		}
		return nil
	}
	t.Cleanup(func() { cn.Store.Steps = nil })
}

// errX3Failing: what x3Failing fails with.
var errX3Failing = errors.New("the store can't be read (x3)")

// x3Failing: a store whose Folders, Names and TextAt of a rel fail while
// set: fail names the method ("Folders", "Names", "TextAt <rel>"; "TextAt" every rel, "Read <slug>" a page's read, "Open <rel>" a file's open, "Deleted texts" a walk of the deleted with their texts).
type x3Failing struct {
	storage.Store
	fail *string
}

func (f x3Failing) Folders(ctx context.Context, under string) ([]string, error) {
	if *f.fail == "Folders" {
		return nil, errX3Failing
	}
	return f.Store.Folders(ctx, under)
}

func (f x3Failing) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if *f.fail == "Names" {
		return errX3Failing
	}
	return f.Store.Names(ctx, in, see)
}

func (f x3Failing) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	if *f.fail == "Read "+slug {
		return "", storage.Stamp{}, errX3Failing
	}
	return f.Store.Read(ctx, slug)
}

func (f x3Failing) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if *f.fail == "TextAt" || *f.fail == "TextAt "+rel {
		return "", errX3Failing
	}
	return f.Store.TextAt(ctx, v, rel)
}

func (f x3Failing) Deleted(ctx context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	if *f.fail == "Deleted texts" && ask.Texts {
		return errX3Failing
	}
	return f.Store.Deleted(ctx, ask, see)
}

// Files: the store's files, whose Open of a rel fails while *fail names
// it ("Open <rel>").
func (f x3Failing) Files() storage.Files { return x3FailingFiles{Files: f.Store.Files(), fail: f.fail} }

// x3FailingFiles: x3Failing's files.
type x3FailingFiles struct {
	storage.Files
	fail *string
}

func (f x3FailingFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	if *f.fail == "Open "+rel {
		return nil, errX3Failing
	}
	return f.Files.Open(ctx, rel)
}

func (f x3Failing) Close() error { return f.Store.(interface{ Close() error }).Close() }

// x3FailingWiki: a wiki on the SQLite store (skipped without it) whose
// store fails as *fail names (x3Failing), users and spaces as config and
// spaces give them (name to its members line).
func x3FailingWiki(t *testing.T, config string, spaces map[string]string) (*Content, *string) {
	t.Helper()
	fail := new(string)
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return x3Failing{Store: s, fail: fail} })
	configTake(t, cn, config)
	for name, members := range spaces {
		writeSpace(t, cn, name, members)
	}
	return cn, fail
}

// x3OldLayoutLand: oldLayout's commit of rels (files or folders, as the
// test left them on disk) on the SQLite store: landed through it as
// alice's version with msg, a file there with its text, one gone, or a
// folder gone with every rel landed under it (landed: the rels landed so
// far, kept up to date).
func x3OldLayoutLand(t *testing.T, cn *Content, msg string, landed map[string]bool, rels ...string) {
	t.Helper()
	texts := map[string]*string{}
	for _, rel := range rels {
		root := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
			for r := range landed {
				if r == rel || strings.HasPrefix(r, rel+"/") {
					texts[r] = nil
					delete(landed, r)
				}
			}
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			r := storeRel(cn, path)
			texts[r], landed[r] = storeText(string(b)), true
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	storeLand(t, cn, "alice", msg, texts)
}
