package spaces

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// adoptWords: the words of what AdoptSpaceChecks refuses for key, sorted.
func adoptWords(wk *spacesTestWiki, key, title string, given []people.SpaceEntry) []string {
	var words []string
	_, refused := wk.AdoptSpaceChecks(key, title, given, false)
	for _, r := range refused {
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
	if err := wk.NoteFormat(); err != nil {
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
			nameTakenWrite(t, wk.WatchPath("bob"), `{"watch":{"`+place.SpaceFolder("barn")+`/plan":1}}`)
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
		{name: "made, a lock in its title", key: "barn", title: "\U0001F512 Barn", given: owns, want: "name"},
		{name: "private, free", key: "~/alice/journal"},
		{name: "private, a lock in its title", key: "~/alice/journal", title: "\U0001F512 Journal"},
		{name: "private, no such user", key: "~/zed/journal", want: "name"},
		{name: "private, its file", key: "~/alice/journal", want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			adoptPut(t, wk, ".zone/spaces/~alice/journal", "title = Journal\n")
		}},
		{name: "private, listed", key: "~/alice/journal", want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) { adoptList(t, wk, "~/alice/journal") }},
		{name: "private, entries", key: "~/alice/journal", given: owns, want: "members"},
		{name: "personal, free", key: "~/alice/home"},
		{name: "personal, no such user", key: "~/zed/home", want: "name"},
		{name: "personal, listed", key: "~/alice/home", want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) { adoptList(t, wk, "~/alice/home") }},
		{name: "made, a folder there", key: "barn", given: owns, want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			adoptPut(t, wk, "barn/.git/HEAD", "ref: refs/heads/main\n")
		}},
		{name: "made, a file there in another case", key: "barn", given: owns, want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			adoptPut(t, wk, "Barn", "x")
		}},
		{name: "personal, a folder there", key: "~/alice/home", want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			adoptPut(t, wk, "~/alice/home/x.md", "x")
		}},
		{name: "made, by adopt in place, its file there", key: "barn", given: owns, want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			adoptPut(t, wk, "barn/x.md", "x")
			adoptList(t, wk, "barn")
			adoptPut(t, wk, ".zone/spaces/barn", "members = alice:owns\n")
		}},
		{name: "private, by adopt in place, its file there", key: "~/alice/journal", want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			adoptPut(t, wk, "~/alice/journal/x.md", "x")
			adoptList(t, wk, "~/alice/journal")
			adoptPut(t, wk, ".zone/spaces/~alice/journal", "title = Days\n")
		}},
		{name: "made, by a change of format in place, its file gone", key: "barn", given: owns, want: "taken", plant: func(t *testing.T, wk *spacesTestWiki) {
			adoptPut(t, wk, "barn/x.md", "x")
			if err := store.ListRepos(wk.Cfg.Data, false, store.RepoMade{Key: "barn", How: store.RepoByFormat}); err != nil {
				t.Fatal(err)
			}
		}},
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
				t.Errorf("refused %q, want %q", got, c.want)
			}
		})
	}
}

// A key on the list of the repositories Zonewiki made, one an adopt was cut
// off with before or after its rename, is taken for every maker of a space:
// the browser's, the host's, a private space's; a list that can't be read
// takes every name. AdoptSpaceChecks gives its line back as cut where its
// folder is there and nothing else refuses, for made, private and personal;
// where it isn't, the refusal tells a disk to mount from a folder moved away.
func TestAdoptCutOffKeyIsHeld(t *testing.T) {
	t.Parallel()
	for _, placed := range []bool{false, true} {
		wk := adoptSpacedWiki(t)
		for _, key := range []string{"barn", "~/alice/journal", "~/alice/home"} {
			adoptList(t, wk, key)
			if placed {
				adoptPut(t, wk, key+"/x.md", "x")
			}
			var given []people.SpaceEntry
			if key == "barn" {
				given = entries(t, wk, "alice:owns")
			}
			cut, refused := wk.AdoptSpaceChecks(key, "", given, false)
			if placed && (len(refused) > 0 || cut.Key != key) || !placed && (len(refused) != 1 || cut.Key != "") {
				t.Errorf("%s, in place %v: cut %+v, refused %v", key, placed, cut, refused)
			}
			const finishes = "a run without --dry-run finishes it"
			if _, dry := wk.AdoptSpaceChecks(key, "", given, true); !placed && (len(dry) != 1 || !strings.Contains(dry[0].Text, finishes) || strings.Contains(refused[0].Text, finishes)) {
				t.Errorf("%s, not in place: a dry run says %v, a run %v; want %q in the first alone", key, dry, refused, finishes)
			}
			for _, says := range []string{"if its disk isn't mounted, mount it", "only if you moved the folder away on purpose, stop Zonewiki, take its line out of .zone/repos, then adopt again"} {
				if !placed && (len(refused) != 1 || !strings.Contains(refused[0].Text, says)) {
					t.Errorf("%s, not in place: %v, want %q", key, refused, says)
				}
			}
		}
		if !wk.SpaceNameTaken("barn") || wk.SpaceNameTaken("loft") {
			t.Errorf("in place %v: barn taken %v, loft taken %v", placed, wk.SpaceNameTaken("barn"), wk.SpaceNameTaken("loft"))
		}
		if _, err := wk.MakeSpaceOnHost("barn", entries(t, wk, "alice:owns"), false); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("the host made it: %v", err)
		}
		if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "barn", "", nil); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("the browser made it: %v", err)
		}
		if _, err := wk.MakePrivateSpaceOp(sharedtest.HoldPages(t, wk), access.AsUser("alice"), "journal", ""); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("alice made her private space: %v", err)
		}
		adoptPut(t, wk, ".zone/repos", "barn\n")
		if !wk.SpaceNameTaken("loft") {
			t.Error("a list that can't be read: loft isn't taken")
		}
	}
}

// A key whose repository Zonewiki made itself is taken; for a personal space,
// which a start makes, the refusal names the whole way out.
func TestAdoptOfAKeyZonewikiMade(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	for key, says := range map[string]string{"barn": "a space's already",
		"~/alice/home": "stop Zonewiki, move that folder, which holds alice's pages, out of the wiki's folder, take its line out of .zone/repos, then adopt again"} {
		adoptPut(t, wk, ".zone/repos", key+"\twrite\t"+strings.Repeat("ab", 20)+"\n")
		adoptPut(t, wk, key+"/x.md", "x")
		var given []people.SpaceEntry
		if key == "barn" {
			given = entries(t, wk, "alice:owns")
		}
		_, refused := wk.AdoptSpaceChecks(key, "", given, false)
		if len(refused) != 1 || refused[0].Word != "taken" || !strings.Contains(refused[0].Text, says) {
			t.Errorf("%s: %v, want taken, %q", key, refused, says)
		}
	}
}

// A deletion for good left open that names the key refuses its adopt, a
// home's too: the next start would find a folder at the key, and the
// deletion wait for good.
func TestAdoptRefusedWhileADeletionNamesTheKey(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"barn", "~/alice/journal", "~/alice/home"} {
		wk := adoptSpacedWiki(t)
		adoptPut(t, wk, ".zone/sequences/x/intent.json", "{") // one that can't be read names every key
		var given []people.SpaceEntry
		if key == "barn" {
			given = entries(t, wk, "alice:owns")
		}
		if r := adoptWords(wk, key, "", given); !slices.Equal(r, []string{"taken"}) {
			t.Errorf("%s: %v, want taken", key, r)
		}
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
// holds it: once maker has passed its unlocked checks and waits
// on the lock (adoptRaceWaiting), key is listed by adopt (one killed
// before its rename), then the lock is let go. maker's
// error.
func adoptRaceSwitch(t *testing.T, wk *spacesTestWiki, key string, maker func() error) error {
	t.Helper()
	h, err := wk.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- maker() }()
	if !adoptRaceWaiting(done, "adoptRaceSwitch.func") {
		h.Unlock()
		t.Fatalf("the maker of %s never waited on the settings lock", key)
	}
	adoptList(t, wk, key)
	h.Unlock()
	return <-done
}

// adoptRaceWaiting: the maker started by the test function of the name in
// (as a stack says it) is seen waiting on the settings lock, its
// goroutine's stack in the lock's take
// (store.(*Store).takeSettingsLock): read from the stacks of all
// goroutines, so no sleep guesses when it got there. False where the
// maker ended first (done); without a time limit, which a slow machine
// would run into.
func adoptRaceWaiting(done chan error, in string) bool {
	buf := make([]byte, 1<<20)
	for ; ; time.Sleep(20 * time.Millisecond) {
		if len(done) > 0 {
			return false
		}
		n := runtime.Stack(buf, true)
		if n == len(buf) {
			buf = make([]byte, 2*len(buf))
			continue
		}
		for _, g := range strings.Split(string(buf[:n]), "\n\n") {
			if strings.Contains(g, in) && strings.Contains(g, "store.(*Store).takeSettingsLock") {
				return true
			}
		}
	}
}

// Each maker of a made space asks again under the space file's lock
// whether the name is listed (design-8 S6): one that checked before an
// adopt listed it, then waited on adopt's lock, is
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
}

// S4's check fails closed: a .git that can't be looked at (a symlink to
// nothing), or a list of repositories that can't be read beside a .git,
// counts as another's repository. The host makes no space on such a folder,
// and the start's line says to adopt it from outside the wiki.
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
	if _, err := wk.MakeSpaceOnHost("barn", entries(t, wk, "alice:owns"), true); err == nil || !strings.Contains(err.Error(), "holds a git repository Zonewiki didn't make") {
		t.Errorf("a space made on another's repository: %v", err)
	}
	if lines := strings.Join(wk.SpacesStartLines(), "\n"); !strings.Contains(lines, "barn") || !strings.Contains(lines, "zonewiki space adopt THAT-FOLDER NAME") {
		t.Errorf("the start says %q, want barn and its adopt", lines)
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

// A folder at a private space's place that no space keeps refuses its
// name, also one on the list of the repositories Zonewiki made (a private
// space's a version before removed), and nothing in it changes.
func TestAdoptPrivateMakerListedFolder(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	adoptPut(t, wk, "~/alice/papers/y.md", "# Y\n")
	adoptList(t, wk, "~/alice/papers")
	if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "papers", ""); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("papers over its listed folder: %v", err)
	}
	if got := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, "~/alice/papers/y.md")); got != "# Y\n" {
		t.Errorf("its page: %q", got)
	}
}

// Adopt's last write is refused where the space's file is there, which stays
// as it is, an empty one too: a made space's and a private space's; a
// personal space has none, and nothing is written.
func TestAdoptSpaceFileNeverWrittenOver(t *testing.T) {
	t.Parallel()
	wk := adoptSpacedWiki(t)
	adoptPut(t, wk, ".zone/spaces/~alice/journal", "title = Mine\n")
	adoptPut(t, wk, ".zone/spaces/attic", "")
	adoptPut(t, wk, ".zone/spaces/~alice/attic", "")
	h, err := wk.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"attic", "~/alice/attic"} {
		var given []people.SpaceEntry
		if key == "attic" {
			given = entries(t, wk, "alice:owns")
		}
		if err := wk.AdoptSpaceFileOnHost(h, key, "Attic", given); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("%s, its file empty: %v", key, err)
		}
	}
	errMade := wk.AdoptSpaceFileOnHost(h, "garden", "", entries(t, wk, "alice:owns"))
	errPrivate := wk.AdoptSpaceFileOnHost(h, "~/alice/journal", "Journal", nil)
	errHome := wk.AdoptSpaceFileOnHost(h, "~/alice/home", "", nil)
	errBarn := wk.AdoptSpaceFileOnHost(h, "barn", "The barn", entries(t, wk, "alice:owns"))
	if err := wk.AdoptSpaceFileOnHost(h, "main", "", nil); err == nil || !strings.Contains(err.Error(), "no space's folder adopt takes") {
		t.Errorf("the main space's file written by adopt: %v", err)
	}
	if err := wk.AdoptSpaceFileOnHost(h, "a/../b", "", nil); err == nil || !strings.Contains(err.Error(), "no space's folder adopt takes") {
		t.Errorf("a key that is no store's: written: %v", err)
	}
	h.Unlock()
	if !spacesRefusedWith(errMade, refusal.RefusedExists) || !spacesRefusedWith(errPrivate, refusal.RefusedExists) {
		t.Errorf("made %v, private %v; want both refused", errMade, errPrivate)
	}
	if errHome != nil || errBarn != nil {
		t.Errorf("home %v, barn %v", errHome, errBarn)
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
