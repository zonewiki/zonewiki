package spaces

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// naming4Reload: wk, not named yet, named at a reload that brings the
// first user alice by the settings file text (written to the wiki's
// file first, as /setup or a hand edit leaves it): the settings the
// naming returns, failing the test on its error.
func naming4Reload(t *testing.T, wk *spacesTestWiki, text string) *people.Settings {
	t.Helper()
	if err := settingsfile.Write(wk.Store.ConfigPath(), text); err != nil {
		t.Fatal(err)
	}
	f := spacesMustParse(t, text)
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.ReloadMu.Lock()
	got, err := wk.nameAtReload(wk.LatestSettings(), s, f)
	wk.ReloadMu.Unlock()
	if err != nil || got == nil || got.Users["alice"] == nil {
		t.Fatalf("the naming: %v %v", got, err)
	}
	return got
}

// naming4Alice: a settings file naming alice, an admin, and extra.
func naming4Alice(extra string) string {
	return extra + "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
}

// The naming of a wiki in format 4 writes the main space's file, the one
// the main store (main/) is listed by, in .zone/spaces/ with its first
// list, and puts it in effect with the users after.
func TestNameWikiFormat4MainSpaceFileInMain(t *testing.T) {
	t.Parallel()
	if store.WikiFormat != store.ReposFormat {
		t.Fatalf("WikiFormat %d: this build names in format %d", store.WikiFormat, store.ReposFormat)
	}
	wk := spacesNamingWiki(t, 0, false)
	naming4Reload(t, wk, naming4Alice(""))
	if text := spacesFileText(t, wk, wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); !strings.Contains(text, "members") {
		t.Errorf("the main space's file: %q", text)
	}
	if got := spacesFileText(t, wk, wk.FormatPath()); got != strconv.Itoa(store.ReposFormat)+"\n" {
		t.Errorf("%s: %q", store.FormatFileName, got)
	}
}

// No noshare step: noshare naming private/ and groups/ folders is left
// as written, in the settings the naming returns and in the file, as a
// wiki kept in a repository per space has no spaces/ to name them in.
func TestNameWikiFormat4NoNoshareStep(t *testing.T) {
	t.Parallel()
	wk := spacesNamingWiki(t, 0, false)
	text := naming4Alice("noshare = #noshare, private/alice/diary/, groups/\n")
	got := naming4Reload(t, wk, text)
	if want := []string{"private/alice/diary/", "groups/"}; !slices.Equal(got.NoshareFolder, want) {
		t.Errorf("noshare taken: %v, want %v", got.NoshareFolder, want)
	}
	b, err := os.ReadFile(wk.Store.ConfigPath())
	if err != nil || string(b) != text {
		t.Errorf("the settings file changed: %q (%v)", b, err)
	}
}

// The format is noted by writing its file alone: no commit has it, and
// no repository tracks it, as in format 4 .zone/ is no repository's, nor
// does the SQLite store keep it or a version name it.
func TestNameWikiFormat4CommitsNothingAtRoot(t *testing.T) {
	t.Parallel()
	wk := spacesNamingWiki(t, 0, false)
	naming4Reload(t, wk, naming4Alice(""))
	if store.OpenerInUse() != nil {
		naming4NotStored(t, wk, store.FormatFileName)
	} else {
		if got := spacesGitIn(t, wk, "main", "log", "--all", "--format=%s", "--", store.FormatFileName); got != "" {
			t.Errorf("a commit of %s: %q", store.FormatFileName, got)
		}
		if got := spacesGitIn(t, wk, "main", "ls-files", "--", store.FormatFileName); got != "" {
			t.Errorf("%s tracked: %q", store.FormatFileName, got)
		}
	}
	if _, err := os.Stat(wk.Store.FormatPath()); err != nil {
		t.Errorf("%s not written: %v", store.FormatFileName, err)
	}
}

// naming4NotStored: the SQLite store, which keeps versions of this wiki,
// neither holds rel nor has a version that wrote it.
func naming4NotStored(t *testing.T, wk *spacesTestWiki, rel string) {
	t.Helper()
	ctx, versions := context.Background(), 0
	h, err := wk.HistoryIn("")
	if err != nil {
		t.Fatal(err)
	}
	err = h.Log(ctx, storage.LogAsk{In: storage.Whole(), Files: true}, func(c storage.Change) bool {
		versions++
		for _, f := range c.Files {
			if f.Rel == rel {
				t.Errorf("a version of %s: %+v", rel, c)
			}
		}
		return true
	})
	if err != nil || versions == 0 {
		t.Errorf("the store's versions: %d, %v", versions, err)
	}
	if f, err := wk.FileStore().Open(ctx, rel); err == nil {
		f.Close()
		t.Errorf("%s is in the store", rel)
	} else if !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("%s: can't be told: %v", rel, err)
	}
}
