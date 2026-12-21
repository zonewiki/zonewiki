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
// in another store (store.OpenerInUse(), set under the tag sqlitestore).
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
	notYet := false
	t.Run("not yet", func(t *testing.T) {
		defer func() { notYet = t.Skipped() }()
		NotYetOnSQLite(t, "a test of NotYetOnSQLite")
	})
	if notYet != (store.OpenerInUse() != nil) {
		t.Errorf("NotYetOnSQLite skipped %v with another store %v", notYet, store.OpenerInUse() != nil)
	}
	if skipped != (store.OpenerInUse() != nil) {
		t.Errorf("OnDiskOnly skipped %v with another store %v", skipped, store.OpenerInUse() != nil)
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

// DoorsTwins' wikis hold what the doors' probes read: each place's page
// with its word and its link to DoorsGarden as the layout spells it, the
// no one's places' files on the spaced wiki alone, and every page among
// DoorsFiles.
func TestDoorsTwinsHoldEachPlacesPage(t *testing.T) {
	spaced, twin, bare := DoorsTwins(t)
	for _, c := range []struct {
		wk     *wiki.Wiki
		l      place.StoreLayout
		noOnes bool
		link   string
	}{
		{spaced, place.SpaceStores, true, "[[/main/garden]]"},
		{twin, place.OneStore, false, "[[garden]]"},
		{bare, place.SpaceStores, false, "[[/main/garden]]"},
	} {
		if c.wk.Store.Layout() != c.l {
			t.Errorf("layout %v, want %v", c.wk.Store.Layout(), c.l)
		}
		files := DoorsFiles(t, c.wk)
		for name, a := range DoorsAims(c.l) {
			if name == "dev/../main" || name == "main/" || doorsTopFile(name) {
				continue
			}
			text, there := files[filepath.Join(c.wk.Store.Cfg.Data, filepath.FromSlash(a.Rel+".md"))]
			noOne := slices.Contains(DoorsNoOnes, name)
			if there != (!noOne || c.noOnes) || there && (!strings.Contains(text, a.Word) || !strings.Contains(text, c.link)) {
				t.Errorf("%v %s: there %v, %q", c.l, name, there, text)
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
// in either layout, with the Assistant trailer and a Source trailer that
// names the two rels it returns and SourceTrailerOutside.
func TestSourceTrailerCommitCommitsItsPage(t *testing.T) {
	spaced, twin, _ := DoorsTwins(t)
	for _, wk := range []*wiki.Wiki{spaced, twin} {
		slug, named := SourceTrailerCommit(t, wk)
		dir := wk.Store.Cfg.Data
		if wk.Store.Layout() == place.SpaceStores {
			dir = filepath.Join(dir, place.MainSpaceName)
		}
		out, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%B", "--name-only").CombinedOutput()
		msg := string(out)
		if err != nil || !strings.HasSuffix(slug, "by-hand") || len(named) != 2 || !strings.Contains(msg, "Assistant: Claude") ||
			!strings.Contains(msg, SourceTrailerOutside) || !strings.Contains(msg, named[0]) || !strings.Contains(msg, named[1]) || !strings.Contains(msg, "by-hand.md") {
			t.Errorf("%v: slug %q, named %q, last commit %q (%v)", wk.Store.Layout(), slug, named, msg, err)
		}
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
		if k, _, _ := place.StoreOf(place.SpaceStores, rel); k != place.MainSpaceName || err != nil || got != SemanticPages[rel] {
			t.Errorf("%s: in store %q, read %q, %v; want main's page", rel, k, got, err)
		}
	}
}
