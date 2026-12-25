package pages

// A replace over pages of several spaces, each kept in its own store,
// lands once per store, in the keys' order, each commit with the same
// message, which names no page and no count; every store's pages are
// checked before the first lands (docs/spec/mcp.md, replace_in_pages).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// replaceStoresMessage: the message every test's replace lands with, as
// the tool says it (no page, no count).
const replaceStoresMessage = `Replace "foo" (MCP)`

// replaceStoresWiki: movedAcrossWiki with a page holding "foo" in dev,
// main and alice's home.
func replaceStoresWiki(t *testing.T) *Pages {
	t.Helper()
	return movedAcrossWiki(t, map[string]string{"dev/b": "# B\n\nfoo\n", "main/a": "# A\n\nfoo\n", "~/alice/home/h": "# H\n\nfoo\n"})
}

// replaceStoresOp: user's replace of "foo" with "bar" on slugs, each
// resting on its stamp as read now.
func replaceStoresOp(t *testing.T, pg *Pages, user string, slugs ...string) (PagesReplaced, error) {
	t.Helper()
	var writes []PageNewText
	for _, slug := range slugs {
		at, err := pg.PageStamp(slug)
		if err != nil {
			t.Fatal(err)
		}
		writes = append(writes, PageNewText{Slug: slug, Text: strings.ReplaceAll(accesstest.Text(pg.Access, slug+".md"), "foo", "bar"), At: at})
	}
	return pg.ReplacePagesOp(sharedtest.HoldPages(t, pg), access.AsUser(user), writes, replaceStoresMessage, "pages before replacing foo")
}

// replaceStoresLogs: every store's whole log, by key.
func replaceStoresLogs(t *testing.T, pg *Pages) map[storage.StoreKey]string {
	t.Helper()
	logs := map[storage.StoreKey]string{}
	for _, key := range movedLinksSaidStores {
		logs[key] = movedLinksSaidLog(t, pg, key)
	}
	return logs
}

// replaceStoresUnchanged: no store's log is other than before, and each
// of slugs still holds "foo".
func replaceStoresUnchanged(t *testing.T, pg *Pages, before map[storage.StoreKey]string, slugs ...string) {
	t.Helper()
	for key, log := range replaceStoresLogs(t, pg) {
		if log != before[key] {
			t.Errorf("%s got a commit:\n%s", key, log)
		}
	}
	for _, slug := range slugs {
		if got := accesstest.Text(pg.Access, slug+".md"); !strings.Contains(got, "foo") {
			t.Errorf("%s was written: %q", slug, got)
		}
	}
}

// Pages of dev, main and alice's home replaced get one commit in each
// store, each with the replace's message alone; no store's commits name
// another store's pages, and every page holds its new text.
func TestReplaceAcrossStoresLandsOnePerStore(t *testing.T) {
	pg := replaceStoresWiki(t)
	before := replaceStoresLogs(t, pg)
	r, err := replaceStoresOp(t, pg, "alice", "main/a", "dev/b", "~/alice/home/h")
	if err != nil {
		t.Fatal(err)
	}
	if r.Stores != 3 {
		t.Errorf("landed in %d stores, want 3", r.Stores)
	}
	for _, key := range []storage.StoreKey{"dev", "main", "~/alice/home"} {
		log := movedLinksSaidLog(t, pg, key)
		added := strings.TrimSuffix(log, before[key])
		if head, _, _ := strings.Cut(added, "\x00"); added == log || strings.Count(added, "\x00") != 1 || strings.TrimSpace(head) != replaceStoresMessage {
			t.Errorf("%s got other than one commit saying %q:\n%s", key, replaceStoresMessage, added)
		}
	}
	movedLinksSaidOwnNames(t, pg)
	for _, slug := range []string{"main/a", "dev/b", "~/alice/home/h"} {
		if got := accesstest.Text(pg.Access, slug+".md"); !strings.Contains(got, "bar") || strings.Contains(got, "foo") {
			t.Errorf("%s holds %q", slug, got)
		}
	}
}

// Pages of one store replaced land in one commit, as before.
func TestReplaceInOneStoreLandsOnce(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n\nfoo\n", "main/c": "# C\n\nfoo\n"})
	r, err := replaceStoresOp(t, pg, "alice", "main/a", "main/c")
	if err != nil || r.Stores != 1 {
		t.Fatalf("landed in %d stores, %v; want 1", r.Stores, err)
	}
	if head := movedAcrossHead(t, pg, "main"); head != replaceStoresMessage {
		t.Errorf("main's last commit says %q", head)
	}
}

// A page of a store after the first that bob may not write (alice's
// home), or one changed since it was read (main's), refuses the whole
// before the first store (dev) lands: nothing written anywhere.
func TestReplaceAcrossStoresChecksEveryStoreFirst(t *testing.T) {
	t.Run("not writable", func(t *testing.T) {
		pg := replaceStoresWiki(t)
		accesstest.Groups(t, pg.Access, nil, "alice:dev", "bob:dev")
		before := replaceStoresLogs(t, pg)
		if _, err := replaceStoresOp(t, pg, "bob", "dev/b", "main/a", "~/alice/home/h"); err == nil {
			t.Fatal("alice's page replaced by bob")
		}
		replaceStoresUnchanged(t, pg, before, "dev/b", "main/a", "~/alice/home/h")
	})
	t.Run("changed meanwhile", func(t *testing.T) {
		pg := replaceStoresWiki(t)
		before := replaceStoresLogs(t, pg)
		ph := sharedtest.HoldPages(t, pg)
		var writes []PageNewText
		for _, slug := range []string{"dev/b", "main/a"} {
			at, err := pg.PageStamp(slug)
			if err != nil {
				t.Fatal(err)
			}
			writes = append(writes, PageNewText{Slug: slug, Text: "# X\n\nbar\n", At: at})
		}
		if err := os.WriteFile(filepath.Join(pg.Cfg.Data, "main", "a.md"), []byte("# A\n\nfoo, by hand meanwhile\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		before["main"] = movedLinksSaidLog(t, pg, "main")
		_, err := pg.ReplacePagesOp(ph, access.AsUser("alice"), writes, replaceStoresMessage, "pages before replacing foo")
		if err == nil || !strings.Contains(err.Error(), "main/a") {
			t.Fatalf("told %v, want main/a changed meanwhile", err)
		}
		replaceStoresUnchanged(t, pg, before, "dev/b", "main/a")
	})
}

// A landing failing after the first store landed (main's git can't
// commit) leaves dev's landed and says so: the spaces done, and that
// main's pages are written, not committed, kept as the asker's drafts
// (a call again would find nothing to replace in them).
func TestReplaceAcrossStoresSecondFailingSaysFirstLanded(t *testing.T) {
	pg := replaceStoresWiki(t)
	before := replaceStoresLogs(t, pg)
	lock := filepath.Join(pg.Cfg.Data, "main", ".git", "index.lock")
	if err := errors.Join(os.WriteFile(lock, nil, 0o644), os.Chtimes(lock, time.Unix(1, 0), time.Unix(1, 0))); err != nil { // old: no save waits for it
		t.Fatal(err)
	}
	_, err := replaceStoresOp(t, pg, "alice", "dev/b", "main/a")
	if err == nil {
		t.Fatal("main's landing failed, told nothing")
	}
	if msg := err.Error(); !strings.Contains(msg, "eplaced in dev and committed there") || !strings.Contains(msg, "in main") {
		t.Errorf("told %q, want dev's replace said done and main's not", msg)
	}
	if msg := err.Error(); !strings.Contains(msg, "in main the change is written but not committed: those pages are kept as your drafts, committed under your name by the next save of them") || strings.Contains(msg, "same call again") {
		t.Errorf("told %q, want main's pages said kept as alice's drafts, no call again", msg)
	}
	if head := movedAcrossHead(t, pg, "dev"); head != replaceStoresMessage {
		t.Errorf("dev's last commit says %q, want the replace landed", head)
	}
	if log := movedLinksSaidLog(t, pg, "main"); log != before["main"] {
		t.Errorf("main got a commit:\n%s", log)
	}
}

// A replace over several stores (dana, admin outside main, owning ops)
// whose text would make main's wiki guide pull in main/diary, a page
// dana doesn't see, is refused before any store lands: the landings
// don't ask the guide's pull again, so the check before them is the only
// one (replaceChecks).
func TestReplaceAcrossStoresRefusesAGuidePullingInAnUnseenPage(t *testing.T) {
	pg, _ := configContent(t, storetest.EntriesUser("owner", "")+storetest.EntriesUser("dana", "role = admin\ngroups = ops\n")+"[group ops]\nowners = dana\n")
	for rel, text := range map[string]string{"main/wiki-guide.md": "# Guide\n\nfoo\n", "main/diary.md": "# Diary\n\nsecret\n", "ops/p.md": "# P\n\nfoo\n"} {
		p := filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	pg.SplitStores([]storage.StoreKey{"main", "ops"})
	storetest.GitOn(t, pg.Store)
	accesstest.WriteSpace(t, pg.Access, place.MainSpaceFile, "members = owner:owns\n")
	accesstest.WriteSpace(t, pg.Access, "ops", "members = dana:owns\n")
	before := map[storage.StoreKey]string{}
	for _, key := range []storage.StoreKey{"main", "ops"} {
		before[key] = movedAcrossHead(t, pg, key)
	}
	var writes []PageNewText
	for _, slug := range []string{"main/wiki-guide", "ops/p"} {
		at, err := pg.PageStamp(slug)
		if err != nil {
			t.Fatal(err)
		}
		writes = append(writes, PageNewText{Slug: slug, Text: strings.ReplaceAll(accesstest.Text(pg.Access, slug+".md"), "foo", "@diary.md"), At: at})
	}
	r, err := pg.ReplacePagesOp(sharedtest.HoldPages(t, pg), access.AsUser("dana"), writes, replaceStoresMessage, "pages before replacing foo")
	if err == nil || r.Stores != 0 {
		t.Errorf("landed in %d stores, told %v: the guide pulls in main/diary for dana", r.Stores, err)
	}
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedNotFound {
		t.Errorf("told %v, want a not-found refusal", err)
	} else if text := re.Text(); !strings.Contains(text, `No page "main/diary"`) || strings.Contains(text, "secret") {
		t.Errorf("refusal says %q, want No page \"main/diary\" and nothing of its text", text)
	}
	for _, key := range []storage.StoreKey{"main", "ops"} {
		if head := movedAcrossHead(t, pg, key); head != before[key] {
			t.Errorf("%s got a commit: %q", key, head)
		}
	}
	for _, rel := range []string{"main/wiki-guide.md", "ops/p.md"} {
		if got := accesstest.Text(pg.Access, rel); strings.Contains(got, "@diary.md") {
			t.Errorf("%s was written: %q", rel, got)
		}
	}
}

// A page named twice in a store after the first (main/a) refuses the
// whole before dev lands, nothing written anywhere.
func TestReplaceAcrossStoresRefusesAPageNamedTwice(t *testing.T) {
	pg := replaceStoresWiki(t)
	before := replaceStoresLogs(t, pg)
	_, err := replaceStoresOp(t, pg, "alice", "dev/b", "main/a", "main/a")
	if err == nil || !strings.Contains(err.Error(), "named twice") {
		t.Errorf("told %v, want main/a named twice", err)
	}
	replaceStoresUnchanged(t, pg, before, "dev/b", "main/a")
}

// A second store whose commit failed has its pages kept as the asker's
// drafts, and says so.
func TestReplaceAcrossStoresSecondUncommittedKeepsDrafts(t *testing.T) {
	err := replacedInPart([]storage.StoreKey{"dev"}, []storage.StoreKey{"main"},
		pagefiles.NotCommitted(fmt.Errorf("%w: a hook", storage.ErrNotCommitted)))
	if msg := err.Error(); !strings.Contains(msg, "your drafts") {
		t.Errorf("told %q", msg)
	}
}

// A second store whose pages didn't all stay (storage.ErrPutBack) has them
// said to be checked and written again, never kept as drafts the next save
// commits.
func TestReplaceAcrossStoresSecondPutBackSaysToCheck(t *testing.T) {
	err := replacedInPart([]storage.StoreKey{"dev"}, []storage.StoreKey{"main"},
		pagefiles.NotCommitted(fmt.Errorf("%w: %w: %w", storage.ErrNotCommitted, storage.ErrTakeBack, storage.ErrPutBack)))
	if msg := err.Error(); strings.Contains(msg, "your drafts") || strings.Contains(msg, "nothing was written") || !strings.Contains(msg, "didn't stay whole") {
		t.Errorf("told %q", msg)
	}
}
