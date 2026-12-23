package access

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// cloneJudgeAccess: spacesWiki on SpaceStores with clone = yes: dev made
// (alice owns, bob writes, frank reads, vera, a viewer, and carol,
// disabled, write), garden ended (alice owns, bob writes), broken a space
// file that can't be read, alice's private space journal with its file;
// the table holds those, main, alice's and bob's own, ghost's (no user)
// and Dev (a key in another case). On git alone: a clone is of a space's
// own repository, and a wiki kept in another store clones nothing
// (TestClonesStoreOtherOpenerNoOne).
func cloneJudgeAccess(t *testing.T) *Access {
	t.Helper()
	accessOnDiskOnly(t, "a clone is of a space's own git repository")
	return cloneSpacesAccess(t)
}

// cloneSpacesAccess: cloneJudgeAccess's wiki, in whichever store.
func cloneSpacesAccess(t *testing.T) *Access {
	t.Helper()
	ac := spacesWiki(t)
	ac.Settings().Clone = true
	writeSpace(t, ac, "dev", "members = alice:owns, bob:writes, frank:reads, vera:writes, carol:writes\n")
	writeSpace(t, ac, "garden", "members = alice:owns, bob:writes\nended = yes\n")
	writeSpace(t, ac, "broken", "title = \"broken\n[\n")
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", "garden", "broken", "Dev",
		"~/alice/home", "~/bob/home", "~/alice/journal", "~/ghost/home", "dev%2Fx", "dev.git"})
	return ac
}

// cloneJudgeCase: an asker, a key, and what the judge answers.
type cloneJudgeCase struct {
	who  string
	user Asker
	key  storage.StoreKey
	want CloneAnswer
}

// cloneJudgeCheck: each case's answer is the one wanted.
func cloneJudgeCheck(t *testing.T, ac *Access, cases []cloneJudgeCase) {
	t.Helper()
	for _, c := range cases {
		if got := ac.clonesStore(c.user, c.key); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s at %q: %+v, want %+v", c.who, c.key, got, c.want)
		}
	}
}

var (
	cloneYes = CloneAnswer{Verdict: Clones}
	cloneNo  = CloneAnswer{}
)

// The judge's table (design-9 section 5): who clones which store and
// who finds it not there, a closed space's owner too, every kind of asker at
// every kind of key.
func TestClonesStoreTable(t *testing.T) {
	ac := cloneJudgeAccess(t)
	alice := AsUser("alice")
	cloneJudgeCheck(t, ac, []cloneJudgeCase{
		{"the owner", alice, "dev", cloneYes},
		{"a member", AsUser("bob"), "dev", cloneYes},
		{"a reader", AsUser("frank"), "dev", cloneYes},
		{"a viewer", AsUser("vera"), "dev", cloneYes},
		{"an admin outside", AsUser("dana"), "dev", cloneNo},
		{"a visitor", AsUser(store.Visitor), "dev", cloneNo},
		{"a disabled member", AsUser("carol"), "dev", cloneNo},
		{"no user", AsUser("stranger"), "main", cloneNo},
		{"Zonewiki itself", Asker{}, "main", cloneNo},
		{"a read token", Asker{Name: "alice", ReadOnly: true}, "dev", cloneYes},
		{"a connection with the space", alice.WithSpaces([]string{"main", "dev"}), "dev", cloneYes},
		{"a connection without it", alice.WithSpaces([]string{"main"}), "dev", cloneNo},
		{"a connection without private", Asker{Name: "alice", NoPrivate: true}, "~/alice/home", cloneNo},
		{"a connection without private, at main", Asker{Name: "alice", NoPrivate: true}, "main", cloneYes},
		{"a visitor at main", AsUser(store.Visitor), "main", cloneNo},
		{"an admin at main", AsUser("dana"), "main", cloneYes},
		{"a viewer at main", AsUser("vera"), "main", cloneYes},
		{"a disabled user at main", AsUser("carol"), "main", cloneNo},
		{"the owner of an ended space", alice, "garden", cloneNo},
		{"a member of an ended space", AsUser("bob"), "garden", cloneNo},
		{"one outside an ended space", AsUser("frank"), "garden", cloneNo},
		{"an admin at an ended space", AsUser("dana"), "garden", cloneNo},
		{"anyone at a broken space file", alice, "broken", cloneNo},
		{"an admin at a broken space file", AsUser("dana"), "broken", cloneNo},
		{"the user, own space", alice, "~/alice/home", cloneYes},
		{"another user's own space", alice, "~/bob/home", cloneNo},
		{"an admin at a user's own space", AsUser("dana"), "~/alice/home", cloneNo},
		{"another user at a private space", AsUser("bob"), "~/alice/journal", cloneNo},
		{"no one's folder", alice, "~/ghost/home", cloneNo},
		{"a key in another case", alice, "Dev", cloneNo},
		{"an escaped slash", alice, "dev%2Fx", cloneNo},
		{"a .git suffix", alice, "dev.git", cloneNo},
		{"a made space before its first write", alice, "ops", cloneNo},
		{"the wiki's folder", alice, "", cloneNo},
		{"a path into a store", alice, "dev/x", cloneNo},
		{"the old layout's folder of a space", alice, "spaces/dev", cloneNo},
	})
	// TODO(6e E1c): the private space's own row, alice cloning
	// ~/alice/journal, on E1c's layouttest.Private; the join fills it in.
	// Its file gone (or broken), the private space is no one's (PlaceOf),
	// so not there, even to its user.
	writeSpace(t, ac, "~alice/journal", "title = \"broken\n[\n")
	cloneJudgeCheck(t, ac, []cloneJudgeCase{{"the user, a broken private space file", alice, "~/alice/journal", cloneNo}})
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice/journal")))
	ac.TakeSpacesNow()
	cloneJudgeCheck(t, ac, []cloneJudgeCase{{"the user, a private space whose file is gone", alice, "~/alice/journal", cloneNo}})
}

// A narrowed main space: who isn't in its list doesn't find main's store,
// an admin outside neither; who is in it clones it.
func TestClonesStoreNarrowedMain(t *testing.T) {
	ac := cloneJudgeAccess(t)
	writeSpace(t, ac, place.MainSpaceFile, "members = alice, frank:owns\n")
	cloneJudgeCheck(t, ac, []cloneJudgeCase{
		{"in the list", AsUser("alice"), "main", cloneYes},
		{"its owner", AsUser("frank"), "main", cloneYes},
		{"outside the list", AsUser("bob"), "main", cloneNo},
		{"an admin outside the list", AsUser("dana"), "main", cloneNo},
	})
}

// Under one store the wiki is no space's store: nothing is cloned, the
// wiki's whole folder ("") least of all.
func TestClonesStoreOneStoreNoOne(t *testing.T) {
	ac := spacesWiki(t)
	ac.Settings().Clone = true
	writeSpace(t, ac, "dev", "members = alice:owns\n")
	keys := []storage.StoreKey{"", "main", "spaces/dev", "spaces/~/alice"}
	// A table that lists the places' folders too, as no one store has:
	// still nothing, as the layout isn't SpaceStores.
	ac.SplitStores(place.OneStore, keys)
	for _, key := range keys {
		for _, user := range []Asker{AsUser("dana"), AsUser("alice")} {
			if got := ac.clonesStore(user, key); !reflect.DeepEqual(got, cloneNo) {
				t.Errorf("one store, %s at %q: %+v", user.Name, key, got)
			}
		}
	}
}

// storePlace reads a store's key as spelled: the place whose store's
// folder it is, never one it only folds to or a path into one, nor the
// wiki's whole folder.
func TestStorePlaceAsSpelled(t *testing.T) {
	ac := cloneSpacesAccess(t)
	for key, want := range map[storage.StoreKey]place.Place{
		"main": place.Everyone(), "dev": ac.PlaceOf("dev/x"), "~/alice/home": ac.PlaceOf("~/alice/home/x"),
		"~/alice/journal": ac.PlaceOf("~/alice/journal/x"), "ops": ac.PlaceOf("ops/x"),
	} {
		if got, ok := ac.storePlace(ac.Settings(), key); !ok || got != want || got.Kind == place.OfNoOne {
			t.Errorf("storePlace(%q) = %+v %v, want %+v", key, got, ok, want)
		}
	}
	for _, key := range []storage.StoreKey{"", "Dev", "MAIN", "dev/x", "main/x", "dev/", "/dev", "dev%2Fx", "dev.git",
		"~/ghost/home", "~/alice", "~/Alice/home", "~/alice/home/journal", "spaces/dev", "_tasks", ".", ".."} {
		if got, ok := ac.storePlace(ac.Settings(), key); ok || got.Kind != place.OfNoOne {
			t.Errorf("storePlace(%q) = %+v %v, want no one's", key, got, ok)
		}
	}
	ac.SplitStores(place.OneStore, nil)
	if got, ok := ac.storePlace(ac.Settings(), ""); ok {
		t.Errorf("one store, the wiki's folder: %+v", got)
	}
}

// A wiki kept in another store (store.OpenerInUse()) clones nothing, its
// keys listed or not. Not parallel: the opener is the process's.
func TestClonesStoreOtherOpenerNoOne(t *testing.T) {
	ac := cloneSpacesAccess(t)
	before := store.OpenerInUse()
	if before != nil { // the suite's own, the SQLite store
		for _, key := range []storage.StoreKey{"", "main", "dev", "garden", "~/alice/home"} {
			if got := ac.clonesStore(AsUser("alice"), key); !reflect.DeepEqual(got, cloneNo) {
				t.Errorf("the store in use, %q: %+v", key, got)
			}
		}
	}
	store.UseStore(&store.Opener{Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		return nil, errors.New("not opened")
	}})
	t.Cleanup(func() { store.UseStore(before) })
	if got := ac.clonesStore(AsUser("alice"), "dev"); !reflect.DeepEqual(got, cloneNo) {
		t.Errorf("another store: %+v", got)
	}
}

// With the setting clone off, the default, no one clones anything, the
// owner of a space and an admin at main neither; off in the settings the
// asker was put under (Asker.Under) or in those in effect is enough.
func TestClonesStoreSettingOff(t *testing.T) {
	ac := cloneJudgeAccess(t)
	on := ac.Settings()
	if got := ac.clonesStore(AsUser("alice"), "dev"); !reflect.DeepEqual(got, cloneYes) {
		t.Errorf("clone on: %+v", got)
	}
	// On in effect, off in the set the asker was put under: not there.
	off := *on
	off.Clone = false
	if got := ac.clonesStore(Asker{Name: "alice", Under: &off}, "dev"); !reflect.DeepEqual(got, cloneNo) {
		t.Errorf("under clone off, in effect on: %+v", got)
	}
	on.Clone = false
	if got := ac.clonesStore(AsUser("dana"), "main"); !reflect.DeepEqual(got, cloneNo) {
		t.Errorf("clone off, an admin at main: %+v", got)
	}
	// The other way round: put under settings with clone on while those in
	// effect have it off, not there either; a host turning clone off stops
	// new clones at once.
	yes := *on
	yes.Clone = true
	if got := ac.clonesStore(Asker{Name: "alice", Under: &yes}, "dev"); !reflect.DeepEqual(got, cloneNo) {
		t.Errorf("under clone on, in effect off: %+v", got)
	}
	// No settings at all (put under none, as before the wiki is named).
	if got := ac.clonesStore(Asker{Name: "alice", Under: (*people.Settings)(nil)}, "dev"); !reflect.DeepEqual(got, cloneNo) {
		t.Errorf("no settings: %+v", got)
	}
}

// A main space file that can't be read, and a spaces' folder that can't
// be listed (a file where the folder was): main's history is no one's to
// clone, its owner's neither, and every made space not there.
func TestClonesStoreUnreadableSpaceFiles(t *testing.T) {
	ac := cloneJudgeAccess(t)
	writeSpace(t, ac, place.MainSpaceFile, "members = alice, frank:owns\n[\n\"")
	for _, who := range []string{"alice", "frank", "bob", "dana"} {
		if got := ac.clonesStore(AsUser(who), "main"); !reflect.DeepEqual(got, cloneNo) {
			t.Errorf("a broken main space file, %s: %+v", who, got)
		}
	}
	writeSpace(t, ac, place.MainSpaceFile, "members = alice, frank:owns\n")
	dir := ac.StatePath(people.SpaceFilesDir)
	mustDo(t, os.Rename(dir, dir+".aside"))
	mustDo(t, os.WriteFile(dir, []byte("not a folder"), 0o600))
	_ = stderrOf(t, ac.TakeSpacesNow)
	for _, c := range []cloneJudgeCase{
		{"outside the narrowed list", AsUser("bob"), "main", cloneNo},
		{"the owner of dev", AsUser("alice"), "dev", cloneNo},
		{"a member of the ended space", AsUser("bob"), "garden", cloneNo},
		{"an admin at dev", AsUser("dana"), "dev", cloneNo},
	} {
		if got := ac.clonesStore(c.user, c.key); !reflect.DeepEqual(got, c.want) {
			t.Errorf("spaces' folder unreadable, %s at %q: %+v", c.who, c.key, got)
		}
	}
}

// A table of stores that holds no space's key (a split wiki whose stores
// weren't read: the wiki's folder alone) gives not there, never every key
// a place has: the table is the store's, not the places'.
func TestClonesStoreUnreadableTableNotThere(t *testing.T) {
	ac := cloneJudgeAccess(t)
	ac.SplitStores(place.SpaceStores, nil)
	for _, key := range []storage.StoreKey{"", "main", "dev", "~/alice/home"} {
		if got := ac.clonesStore(AsUser("alice"), key); !reflect.DeepEqual(got, cloneNo) {
			t.Errorf("no table, %q: %+v", key, got)
		}
	}
	ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main"})
	if got := ac.clonesStore(AsUser("alice"), "dev"); !reflect.DeepEqual(got, cloneNo) {
		t.Errorf("dev not in the table: %+v", got)
	}
	if got := ac.clonesStore(AsUser("alice"), "main"); !reflect.DeepEqual(got, cloneYes) {
		t.Errorf("main in the table: %+v", got)
	}
}

// A store table refused (a start's TakeFolder before its scan) lists
// no store: every key is not there, never read past the refusal.
func TestClonesStoreRefusedTableNotThere(t *testing.T) {
	ac := cloneJudgeAccess(t)
	if got := ac.clonesStore(AsUser("alice"), "main"); !reflect.DeepEqual(got, cloneYes) {
		t.Fatalf("main before the refusal: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(ac.Cfg.Data, store.FormatFileName), []byte(strconv.Itoa(store.ReposFormat)+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := ac.TakeFolder(ac.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.Repositories(); err == nil {
		t.Fatal("the store table isn't refused")
	}
	for _, key := range []storage.StoreKey{"main", "dev"} {
		if got := ac.clonesStore(AsUser("alice"), key); !reflect.DeepEqual(got, cloneNo) {
			t.Errorf("%q with the table refused: %+v", key, got)
		}
	}
}

// The judge reads the place under the settings the asker was put under,
// as every other step: a private space made after the door read them is
// not there yet, never a space the snapshot doesn't know closed; one
// removed since is still there for that request.
func TestClonesStorePlaceUnderTheSnapshot(t *testing.T) {
	accessOnDiskOnly(t, "a clone is of a space's own repository (TestClonesStoreOtherOpenerNoOne)")
	ac := spacesWiki(t)
	ac.Settings().Clone = true
	ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "~/alice/journal"})
	before := *ac.Settings()
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	if got := ac.clonesStore(Asker{Name: "alice", Under: &before}, "~/alice/journal"); !reflect.DeepEqual(got, cloneNo) {
		t.Errorf("a private space the snapshot doesn't have: %+v", got)
	}
	// And the other way: its file gone since, the snapshot that has it
	// judges the whole request, the place too.
	with := *ac.Settings()
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice/journal")))
	ac.TakeSpacesNow()
	if got := ac.clonesStore(Asker{Name: "alice", Under: &with}, "~/alice/journal"); !reflect.DeepEqual(got, cloneYes) {
		t.Errorf("a private space the snapshot has: %+v", got)
	}
}

// cloneStill: user asks still, once the body is read (Clone's again).
func cloneStill(user Asker) func() (Asker, bool) { return func() (Asker, bool) { return user, true } }

// cloneRunRead: a pack request that tells whether it was read.
type cloneRunRead struct{ read bool }

func (r *cloneRunRead) Read([]byte) (int, error) { r.read = true; return 0, io.EOF }

// Clone runs the store only for who the judge says clones: for anyone
// else, the advertisement and the pack alike, the store isn't asked
// (nothing written, no error) and the request isn't read; the answer is
// the judge's. For one who clones, the store ran (bytes or its error).
// Main's task history is read only with an account (9e), so neither
// visitor nor a name with none clones main.
func TestCloneRunsOnlyWhenJudged(t *testing.T) {
	ac := cloneJudgeAccess(t)
	for _, c := range []cloneJudgeCase{
		{"one outside", AsUser("frank"), "garden", cloneNo},
		{"a member of an ended space", AsUser("bob"), "garden", cloneNo},
		{"a disabled member", AsUser("carol"), "dev", cloneNo},
		// 9e's rules of main's task history, through the one call: a
		// visitor, a name with no account and Zonewiki's own "" read
		// none of it, so they clone none of main.
		{"a visitor at main", AsUser(store.Visitor), "main", cloneNo},
		{"a name with no account at main", AsUser("ghost"), "main", cloneNo},
		{"Zonewiki's own at main", AsUser(""), "main", cloneNo},
		{"no store", AsUser("alice"), "nosuch", cloneNo},
		{"a member", AsUser("bob"), "dev", cloneYes},
	} {
		for _, pack := range []bool{false, true} {
			var out bytes.Buffer
			req := &cloneRunRead{}
			var body io.Reader
			if pack {
				body = req
			}
			ans, n, err := ac.Clone(context.Background(), c.user, c.key, body, cloneStill(c.user), &out)
			if !reflect.DeepEqual(ans, c.want) {
				t.Errorf("%s at %q (pack %v): %+v, want %+v", c.who, c.key, pack, ans, c.want)
			}
			ran := n > 0 || err != nil || out.Len() > 0 || req.read
			if ran != (c.want.Verdict == Clones) || pack && req.read != ran {
				t.Errorf("%s at %q (pack %v): store ran %v (n %d, err %v, read %v)", c.who, c.key, pack, ran, n, err, req.read)
			}
		}
	}
}

// cloneUnreadable: a pack request whose reading fails, as a body that
// breaks off does (neither the end nor too long).
type cloneUnreadable struct{}

var errCloneUnreadable = errors.New("the body broke off")

func (cloneUnreadable) Read([]byte) (int, error) { return 0, errCloneUnreadable }

// A member's pack request that can't be read is that error, and the
// store runs on nothing: no byte written.
func TestCloneUnreadablePackRunsNothing(t *testing.T) {
	ac := cloneJudgeAccess(t)
	var out bytes.Buffer
	ans, n, err := ac.Clone(context.Background(), AsUser("bob"), "dev", cloneUnreadable{}, nil, &out)
	if ans.Verdict != Clones || !errors.Is(err, errCloneUnreadable) || n != 0 || out.Len() != 0 {
		t.Errorf("an unreadable pack request: %+v %d %v %q", ans, n, err, out.String())
	}
}

// cloneAwaited: a pack request whose body comes only after change.
type cloneAwaited struct{ change func() }

func (r cloneAwaited) Read([]byte) (int, error) { r.change(); return 0, io.EOF }

// A pack is judged again once its request's body has come: a space closed,
// or its member taken off, while the body was awaited is not there, and
// the store runs on nothing.
func TestCloneIsJudgedAgainOnceItsBodyCame(t *testing.T) {
	for name, c := range map[string]struct {
		file string
		want CloneAnswer
	}{
		"left alone": {"members = alice:owns, bob:writes\n", cloneYes},
		"closed":     {"members = alice:owns, bob:writes\nended = yes\n", cloneNo},
		"taken off":  {"members = alice:owns\n", cloneNo},
	} {
		t.Run(name, func(t *testing.T) {
			ac := cloneJudgeAccess(t)
			bob, came := AsUser("bob"), false
			bob.Since = ac.Settings()
			var out bytes.Buffer
			ans, n, err := ac.Clone(t.Context(), bob, "dev", cloneAwaited{func() { came = true; writeSpace(t, ac, "dev", c.file) }}, cloneStill(bob), &out)
			if !came {
				t.Fatal("the body wasn't read")
			}
			if ans != c.want {
				t.Errorf("%+v, want %+v", ans, c.want)
			}
			if ran := n > 0 || err != nil || out.Len() > 0; ran != (c.want == cloneYes) {
				t.Errorf("the store ran: %v (n %d, err %v)", ran, n, err)
			}
		})
	}
}
