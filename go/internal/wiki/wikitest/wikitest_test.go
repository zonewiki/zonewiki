package wikitest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
)

// ByHand puts a page in the wiki past its operations and takes it out
// again, whichever store keeps it: the wiki's store then reads the text,
// and then no page. OnDiskOnly skips a test only where the wiki is kept
// in another store (storetest.OpenerInUse(), set under the tag sqlitestore).
func TestByHandPutsAPageInTheWikisStore(t *testing.T) {
	wk := New(t, nil)
	text := "# By hand\n"
	ByHand(t, wk, "main/notes/hand.md", &text)
	if got, _, err := wk.Access.PageStore().Read(context.Background(), "main/notes/hand"); err != nil || got != text {
		t.Fatalf("read %q, %v: want %q", got, err, text)
	}
	ByHand(t, wk, "main/notes/hand.md", nil)
	if _, _, err := wk.Access.PageStore().Read(context.Background(), "main/notes/hand"); err == nil {
		t.Fatal("a page removed by hand still reads")
	}
	skipped := false
	t.Run("disk", func(t *testing.T) {
		defer func() { skipped = t.Skipped() }()
		OnDiskOnly(t, "a test of OnDiskOnly")
	})
	if skipped != (storetest.KeptWhole()) {
		t.Errorf("OnDiskOnly skipped %v with another store %v", skipped, storetest.KeptWhole())
	}
}

// LandTexts lands pages and removes one through the wiki's store,
// whichever keeps it: the store then reads the texts, and no page where
// one was removed.
func TestLandTextsLandsThroughTheWikisStore(t *testing.T) {
	wk := New(t, map[string]string{"main/gone": "# Gone\n"})
	a, b := "# A\n", "# B\n"
	LandTexts(t, wk, "alice", "Save", map[string]*string{"main/notes/a.md": &a, "main/notes/b.md": &b, "main/gone.md": nil})
	for slug, want := range map[string]string{"main/notes/a": a, "main/notes/b": b} {
		if got, _, err := wk.Access.PageStore().Read(context.Background(), slug); err != nil || got != want {
			t.Errorf("%s: read %q, %v: want %q", slug, got, err, want)
		}
	}
	if _, _, err := wk.Access.PageStore().Read(context.Background(), "main/gone"); err == nil {
		t.Error("a page LandTexts removed still reads")
	}
}

// DoorsWikis' wikis hold what the doors' probes read: each place's page
// with its word and its link to DoorsGarden, the no one's places' files
// on the first alone, and every page among DoorsFiles.
func TestDoorsWikisHoldEachPlacesPage(t *testing.T) {
	wk, bare := DoorsWikis(t)
	for _, c := range []struct {
		wk     *wiki.Wiki
		noOnes bool
	}{{wk, true}, {bare, false}} {
		files := DoorsFiles(t, c.wk)
		for name, a := range DoorsAims() {
			if name == "dev/../main" || name == "main/" || doorsTopFile(name) {
				continue
			}
			text, there := files[filepath.Join(c.wk.Store.Cfg.Data, filepath.FromSlash(a.Rel+".md"))]
			noOne := slices.Contains(DoorsNoOnes, name)
			if there != (!noOne || c.noOnes) || there && (!strings.Contains(text, a.Word) || !strings.Contains(text, "[[/main/garden]]")) {
				t.Errorf("no one's files %v, %s: there %v, %q", c.noOnes, name, there, text)
			}
		}
	}
}

// ConfigWikiSpaces writes the spaces' files given, in folders of their
// own too, and the wiki's settings take them up: the made space and
// alice's private space are there.
func TestConfigWikiSpacesTakesUpTheSpacesFiles(t *testing.T) {
	wk, config := ConfigWikiSpaces(t, "[user alice]\npassword = "+people.HashPassword("a")+"\n",
		map[string]string{"dev": "members = alice:owns\n", "~alice/journal": "title = Journal\n"})
	for _, name := range []string{"dev", "~alice/journal"} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(config), people.SpaceFilesDir, name)); err != nil {
			t.Errorf("%s's file: %v", name, err)
		}
	}
	b := wk.Store.Settings().Spaces()
	if !slices.Contains(b.Names(), "dev") || !b.PrivateSpace("alice", "journal") {
		t.Errorf("the settings' spaces: %q, alice's journal %v; want dev and alice's journal", b.Names(), b.PrivateSpace("alice", "journal"))
	}
}

// SourceTrailerCommit commits its page by hand in the main space's store,
// with the Assistant trailer and a Source trailer that names the two rels
// it returns and SourceTrailerOutside.
func TestSourceTrailerCommitCommitsItsPage(t *testing.T) {
	wk, _ := DoorsWikis(t)
	slug, named := SourceTrailerCommit(t, wk)
	out, err := exec.Command("git", "-C", filepath.Join(wk.Store.Cfg.Data, place.MainSpaceName), "log", "-1", "--format=%B", "--name-only").CombinedOutput()
	msg := string(out)
	if err != nil || slug != "main/by-hand" || len(named) != 2 || !strings.Contains(msg, "Assistant: Claude") ||
		!strings.Contains(msg, SourceTrailerOutside) || !strings.Contains(msg, named[0]) || !strings.Contains(msg, named[1]) || !strings.Contains(msg, "by-hand.md") {
		t.Errorf("slug %q, named %q, last commit %q (%v)", slug, named, msg, err)
	}
}

// AfterSequenceGain runs its do once, at the first part's landing step
// alone, and answers do's error there; AtSequenceIntent runs its do
// once, at the intent's step alone. Each takes itself off after.
func TestSequenceStepHelpersRunOnceAtTheirStep(t *testing.T) {
	wk := New(t, nil)
	calls := 0
	AfterSequenceGain(wk, func() error { calls++; return os.ErrClosed })
	if err := wk.Store.Steps(store.StepIntent, store.Landing{}); err != nil || calls != 0 {
		t.Fatalf("AfterSequenceGain at the intent's step: %v, %d calls", err, calls)
	}
	if err := wk.Store.Steps(store.StepPart, store.Landing{}); err != os.ErrClosed || calls != 1 || wk.Store.Steps != nil {
		t.Fatalf("AfterSequenceGain at a part's step: %v, %d calls, still set %v", err, calls, wk.Store.Steps != nil)
	}
	AtSequenceIntent(wk, func() { calls++ })
	if err := wk.Store.Steps(store.StepPart, store.Landing{}); err != nil || calls != 1 {
		t.Fatalf("AtSequenceIntent at a part's step: %v, %d calls", err, calls)
	}
	if err := wk.Store.Steps(store.StepIntent, store.Landing{}); err != nil || calls != 2 || wk.Store.Steps != nil {
		t.Fatalf("AtSequenceIntent at the intent's step: %v, %d calls, still set %v", err, calls, wk.Store.Steps != nil)
	}
}

// WithGroups reads the stores again by the users it gives the wiki: a
// user in no group has a personal space, whose page then reads.
func TestWithGroupsMakesEachUsersStore(t *testing.T) {
	wk := New(t, map[string]string{"~/bob/home/x": "# X\n"})
	WithGroups(t, wk, nil, "bob")
	if got, _, err := wk.Access.PageStore().Read(context.Background(), "~/bob/home/x"); err != nil || got != "# X\n" {
		t.Fatalf("bob's page after WithGroups: %q, %v", got, err)
	}
}

// New's settings leave the main space's secret/ out of sharing, the
// folder rule 3 moves a test's secret pages to.
func TestNewLeavesMainsSecretFolderUnshared(t *testing.T) {
	wk := New(t, map[string]string{"main/secret/s": "# S\n", "main/open": "# O\n"})
	if !wk.Pages.IsNoshare("main/secret/s") || wk.Pages.IsNoshare("main/open") {
		t.Fatalf("noshare: main/secret/s %v, main/open %v; want true, false", wk.Pages.IsNoshare("main/secret/s"), wk.Pages.IsNoshare("main/open"))
	}
}

// ImportOpWiki's wiki keeps a history: main's repository holds its home
// page.
func TestImportOpWikiKeepsAHistory(t *testing.T) {
	OnDiskOnly(t, "repositories in the wiki's folders")
	wk := ImportOpWiki(t)
	HeadSHA(t, wk, "main")
	if r := storetest.GitIn(t, wk.Store, "main", "ls-files"); !strings.Contains(r.Stdout, "index.md") {
		t.Fatalf("main's files in git: %q", r.Stdout)
	}
}

// SemanticPages is New's to take as it is: each a page of the main space.
func TestSemanticPagesAreMainsPages(t *testing.T) {
	pages := map[string]string{}
	for rel, text := range SemanticPages {
		pages[rel] = text
	}
	wk := New(t, pages)
	for rel := range SemanticPages {
		got, _, err := wk.Access.PageStore().Read(context.Background(), rel)
		if k, _, _ := place.StoreOf(rel); k != place.MainSpaceName || err != nil || got != SemanticPages[rel] {
			t.Errorf("%s: in store %q, read %q, %v; want main's page", rel, k, got, err)
		}
	}
}

// TestAloneStopsAParallelTest: a test that says it runs beside others can't
// take a helper that changes what they share.
func TestAloneStopsAParallelTest(t *testing.T) {
	t.Run("beside others", func(t *testing.T) {
		t.Parallel()
		defer func() {
			if recover() == nil {
				t.Error("Alone let a parallel test go on")
			}
		}()
		Alone(t)
	})
	t.Run("alone", func(t *testing.T) { Alone(t) })
}
