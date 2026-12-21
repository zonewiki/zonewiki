package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
	for _, r := range wk.AdoptSpaceChecks(key, title, given, AdoptFirst) {
		words = append(words, r.Word)
	}
	slices.Sort(words)
	return slices.Compact(words)
}

// adoptSpacedWiki: a named wiki of a store per space (main alone), its users
// alice, bob and frank, and the space garden (its file).
func adoptSpacedWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesSpacedWikiOn(t, nil, "main")
	spacesWithUsers(t, wk, "alice", "bob", "frank")
	if err := wk.NoteFormat(store.ReposFormat); err != nil {
		t.Fatal(err)
	}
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
				t.Errorf("refused %q, want %q: %v", got, c.want, wk.AdoptSpaceChecks(c.key, c.title, given, AdoptFirst))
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
	if r := wk.AdoptSpaceChecks("barn", "", entries(t, wk, "alice:owns"), AdoptFirst); len(r) > 0 {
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
// of a space (the browser's, the host's) counts the key as taken, but
// the rerun that finishes that adopt. A journal in its stage takes
// nothing; one that can't be read takes every name, that rerun's too.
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
	if r := wk.AdoptSpaceChecks("barn", "", entries(t, wk, "alice:owns"), AdoptInSwitch); len(r) > 0 {
		t.Errorf("the rerun finishing barn's adopt: %v", r)
	}
	if r := wk.AdoptSpaceChecks("loft", "", entries(t, wk, "alice:owns"), AdoptInSwitch); len(r) > 0 {
		t.Errorf("loft beside barn's switch: %v", r)
	}
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"~/alice/journal","step":"switch"}`)
	if _, err := wk.MakePrivateSpaceOp(sharedtest.HoldPages(t, wk), access.AsUser("alice"), "journal", ""); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("alice made her private space: %v", err)
	}
	adoptPut(t, wk, ".zone/adopt.json", `{"key":`)
	if !wk.SpaceNameTaken("loft") {
		t.Error("a journal that can't be read: loft isn't taken")
	}
	if r := wk.AdoptSpaceChecks("barn", "", entries(t, wk, "alice:owns"), AdoptInSwitch); len(r) == 0 {
		t.Error("a journal that can't be read: a rerun finishing barn's adopt isn't refused")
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
	go func() { done <- wk.adoptMadeFile(h, "barn", "The barn", given) }()
	go func() { done <- wk.adoptPrivateFile(h, "alice", "journal", "Journal") }()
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

// adoptRaceSwitch: maker run while the settings lock is held, as adopt
// holds it from A7: once maker has passed its unlocked checks and waits
// on the lock (adoptRaceWaiting), an adopt's journal of key turns to its
// switch (adopt killed after A10), then the lock is let go. maker's
// error.
func adoptRaceSwitch(t *testing.T, wk *spacesTestWiki, key string, maker func() error) error {
	t.Helper()
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"`+key+`","step":"stage"}`)
	h, err := wk.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- maker() }()
	if !adoptRaceWaiting(done) {
		h.Unlock()
		t.Fatalf("the maker of %s never waited on the settings lock", key)
	}
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"`+key+`","step":"switch"}`)
	h.Unlock()
	return <-done
}

// adoptRaceWaiting: adoptRaceSwitch's maker is seen waiting on the
// settings lock, its goroutine's stack in the lock's take
// (store.(*Store).takeSettingsLock): read from the stacks of all
// goroutines, so no sleep guesses when it got there. False where the
// maker ended first (done) or isn't seen there within ten seconds.
func adoptRaceWaiting(done chan error) bool {
	buf := make([]byte, 1<<20)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if len(done) > 0 {
			return false
		}
		n := runtime.Stack(buf, true)
		if n == len(buf) {
			buf = make([]byte, 2*len(buf))
			continue
		}
		for _, g := range strings.Split(string(buf[:n]), "\n\n") {
			if strings.Contains(g, "adoptRaceSwitch.func") && strings.Contains(g, "store.(*Store).takeSettingsLock") {
				return true
			}
		}
	}
	return false
}

// Each maker of a made space asks again under the space file's lock
// whether an adopt's switch names the name (design-8 S6): one that
// checked while the journal said stage, then waited on adopt's lock, is
// refused as taken, and no file is written: the browser's maker, the
// host's space add, and Make shared.
func TestAdoptMakersRecheckSwitchUnderLock(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	for name, maker := range map[string]func() error{
		"barn": func() error { _, err := wk.MakeSpaceOp(access.AsUser("alice"), "barn", "", nil); return err },
		"loft": func() error { _, err := wk.MakeSpaceOnHost("loft", entries(t, wk, "alice:owns"), false); return err },
	} {
		if err := adoptRaceSwitch(t, wk, name, maker); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("%s made: %v", name, err)
		}
		if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, name)); !os.IsNotExist(err) {
			t.Errorf("%s's file is there: %v", name, err)
		}
	}
	sh := sharedJournal(t)
	ph := sharedtest.HoldPages(t, sh)
	alice := access.AsUser("alice")
	var ask interface{ Digest() string }
	if _, err := sh.SharePrivateOp(ph, alice, "journal", "journal", "", nil, ""); !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	err := adoptRaceSwitch(t, sh, "journal", func() error {
		_, err := sh.SharePrivateOp(ph, alice, "journal", "journal", "", nil, ask.Digest())
		return err
	})
	if !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("Make shared made it: %v", err)
	}
	if _, err := os.Lstat(sh.StatePath(people.SpaceFilesDir, "journal")); !os.IsNotExist(err) {
		t.Errorf("journal's file is there: %v", err)
	}
}

// Make private asks the same of the private space's key it moves the
// folder to: refused as taken, the made space's folder, its file and its
// pages where they were, no private space's file and no intent.
func TestAdoptMakePrivateRechecksSwitchUnderLock(t *testing.T) {
	t.Parallel()
	wk := makePrivateWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	yes := wk.MakePrivateYes(alice, "shed")
	if yes == "" {
		t.Fatal("Make private isn't offered")
	}
	file := wk.StatePath(people.SpaceFilesDir, "shed")
	was, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := adoptRaceSwitch(t, wk, "~/alice/shed", func() error { return wk.MakePrivateOp(ph, alice, "shed", yes) }); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("Make private made it: %v", err)
	}
	if now, err := os.ReadFile(file); err != nil || string(now) != string(was) {
		t.Errorf("shed's file: %q, %v; want it as it was", now, err)
	}
	if _, _, err := wk.PageStore().Read(t.Context(), "shed/beds"); err != nil {
		t.Errorf("shed's page left its folder: %v", err)
	}
	if _, _, err := wk.PageStore().Read(t.Context(), "~/alice/shed/beds"); err == nil {
		t.Error("shed's page is in the private space's folder")
	}
	if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, "~alice", "shed")); !os.IsNotExist(err) {
		t.Errorf("the private space's file is there: %v", err)
	}
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("an intent is written: %+v, %v", open, err)
	}
}

// S4's check fails closed: a .git that can't be looked at (a symlink to
// nothing), or a list of repositories that can't be read beside a .git,
// counts as another's repository; in one store a space's folder is no
// store key, and nothing is asked.
func TestAdoptFolderGitFailsClosed(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "barn"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(wk.Cfg.Data, "nowhere"), filepath.Join(wk.Cfg.Data, "barn", ".git")); err != nil {
		t.Fatal(err)
	}
	if !wk.folderHoldsOthersGit("barn") {
		t.Error("a .git that can't be looked at: barn free")
	}
	adoptPut(t, wk, "loft/.git/HEAD", "ref: refs/heads/main\n")
	adoptList(t, wk, "loft")
	if wk.folderHoldsOthersGit("loft") {
		t.Error("a listed loft: taken")
	}
	adoptPut(t, wk, ".zone/"+store.ReposListName, "not a list\n")
	if !wk.folderHoldsOthersGit("loft") {
		t.Error("a list that can't be read: loft free")
	}
	one := spacesSpacesWiki(t)
	adoptPut(t, one, "spaces/barn/.git/HEAD", "ref: refs/heads/main\n")
	if one.folderHoldsOthersGit("barn") {
		t.Error("one store: barn's .git asked")
	}
}

// The private browser maker asks too whether something lies at the
// private space's folder (check F4): files put there by hand refuse it.
func TestAdoptPrivateMakerFolderOnDisk(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, "~/alice/journal/day.md", "# Day\n")
	ph := sharedtest.HoldPages(t, wk)
	if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", ""); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("alice made her private space over the folder: %v", err)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "notes", ""); err != nil {
		t.Errorf("notes: %v", err)
	}
}

// A private space's folder on the list of the repositories Zonewiki made
// is its own (F4): one with pages is made a space as it is, and made
// again after it is removed (its folder and store kept). Another
// owner's listed folder frees nothing, and a list that can't be read
// refuses where a folder is there.
func TestAdoptPrivateMakerListedFolder(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, wk)
	adoptPut(t, wk, "~/alice/papers/y.md", "# Y\n")
	adoptList(t, wk, "~/alice/papers")
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "papers", ""); err != nil {
		t.Fatalf("papers over its listed folder: %v", err)
	}
	if err := wk.RemovePrivateSpaceOp(ph, alice, "papers", removeYes(ph, wk, alice, "papers")); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "papers", ""); err != nil {
		t.Errorf("papers made again: %v", err)
	}
	adoptPut(t, wk, "~/alice/journal/day.md", "# Day\n")
	adoptList(t, wk, "~/bob/journal")
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("journal over a folder not listed, bob's listed: %v", err)
	}
	adoptPut(t, wk, "~/alice/notes/n.md", "# N\n")
	adoptList(t, wk, "~/alice/notes")
	adoptPut(t, wk, ".zone/"+store.ReposListName, "not a list\n")
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "notes", ""); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("notes beside a list that can't be read: %v", err)
	}
}

// A rerun of an adopt cut off once A13 began (AdoptListing) passes the
// rows its own writes refuse, the key listed and the space's file there,
// a made space's and a private one's; a rerun cut off before A13
// (AdoptInSwitch) is refused by them, and so is a first run.
func TestAdoptChecksPassOwnListing(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"barn","step":"switch"}`)
	adoptList(t, wk, "barn")
	adoptPut(t, wk, ".zone/spaces/barn", "members = alice:owns\n")
	adoptList(t, wk, "~/alice/journal")
	adoptPut(t, wk, ".zone/spaces/~alice/journal", "title = Days\n")
	for key, given := range map[string][]people.SpaceEntry{"barn": entries(t, wk, "alice:owns"), "~/alice/journal": nil} {
		if r := wk.AdoptSpaceChecks(key, "", given, AdoptListing); len(r) > 0 {
			t.Errorf("%s, its own listing passed: %v", key, r)
		}
		for _, at := range []AdoptResume{AdoptFirst, AdoptInSwitch} {
			if r := wk.AdoptSpaceChecks(key, "", given, at); len(r) == 0 {
				t.Errorf("%s at %d: nothing refused", key, at)
			}
		}
	}
}

// A rerun at AdoptListing with the key's file there asks nothing of the
// journal's entries or the user (M1): the file names the members, and a
// user or entry removed since can't keep the adopt cut off for ever. Nor
// does a grant or watch naming the live space refuse it (L1). Without
// the file, still to be written with them, the entries and the user are
// asked, and a grant or watch naming the key refuses.
func TestAdoptChecksListingFileThere(t *testing.T) {
	t.Parallel()
	gone := []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "carol", Role: people.SpaceWrites}}
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"barn","step":"switch","listed":true}`)
	adoptPut(t, wk, ".zone/spaces/barn", "members = alice:owns\n")
	adoptPut(t, wk, ".zone/spaces/~zed/journal", "title = Days\n")
	nameTakenWrite(t, wk.WatchPath("bob"), `{"watch":{"`+wk.Layout().SpaceFolder("barn")+`/plan":1}}`)
	for key, given := range map[string][]people.SpaceEntry{"barn": gone, "~/zed/journal": nil} {
		if r := wk.AdoptSpaceChecks(key, "", given, AdoptListing); len(r) > 0 {
			t.Errorf("%s, its file there: %v", key, r)
		}
	}
	bare := adoptSpacedWiki(t)
	adoptPut(t, bare, ".zone/adopt.json", `{"key":"barn","step":"switch","listed":true}`)
	for key, given := range map[string][]people.SpaceEntry{"barn": gone, "~/zed/journal": nil} {
		if r := bare.AdoptSpaceChecks(key, "", given, AdoptListing); len(r) == 0 {
			t.Errorf("%s, no file: its entries or user passed", key)
		}
	}
	if r := bare.AdoptSpaceChecks("barn", "", nil, AdoptListing); len(r) == 0 {
		t.Error("barn, no file: a list of entries without an owner passed")
	}
	nameTakenWrite(t, bare.WatchPath("bob"), `{"watch":{"`+bare.Layout().SpaceFolder("barn")+`/plan":1}}`)
	if r := bare.AdoptSpaceChecks("barn", "", entries(t, bare, "alice:owns"), AdoptListing); len(r) == 0 {
		t.Error("barn, no file: a watch naming it passed")
	}
}

// A personal space has no file: at AdoptListing its user row is
// skipped once the key is on .zone/repos (a removed user's listed home
// is any removed user's), and asked while it isn't.
func TestAdoptChecksListingPersonalListed(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"~/zed/home","step":"switch","listed":true}`)
	if r := wk.AdoptSpaceChecks("~/zed/home", "", nil, AdoptListing); len(r) == 0 {
		t.Error("~/zed/home, not listed: its user no one's, passed")
	}
	adoptList(t, wk, "~/zed/home")
	if r := wk.AdoptSpaceChecks("~/zed/home", "", nil, AdoptListing); len(r) > 0 {
		t.Errorf("~/zed/home, listed: %v", r)
	}
}

// At AdoptListing a .zone/repos that can't be read is no listing: a
// personal key's user row still runs and refuses (L1, fail-closed).
func TestAdoptChecksListingUnreadableListRefuses(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"~/zed/home","step":"switch","listed":true}`)
	adoptPut(t, wk, ".zone/"+store.ReposListName, "not a list\n")
	if r := wk.AdoptSpaceChecks("~/zed/home", "", nil, AdoptListing); len(r) == 0 {
		t.Error("~/zed/home beside a list that can't be read: its user no one's, passed")
	}
}

// At AdoptListing a space's file that can't be looked at (its folder
// shut) is not there: a made space's rows still run and refuse (L1,
// fail-closed).
func TestAdoptChecksListingFileUnseenRefuses(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, ".zone/adopt.json", `{"key":"barn","step":"switch","listed":true}`)
	adoptPut(t, wk, ".zone/spaces/barn", "members = alice:owns\n")
	shut := filepath.Join(wk.Cfg.Data, ".zone", "spaces")
	nameTakenLock(t, shut)
	if _, err := os.Lstat(filepath.Join(shut, "barn")); err == nil {
		t.Skip("this user looks into every folder (root)")
	}
	gone := []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "carol", Role: people.SpaceWrites}}
	if r := wk.AdoptSpaceChecks("barn", "", gone, AdoptListing); len(r) == 0 {
		t.Error("barn, its file not lookable: its entries passed")
	}
}

// A13's door writes what is missing and leaves a file there as it is
// (left, no log line): a made space's and a private space's; a personal
// space has none, and nothing is written.
func TestAdoptSpaceFileLeavesOneThere(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, ".zone/spaces/~alice/journal", "title = Mine\n")
	h, err := wk.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	leftMade, errMade := wk.AdoptSpaceFileOnHost(h, "garden", "", entries(t, wk, "alice:owns"))
	leftPrivate, errPrivate := wk.AdoptSpaceFileOnHost(h, "~/alice/journal", "Journal", nil)
	leftHome, errHome := wk.AdoptSpaceFileOnHost(h, "~/alice/home", "", nil)
	leftBarn, errBarn := wk.AdoptSpaceFileOnHost(h, "barn", "The barn", entries(t, wk, "alice:owns"))
	if _, err := wk.AdoptSpaceFileOnHost(h, "main", "", nil); err == nil || !strings.Contains(err.Error(), "no space's folder adopt takes") {
		t.Errorf("the main space's file written by adopt: %v", err)
	}
	if _, err := wk.AdoptSpaceFileOnHost(h, "a/../b", "", nil); err == nil || !strings.Contains(err.Error(), "no space's folder adopt takes") {
		t.Errorf("a key that is no store's: written: %v", err)
	}
	h.Unlock()
	if !strings.Contains(leftMade, "differ") || errMade != nil || !strings.Contains(leftPrivate, "the adopt's") || errPrivate != nil {
		t.Errorf("made %q %v, private %q %v; want both left, garden's members said to differ", leftMade, errMade, leftPrivate, errPrivate)
	}
	if leftHome != "" || errHome != nil || leftBarn != "" || errBarn != nil {
		t.Errorf("home %v %v, barn %v %v; want both written", leftHome, errHome, leftBarn, errBarn)
	}
	for rel, want := range map[string]string{".zone/spaces/garden": "title = The garden\nmembers = alice:owns, bob:writes\n", ".zone/spaces/~alice/journal": "title = Mine\n"} {
		if b, err := os.ReadFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); err != nil || string(b) != want {
			t.Errorf("%s: %q, %v", rel, b, err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(wk.Cfg.Data, ".zone/spaces/barn")); err != nil || !strings.Contains(string(b), "members = alice:owns") {
		t.Errorf("barn's file: %q %v", b, err)
	}
	if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, ".zone/spaces/~alice/home")); !os.IsNotExist(err) {
		t.Errorf("a personal space's file: %v", err)
	}
}

// A13's door says why a file it leaves is no worry or is (L3): one with
// the adopt's members, one whose members differ, one that can't be read.
func TestAdoptSpaceFileSaysTheFileLeft(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, ".zone/spaces/barn", "members = alice:owns\n")
	adoptPut(t, wk, ".zone/spaces/loft", "members = alice:owns\nbogus = 1\n")
	h, err := wk.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	for key, want := range map[string]string{"barn": "are the adopt's", "loft": "can't be read", "garden": "alice:owns, bob:writes differ from the adopt's entries alice:owns"} {
		if left, err := wk.AdoptSpaceFileOnHost(h, key, "", entries(t, wk, "alice:owns")); err != nil || !strings.Contains(left, want) {
			t.Errorf("%s: %q %v, want %q", key, left, err, want)
		}
	}
}
