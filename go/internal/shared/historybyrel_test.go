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
	for _, v := range []string{devHead, mainHead} {
		if !sh.VersionForm(v[:7]) {
			t.Errorf("VersionForm(%s): not taken", v[:7])
		}
		if sha, what, ok := sh.CommitOf(v); !ok || sha != v || what == "" {
			t.Errorf("CommitOf(%s): %s, %q, %v", v, sha, what, ok)
		}
	}
	if sh.VersionForm("not-a-version") {
		t.Error("VersionForm of no store's form: taken")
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
