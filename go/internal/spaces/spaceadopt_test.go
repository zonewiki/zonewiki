package spaces

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// adoptWords: the words of what AdoptSpaceChecks refuses for key, sorted.
func adoptWords(wk *spacesTestWiki, key, title string, given []people.SpaceEntry) []string {
	var words []string
	for _, r := range wk.AdoptSpaceChecks(key, title, given) {
		words = append(words, r.Word)
	}
	slices.Sort(words)
	return slices.Compact(words)
}

// adoptSpacedWiki: a wiki of a store per space (main alone), its users
// alice, bob and frank, and the space garden (its file).
func adoptSpacedWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesSpacedWikiOn(t, nil, "main")
	spacesWithUsers(t, wk, "alice", "bob", "frank")
	spacesWriteSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	return wk
}

// adoptPut: text written at rel in the wiki's folder, its folders made.
func adoptPut(t *testing.T, wk *spacesTestWiki, rel, text string) {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// adoptList: key put on the list of the repositories Zonewiki made.
func adoptList(t *testing.T, wk *spacesTestWiki, key string) {
	t.Helper()
	if err := store.ListRepos(wk.Cfg.Data, false, store.RepoMade{Key: key, How: store.RepoByAdopt}); err != nil {
		t.Fatal(err)
	}
}

// Design-8 4.3's rows that read the registry, for each kind of space: a
// made space's name is taken by a space's file, an ended space's, a
// watch, a connection's limit (a grants file that can't be read names
// every name) and the list of the repositories Zonewiki made (one that
// can't be read lists every key); its entries keep an owner and name
// people there are. A private or personal space's user is one of the
// wiki's, its key not listed, a private one's file not there, and
// neither takes entries.
func TestAdoptSpaceChecks(t *testing.T) {
	t.Parallel()
	owns := func(wk *spacesTestWiki) []people.SpaceEntry { return entries(t, wk, "alice:owns") }
	cases := []struct {
		name, key, title string
		given            func(wk *spacesTestWiki) []people.SpaceEntry
		plant            func(t *testing.T, wk *spacesTestWiki)
		want             string
	}{
		{name: "made, free", key: "barn", title: "The barn", given: owns},
		{name: "made, a space's file", key: "garden", given: owns, want: "taken"},
		{name: "made, an ended space", key: "barn", given: owns, want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			spacesWriteSpace(t, wk, "barn", "members = frank:owns\nended = yes\n")
		}},
		{name: "made, a watch", key: "barn", given: owns, want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			nameTakenWrite(t, wk.WatchPath("bob"), `{"watch":{"`+wk.Layout().SpaceFolder("barn")+`/plan":1}}`)
		}},
		{name: "made, a connection", key: "barn", given: owns, want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			nameTakenWrite(t, wk.GrantsPath(), "{not json")
		}},
		{name: "made, listed", key: "barn", given: owns, want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) { adoptList(t, wk, "barn") }},
		{name: "made, a list that can't be read", key: "barn", given: owns, want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			adoptPut(t, wk, ".zone/repos", "barn\n")
		}},
		{name: "made, no owner", key: "barn", want: "members", given: func(wk *spacesTestWiki) []people.SpaceEntry { return entries(t, wk, "alice:writes") }},
		{name: "made, a bad title", key: "barn", title: "Ba\u202ern", given: owns, want: "name"},
		{name: "private, free", key: "~/alice/journal"},
		{name: "private, no such user", key: "~/zed/journal", want: "name"},
		{name: "private, its file", key: "~/alice/journal", want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			adoptPut(t, wk, ".zone/spaces/~alice/journal", "title = Journal\n")
		}},
		{name: "private, listed", key: "~/alice/journal", want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) { adoptList(t, wk, "~/alice/journal") }},
		{name: "private, entries", key: "~/alice/journal", given: owns, want: "members"},
		{name: "personal, free", key: "~/alice/home"},
		{name: "personal, no such user", key: "~/zed/home", want: "name"},
		{name: "personal, listed", key: "~/alice/home", want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) { adoptList(t, wk, "~/alice/home") }},
		{name: "main", key: "main", want: "name"},
		{name: "no key", key: "a/../b", want: "name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wk := adoptSpacedWiki(t)
			if c.plant != nil {
				c.plant(t, wk)
			}
			var given []people.SpaceEntry
			if c.given != nil {
				given = c.given(wk)
			}
			got := strings.Join(adoptWords(wk, c.key, c.title, given), ",")
			if got != c.want {
				t.Errorf("refused %q, want %q: %v", got, c.want, wk.AdoptSpaceChecks(c.key, c.title, given))
			}
		})
	}
}

// F4: a made space's key whose folder holds a repository Zonewiki didn't
// make has no store, so whether its folder is free is read from the disk
// (the space's file, watches, connections), never from the page store:
// the folder there takes the name for every maker, and is free for adopt.
func TestAdoptFolderFreeUnlistedReadsDisk(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, "barn/.git/HEAD", "ref: refs/heads/main\n")
	adoptPut(t, wk, "barn/plan.md", "# Plan\n")
	if r := wk.AdoptSpaceChecks("barn", "", entries(t, wk, "alice:owns")); len(r) > 0 {
		t.Errorf("an unlisted folder refused for adopt: %v", r)
	}
	if !wk.SpaceNameTaken("barn") {
		t.Error("a folder on disk at the key: the name isn't taken for a new space")
	}
	if wk.SpaceNameTaken("loft") {
		t.Error("loft taken")
	}
}

// F2: while an adopt's journal says it is in its switch, its key's folder
// may be in the archive and its repository not yet in place: every maker
// of a space (the browser's, the host's) counts the key as taken. A
// journal in its stage takes nothing; one that can't be read takes every
// name.
func TestAdoptSpaceTakenWhileSwitchJournal(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"barn","step":"stage"}`)
	if wk.SpaceNameTaken("barn") {
		t.Fatal("a stage takes the name")
	}
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"barn","step":"switch"}`)
	if !wk.SpaceNameTaken("barn") || wk.SpaceNameTaken("loft") {
		t.Errorf("barn taken %v, loft taken %v", wk.SpaceNameTaken("barn"), wk.SpaceNameTaken("loft"))
	}
	if _, err := wk.MakeSpaceOnHost("barn", entries(t, wk, "alice:owns"), false); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("the host made it: %v", err)
	}
	if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "barn", "", nil); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("the browser made it: %v", err)
	}
	if r := adoptWords(wk, "barn", "", entries(t, wk, "alice:owns")); !slices.Contains(r, "taken") {
		t.Errorf("adopt of another folder at barn: %v", r)
	}
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"~/alice/journal","step":"switch"}`)
	if _, err := wk.MakePrivateSpaceOp(sharedtest.HoldPages(t, wk), access.AsUser("alice"), "journal", ""); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("alice made her private space: %v", err)
	}
	adoptPut(t, wk, ".zone/adopt.json", `{"key":`)
	if !wk.SpaceNameTaken("loft") {
		t.Error("a journal that can't be read: loft isn't taken")
	}
}

// The writes of adopt's last step run under its exclusive settings lock
// (LockSettings) and go through the held file (EditHeldSpaceFile, the
// held private write), never the shared lock, which would wait on that
// holder for ever: a made space's file (members, title, one log line by
// the host) and a private space's (its title, no log line).
func TestAdoptHeldWritesNoDeadlock(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	given := entries(t, wk, "alice:owns")
	h, err := wk.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	go func() { done <- wk.AdoptSpaceOnHost(h, "barn", "The barn", given) }()
	go func() { done <- wk.AdoptPrivateSpaceOnHost(h, "alice", "journal", "Journal") }()
	for range 2 {
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			h.Unlock()
			t.Fatal("a write under the held settings lock waits on it")
		}
	}
	h.Unlock()
	made, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, ".zone", "spaces", "barn"))
	private, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, ".zone", "spaces", "~alice", "journal"))
	log, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, ".zone", people.SpacesLogName))
	if !strings.Contains(string(made), "members = alice:owns") || !strings.Contains(string(made), "title = The barn") {
		t.Errorf("the made space's file: %q", made)
	}
	if !strings.Contains(string(private), "title = Journal") {
		t.Errorf("the private space's file: %q", private)
	}
	if n := strings.Count(string(log), `"space":"barn"`); n != 1 || strings.Contains(string(log), "journal") || !strings.Contains(string(log), `"by":""`) {
		t.Errorf("the log: %q", log)
	}
	if sp, ok := wk.Space("barn"); !ok || sp.Title != "The barn" {
		t.Errorf("barn isn't taken up: %+v %v", sp, ok)
	}
}
