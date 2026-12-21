package content

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// The x1 piece's helpers for content's tests on either store (beside
// storesuite_test.go's): drafts, and the last versions read back.

// x1Draft: user's draft of the page rel (a page "# P"): on git the file
// written and its writer noted (NoteDraft), as a write that doesn't land
// yet does; on the SQLite store, which keeps its drafts' writers itself,
// a draft landed as user's.
func x1Draft(t *testing.T, cn *Content, rel, user string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		writeTestPage(t, cn, rel)
		cn.NoteDraft(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), user)
		return
	}
	x1LandDraft(t, cn, rel, user, "# P\n")
}

// x1Last: "author: subject" of the last version that changed the wiki
// rel (git log -1 --format=%an: %s in its store's repository on git; its
// store's history elsewhere).
func x1Last(t *testing.T, cn *Content, rel string) string {
	t.Helper()
	key, inner := r5StoreOf(t, cn, rel)
	if store.OpenerInUse() == nil {
		return strings.TrimSpace(r5GitIn(t, cn, key, "log", "-1", "--format=%an: %s", "--", inner).Stdout)
	}
	h, err := cn.HistoryIn(storage.StoreKey(key))
	if err != nil {
		t.Fatal(err)
	}
	var got string
	err = h.Log(context.Background(), storage.LogAsk{Rel: inner, Max: 1}, func(c storage.Change) bool {
		subject, _, _ := strings.Cut(c.Message, "\n")
		got = c.Author + ": " + subject
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// x1PageText: the page slug's text as the wiki's store holds it
// (pagefiles.ReadText of its file on git); an error where it can't be
// read.
func x1PageText(cn *Content, slug string) (string, error) {
	if store.OpenerInUse() == nil {
		return pagefiles.ReadText(cn.SafePath(slug))
	}
	text, _, err := cn.PageStore().Read(context.Background(), slug)
	return text, err
}

// x1ReadAll: the bytes of rel in files.
func x1ReadAll(files storage.Files, rel string) ([]byte, error) {
	f, err := files.Open(context.Background(), rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// x1LandDraft: user's draft of rel with text, landed through the wiki's
// store (a write that places its text and commits it later).
func x1LandDraft(t *testing.T, cn *Content, rel, user, text string) {
	t.Helper()
	cn.PageStore()
	if _, err := cn.Land(store.Landing{User: user, Message: "Save " + rel, Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// x1NothingAfter: the wiki's history holds nothing after head but hand
// edits (storeLandByHand's versions, "By hand", on a store that makes
// one of each): on git, head is its last commit still.
func x1NothingAfter(t *testing.T, cn *Content, head string) bool {
	t.Helper()
	v := storage.Version(storeHead(t, cn))
	for string(v) != head {
		c, err := cn.r5History().Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		if store.OpenerInUse() == nil || c.Message != "By hand" || len(c.Parents) == 0 {
			return false
		}
		v = c.Parents[0]
	}
	return true
}

// x1Versions: the versions of the wiki's history whose message starts
// with prefix, the last first, each with the files it changed.
func x1Versions(t *testing.T, cn *Content, prefix string) []storage.Change {
	t.Helper()
	var out []storage.Change
	err := cn.r5History().Log(context.Background(), storage.LogAsk{In: storage.Whole(), Files: true}, func(c storage.Change) bool {
		if strings.HasPrefix(c.Message, prefix) {
			out = append(out, c)
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// x1LogNames: the last n versions of the main space's store (r5History)
// as git log -n --name-only --format=%s says them: each one's subject, a
// blank line, its files a line each.
func x1LogNames(t *testing.T, cn *Content, n int) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return r5Git(t, cn, "log", "-"+strconv.Itoa(n), "--name-only", "--format=%s").Stdout
	}
	var b strings.Builder
	for i, c := range x1Versions(t, cn, "") {
		if i == n {
			break
		}
		subject, _, _ := strings.Cut(c.Message, "\n")
		files := []string{}
		for _, f := range c.Files {
			files = append(files, f.Rel)
		}
		slices.Sort(files)
		b.WriteString(subject + "\n\n" + strings.Join(files, "\n") + "\n")
	}
	return b.String()
}
