package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// x5Moves: on the SQLite store, each of rels moved to to(rel) in one
// version of user's with message (a Write from the old name, uploads
// too), landed through a handle of the store's own, as a hand that moves
// files and commits them does on git; the version's id.
func x5Moves(t testing.TB, cn *Content, user, message string, rels []string, to func(string) string) string {
	t.Helper()
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		writes = append(writes, storage.Write{Rel: to(rel), From: rel})
	}
	all := func(string) bool { return true }
	s, err := store.OpenStore.Open(filepath.Join(cn.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	l, err := s.Land(context.Background(), storage.Landing{User: user, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return string(l.Version)
}

// x5Back: the id of the version back versions before the wiki's last,
// following first parents (git: rev-parse HEAD~back).
func x5Back(t testing.TB, cn *Content, back int) string {
	t.Helper()
	if store.OpenStore == nil {
		return strings.TrimSpace(cn.RunGit("rev-parse", fmt.Sprintf("HEAD~%d", back)).Stdout)
	}
	v := storage.Version(storeHead(t, cn))
	for range back {
		c, err := cn.HistoryStore().Change(context.Background(), v)
		if err != nil || len(c.Parents) == 0 {
			t.Fatalf("no version %d back from %s: %v", back, v, err)
		}
		v = c.Parents[0]
	}
	return string(v)
}

// x5Show: the version back versions before the wiki's last as git show
// --name-only --format=%s shows it: its subject, a blank line, the files
// it changed one a line in the order of their names; on git that show.
func x5Show(t testing.TB, cn *Content, back int) string {
	t.Helper()
	if store.OpenStore == nil {
		return cn.RunGit("show", "--name-only", "--format=%s", fmt.Sprintf("HEAD~%d", back)).Stdout
	}
	c, err := cn.HistoryStore().Change(context.Background(), storage.Version(x5Back(t, cn, back)))
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, f := range c.Files {
		rels = append(rels, f.Rel)
	}
	slices.Sort(rels)
	subject, _, _ := strings.Cut(c.Message, "\n")
	return subject + "\n\n" + strings.Join(rels, "\n") + "\n"
}

// x5Unversioned: what the wiki holds that its newest version doesn't
// (git: status --porcelain), one a line; "" where nothing is.
func x5Unversioned(t testing.TB, cn *Content) string {
	t.Helper()
	if store.OpenStore == nil {
		r := cn.RunGit("status", "--porcelain")
		if r.Code != 0 {
			t.Fatalf("git status: %s", r.Stderr)
		}
		return strings.TrimSpace(r.Stdout)
	}
	got, err := cn.HistoryStore().Unversioned(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, u := range got {
		out = append(out, fmt.Sprintf("%c %s", u.How, u.Rel))
	}
	return strings.Join(out, "\n")
}

// errX5Failing: what x5Failing fails with.
var errX5Failing = errors.New("the store can't look at it (x5)")

// x5Failing: a store whose Stat and Read of the page *slug fail (a look
// that can't be told, never "not there"), and whose listings of pages
// (Names) skip the page *skip as one they couldn't read
// (storage.Skipped), while each is set.
type x5Failing struct {
	storage.Store
	slug, skip *string
}

// Stat: errX5Failing for *slug, else the store's.
func (f x5Failing) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if *f.slug != "" && path.Clean(slug) == *f.slug {
		return storage.PageInfo{}, errX5Failing
	}
	return f.Store.Stat(ctx, slug)
}

// Read: errX5Failing for *slug, else the store's.
func (f x5Failing) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	if *f.slug != "" && path.Clean(slug) == *f.slug {
		return "", storage.Stamp{}, errX5Failing
	}
	return f.Store.Read(ctx, slug)
}

// Names: the store's, then *skip told skipped where it is set.
func (f x5Failing) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if err := f.Store.Names(ctx, in, see); err != nil || *f.skip == "" {
		return err
	}
	return &storage.Skipped{Entries: []string{*f.skip + ".md: can't be read (x5)"}, Pages: []string{*f.skip}}
}

// Close: the store's.
func (f x5Failing) Close() error { return f.Store.(io.Closer).Close() }

// x5FailingWiki: a wiki on the SQLite store (skipped without it) whose
// store is x5Failing, with alice and bob, alice owning the space garden;
// the two switches, "" for off.
func x5FailingWiki(t *testing.T) (cn *Content, slug, skip *string) {
	t.Helper()
	slug, skip = new(string), new(string)
	cn = writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return x5Failing{Store: s, slug: slug, skip: skip} })
	configTake(t, cn, entriesUser("alice", "")+entriesUser("bob", ""))
	writeSpace(t, cn, "garden", "members = alice:owns\n")
	return cn, slug, skip
}

// x5Commit: the subject of the version back versions before the wiki's
// last and the files it changed, in the order of their names (x5Show's).
func x5Commit(t testing.TB, cn *Content, back int) (string, []string) {
	t.Helper()
	subject, rest, _ := strings.Cut(strings.TrimSpace(x5Show(t, cn, back)), "\n")
	return subject, strings.Fields(rest)
}

// x5Untouched: a check that nothing was written since it was made: on
// git no file of the wiki's folder changed (listsContentOnDisk) and HEAD
// stayed; on another store its newest version stayed and nothing is
// held that isn't in it (x5Unversioned: no draft).
func x5Untouched(t *testing.T, cn *Content) func() bool {
	t.Helper()
	head := storeHead(t, cn)
	if store.OpenStore == nil {
		before := listsContentOnDisk(t, cn)
		return func() bool { return maps.Equal(listsContentOnDisk(t, cn), before) && storeHead(t, cn) == head }
	}
	return func() bool { return storeHead(t, cn) == head && x5Unversioned(t, cn) == "" }
}

// x5EditAtCommit: on a store other than git's, text put at rel by hand
// (storeByHand) at the commit step of the next landing (Store.Steps,
// before its transaction): a change made meanwhile, after the landing
// read what it writes over.
func x5EditAtCommit(t *testing.T, cn *Content, rel, text string) {
	t.Helper()
	done := false
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && !done {
			done = true
			storeByHand(t, cn, rel, &text)
		}
		return nil
	}
	t.Cleanup(func() { cn.Steps = nil })
}
