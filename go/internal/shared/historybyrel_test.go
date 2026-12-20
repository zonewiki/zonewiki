package shared

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// historyByRelShared: a wiki on two roots, the stores main and dev
// (Data/main, Data/dev under place.SpaceStores, each its own repository
// holding its first commit), with a page in each and a file at the top,
// in no store; then b's second version landed in dev; and the head of
// each store. Skipped without git, or where the wiki is kept in another
// store (one store whole).
func historyByRelShared(t *testing.T) (sh *Shared, mainHead, devHead string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	sh = testShared(t, map[string]string{"main/a": "# A\n", "dev/b": "- [ ] b\n", "top": "# Top\n"})
	sh.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	sh.Cfg.Caps.History = true
	if err := sh.GitSetup(); err != nil {
		t.Fatal(err)
	}
	sh.HistoryKeys() // the pages opened: a landing asks them
	text := "- [ ] b\nmore\n"
	if _, err := sh.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Edit b",
		Writes: []storage.Write{{Rel: "dev/b.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	heads := map[storage.StoreKey]string{}
	for _, key := range []storage.StoreKey{"main", "dev"} {
		h, err := sh.HistoryIn(key)
		if err != nil {
			t.Fatal(err)
		}
		v, err := h.Head(context.Background())
		if err != nil || v == "" {
			t.Fatalf("the head of %q: %q, %v", key, v, err)
		}
		heads[key] = string(v)
	}
	return sh, heads["main"], heads["dev"]
}

// On two roots a version is taken in either store's form and found in
// its own store; a page's change and its diff since its commit, and the
// files not as committed in a scope, are asked of the stores that hold
// them, each scope only of the stores it reaches.
func TestHistoryByRelSharedAsksTheRelsStore(t *testing.T) {
	sh, mainHead, devHead := historyByRelShared(t)
	ctx := context.Background()
	for key, v := range map[storage.StoreKey]string{"dev": devHead, "main": mainHead} {
		at, ok := sh.Version(v[:7] + "@" + string(key))
		if !ok || at != (storage.VersionAt{Store: key, ID: storage.Version(v[:7])}) {
			t.Errorf("Version(%s@%s): %+v, %v", v[:7], key, at, ok)
		}
		if sha, what, ok := sh.CommitOf(at); !ok || string(sha.ID) != v || what == "" {
			t.Errorf("CommitOf(%+v): %s, %q, %v", at, sha, what, ok)
		}
		if _, ok := sh.Version(v); ok {
			t.Errorf("Version(%s), bare on two stores: taken", v)
		}
	}
	for _, text := range []string{"not-a-version", devHead + "@ops", devHead + "@dev@main"} {
		if _, ok := sh.Version(text); ok {
			t.Errorf("Version(%s): taken", text)
		}
	}
	// A page door: a bare id or a token of the page's store is the page's
	// store's id; a token of the other store is no version of it.
	for _, text := range []string{devHead, devHead[:7] + "@dev"} {
		if id, ok := sh.PageVersion("dev/b", text); !ok || !strings.HasPrefix(devHead, string(id)) || strings.Contains(string(id), "@") {
			t.Errorf("PageVersion(dev/b, %s): %q, %v", text, id, ok)
		}
	}
	for _, text := range []string{devHead + "@main", devHead + "@ops", mainHead[:7] + "@main"} {
		if at, ok := sh.PageVersion("dev/b", text); !ok || at != text {
			t.Errorf("PageVersion(dev/b, %s): %q, %v; want the text, which no log has", text, at, ok)
		}
	}
	if _, ok := sh.PageVersion("dev/b", "zz"+devHead[2:]+"@main"); ok {
		t.Error("PageVersion of a token not in the page's store's form: taken")
	}
	if _, ok := sh.PageVersion("top", devHead); ok {
		t.Error("PageVersion of a page in no store: taken")
	}
	b := filepath.Join(sh.Cfg.Data, "dev", "b.md")
	if err := os.WriteFile(b, []byte("- [x] b\nmore\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sh.Cfg.Data, "main", "new.md"), []byte("# New\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if dirty, _, ok := sh.PageChange("dev/b.md", b); !dirty || !ok {
		t.Errorf("PageChange: dirty %v, ok %v", dirty, ok)
	}
	if d, err := sh.UncommittedDiff(ctx, b); err != nil || !strings.Contains(d, "+- [x] b") {
		t.Errorf("UncommittedDiff: %q, %v", d, err)
	}
	for in, want := range map[string][]string{"dev": {"dev/b.md"}, "main": {"main/new.md"}, "": {"dev/b.md", "main/new.md"}} {
		scope := storage.Whole()
		if in != "" {
			scope = storage.Under(in)
		}
		us, err := sh.UnversionedFiles(ctx, storage.UnversionedAsk{In: scope})
		var got []string
		for _, u := range us {
			got = append(got, u.Rel)
		}
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("UnversionedFiles under %q: %q, %v; want %q", in, got, err, want)
		}
	}
}

// A file in no store (at the top, under SpaceStores) answers as a page
// that isn't there: never committed, no diff to tell.
func TestHistoryByRelSharedAnswersNoOnesRelAsNoPage(t *testing.T) {
	sh, _, _ := historyByRelShared(t)
	top := filepath.Join(sh.Cfg.Data, "top.md")
	if dirty, at, ok := sh.PageChange("top.md", top); dirty || !at.IsZero() || !ok {
		t.Errorf("PageChange: %v %v %v; want never committed", dirty, at, ok)
	}
	if _, err := sh.UncommittedDiff(context.Background(), top); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("UncommittedDiff: %v; want ErrNotExist", err)
	}
}

// On two roots a page's history stamp is its own store's: a commit in
// dev moves dev's pages' stamp and leaves main's as it was; a rel of no
// store has none (an error, never a stamp that matches).
func TestR5HistoryStampAtIsTheRelsStores(t *testing.T) {
	sh, _, _ := historyByRelShared(t)
	ctx := context.Background()
	stamp := func(rel string) storage.Stamp {
		t.Helper()
		s, err := sh.HistoryStampAt(ctx, rel)
		if err != nil || s.IsZero() {
			t.Fatalf("HistoryStampAt(%q): %v, %v", rel, s, err)
		}
		return s
	}
	mainWas, devWas := stamp("main/a.md"), stamp("dev/b.md")
	text := "- [ ] b\nmore\nand more\n"
	if _, err := sh.LandWrites(ctx, store.Landing{User: "alice", Message: "Edit b again",
		Writes: []storage.Write{{Rel: "dev/b.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	if got := stamp("main/a.md"); got != mainWas {
		t.Errorf("main/a's stamp moved with a commit in dev: %v, was %v", got, mainWas)
	}
	if got := stamp("dev/b.md"); got == devWas {
		t.Errorf("dev/b's stamp didn't move with a commit in dev: %v", got)
	}
	if s, err := sh.HistoryStampAt(ctx, "top.md"); err == nil {
		t.Errorf("HistoryStampAt of a rel in no store: %v, no error", s)
	}
}
