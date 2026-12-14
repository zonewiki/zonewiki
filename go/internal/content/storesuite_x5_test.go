package content

import (
	"context"
	"fmt"
	"io"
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
