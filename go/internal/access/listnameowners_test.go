package access

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// everMadeRegistry: the registry of the space at folder (dev,
// ~/owner/shed), by hand, with one list of each of names.
func everMadeRegistry(t *testing.T, ac *Access, folder string, names ...string) {
	t.Helper()
	putTestFile(t, ac, folder+"/_tasks/lists.json", `{"lists": [{"name": "`+strings.Join(names, `"}, {"name": "`)+`"}]}`+"\n")
}

// everMadeTake: the settings and the stores as the files on disk are now.
func everMadeTake(t *testing.T, ac *Access) {
	t.Helper()
	ac.TakeSpacesNow()
	if _, err := ac.StartStores(ac.Settings()); err != nil {
		t.Fatal(err)
	}
}

// everMadeShown: whether each of users reads a message naming list as
// written, against want ("A list changed" where it isn't).
func everMadeShown(t *testing.T, ac *Access, when, list string, want bool, users ...Asker) {
	t.Helper()
	msg, as := "Rename #"+list+" to x", MsgListChangedHidden.With().String()
	if want {
		as = msg
	}
	for _, user := range users {
		if got := ac.HideNames(user, msg, nil); got != as {
			t.Errorf("%s: %s reads %q, want %q", when, user.Name, got, as)
		}
	}
}

// everMadePrivate: a wiki of owner and outsider whose made space shed
// Make private ended (its file with more) and made owner's private space
// of the name, with the list attic; owner's diary was always private and
// has the list dreams.
func everMadePrivate(t *testing.T, more string) *Access {
	t.Helper()
	ac, _ := configAccess(t, entriesUser("owner", "")+entriesUser("outsider", ""))
	everMadeRegistry(t, ac, "~/owner/shed", "attic")
	everMadeRegistry(t, ac, "~/owner/diary", "dreams")
	writeSpaceFile(t, ac, "~owner/shed", "title = Shed\n")
	writeSpaceFile(t, ac, "~owner/diary", "title = Diary\n")
	writeSpace(t, ac, "shed", "ended = private\n"+more)
	return ac
}

// everMadeRepos: .zone/repos with a line of each key's first commit.
func everMadeRepos(t *testing.T, ac *Access, first map[string]string) {
	t.Helper()
	text := ""
	for key, sha := range first {
		text += key + "\t" + store.RepoByFormat + "\t" + sha + "\n"
	}
	mustDo(t, os.WriteFile(ac.StatePath(store.ReposListName), []byte(text), 0o600))
}

// A made space whose file is gone is no one's, and its lists' names are
// hidden from everyone, who was in it too, at once and after a start: its
// folder is there, though no store of the wiki's.
func TestASpaceWithoutItsFileKeepsItsListNamesHidden(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	owner, outsider := AsUser("owner"), AsUser("outsider")
	everMadeShown(t, ac, "its file there", "newplan", true, owner)
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "frsh")))
	ac.TakeSpacesNow()
	everMadeShown(t, ac, "its file gone", "newplan", false, owner, outsider)
	everMadeShown(t, ac, "its file gone", "nolist", true, owner, outsider)
	everMadeTake(t, ac)
	everMadeShown(t, ac, "after a start", "newplan", false, owner, outsider)
}

// A space Make private ended keeps its lists' names hidden from all but
// its owner, whose connection without their Private doesn't read them
// either. A list of a space that was always private is hidden only where
// the commit wrote its files, so whoever writes "#dreams" doesn't learn
// that someone has it: held on purpose.
func TestASpaceMadePrivateKeepsItsListNamesHidden(t *testing.T) {
	t.Parallel()
	ac := everMadePrivate(t, "members = owner:owns\n")
	owner, outsider := AsUser("owner"), AsUser("outsider")
	everMadeShown(t, ac, "made private", "attic", true, owner)
	everMadeShown(t, ac, "made private", "attic", false, outsider, Less{NoPrivate: true}.Asker("owner"))
	everMadeShown(t, ac, "always private", "dreams", true, owner, outsider)
	// Today's choice, not a need: a list made after Make private counts too,
	// as telling it from the older ones would take a state of its own.
	everMadeRegistry(t, ac, "~/owner/shed", "attic", "later")
	everMadeShown(t, ac, "a list made since", "later", false, outsider)
	everMadeShown(t, ac, "a list made since", "later", true, owner)
}

// Whose the private space is, where the ended file names no one (its
// user removed) or two: the space whose repository the file names, a
// removed user's too; without one, each private space of the name, its
// user in the settings or not. Its lists' names stay hidden, and no other
// message is.
func TestASpaceMadePrivateIsFoundWithoutItsMember(t *testing.T) {
	const sha, other = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"
	for _, c := range []struct {
		name, file string
		repos      map[string]string
		gone       bool // owner is no user of the wiki
		hidden     bool
	}{
		{"removed, by the repository", "members =\nrepo = " + sha + "\n", map[string]string{"~/owner/shed": sha}, true, true},
		{"added again, by the repository", "members =\nrepo = " + sha + "\n", map[string]string{"~/owner/shed": sha}, false, true},
		{"two owners, by the repository", "members = owner:owns, outsider:owns\nrepo = " + sha + "\n", map[string]string{"~/owner/shed": sha}, false, true},
		{"removed, no repository named", "members =\n", nil, true, true},
		{"removed, its line lost", "members =\nrepo = " + sha + "\n", nil, true, true},
		{"its one owner, its line lost", "members = owner:owns\nrepo = " + sha + "\n", nil, false, true},
		{"another repository of the name", "members = owner:owns\nrepo = " + sha + "\n", map[string]string{"~/owner/shed": other}, false, false},
		{"no one told, as an import leaves it", "members =\n", nil, false, true},
		{"no one told, another repository of the name", "members =\nrepo = " + sha + "\n", map[string]string{"~/owner/shed": other}, false, false},
		{"two owners, no repository named", "members = owner:owns, outsider:owns\n", nil, false, true},
		{"its one owner has no space of the name", "members = outsider:owns\n", nil, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ac := everMadePrivate(t, c.file)
			if c.repos != nil {
				everMadeRepos(t, ac, c.repos)
			}
			if c.gone {
				delete(ac.Settings().Users, "owner")
				everMadeTake(t, ac)
			}
			outsider := AsUser("outsider")
			everMadeShown(t, ac, "the once-made space's", "attic", !c.hidden, outsider)
			everMadeShown(t, ac, "the always private one's", "dreams", true, outsider)
			everMadeShown(t, ac, "no list's", "nolist", true, outsider)
		})
	}
}

// Where a name may be missed, no message with "#" is read, nothing is
// kept, and once it is mended the names are read again.
func TestTheListNamesArentKnownWhereASpaceCantBeTold(t *testing.T) {
	const sha = "1111111111111111111111111111111111111111"
	frsh := func(t *testing.T) *Access { // its file gone: read from its folder
		ac := spaceListsWiki(t)
		mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "frsh")))
		ac.TakeSpacesNow()
		return ac
	}
	intent := func(direction string, from, to storage.StoreKey) func(*testing.T, *Access) func() {
		return func(t *testing.T, ac *Access) func() {
			si, err := ac.WriteSpaceIntent(store.SpaceIntent{User: "owner", Old: from, New: to, Direction: direction, File: json.RawMessage(`{}`)})
			mustDo(t, err)
			everMadeShown(t, ac, "at the start", "nolist", false, AsUser("owner"))
			mustDo(t, ac.StageSpaceIntent(si.ID, store.SpaceStageFiles))
			return func() { mustDo(t, ac.StageSpaceIntent(si.ID, store.SpaceStageRenamed)) }
		}
	}
	unread := func(mode os.FileMode) func(*testing.T, *Access) func() {
		return func(t *testing.T, ac *Access) func() {
			dir := ac.StatePath(people.SpaceFilesDir)
			modetest.Unreadable(t, dir)
			mustDo(t, os.Chmod(dir, mode))
			ac.TakeSpacesNow()
			return func() { mustDo(t, os.Chmod(dir, 0o700)); ac.TakeSpacesNow() }
		}
	}
	shed := func(t *testing.T) *Access { return everMadePrivate(t, "members = owner:owns\n") }
	members := func(text string) func(*testing.T, *Access) func() {
		return func(t *testing.T, ac *Access) func() {
			writeSpaceFile(t, ac, "shed", "ended = private\nmembers = "+text+"\n")
			return func() { writeSpaceFile(t, ac, "shed", "ended = private\nmembers = owner:owns\n") }
		}
	}
	for _, c := range []struct {
		name string
		disk string // why only a disk has it, "" where every store does
		wiki func(t *testing.T) *Access
		harm func(t *testing.T, ac *Access) (mend func())
	}{
		{"an unlisted registry that is none", "", frsh, func(t *testing.T, ac *Access) func() {
			putTestFile(t, ac, "frsh/_tasks/lists.json", "{not a registry")
			return func() { everMadeRegistry(t, ac, "frsh", "newplan") }
		}},
		{"an unlisted registry's folder that can't be searched", "a folder's mode", frsh, func(t *testing.T, ac *Access) func() {
			dir := filepath.Join(ac.Cfg.Data, "frsh", "_tasks")
			modetest.Unreadable(t, dir)
			return func() { mustDo(t, os.Chmod(dir, 0o755)) }
		}},
		{"a broken file beside a private space of its name", "", spaceListsWiki, func(t *testing.T, ac *Access) func() {
			everMadeRegistry(t, ac, "~/owner/barn", "hay")
			writeSpaceFile(t, ac, "barn", "nokey = 1\n")
			return func() { writeSpaceFile(t, ac, "barn", "members = owner:owns\n") }
		}},
		{"an ended file's member that can't be read", "", shed, members("owner:owns, b ad")},
		{"an ended file's one member misspelled", "", shed, members("owner:owned")},
		{"an ended file's one member no owner", "", shed, members("owner:reads")},
		{"an ended file owned by a group", "", shed, members("@team:owns")},
		{"an ended file owned by the admins", "", shed, members("admins:owns")},
		{"a broken file beside a private space and a stray folder", "", shed, func(t *testing.T, ac *Access) func() {
			putTestFile(t, ac, "shed/x.md", "# Stray\n")
			writeSpaceFile(t, ac, "shed", "nokey = 1\n")
			everMadeTake(t, ac)
			return func() { writeSpaceFile(t, ac, "shed", "ended = private\nmembers = owner:owns\n") }
		}},
		{"the spaces' files not listed", "", shed, unread(0)},
		{"the spaces' files not to be looked at", "", shed, unread(0o400)},
		{"the list of the repositories", "a file's place taken", func(t *testing.T) *Access {
			ac := everMadePrivate(t, "members = owner:owns\nrepo = "+sha+"\n")
			everMadeRepos(t, ac, map[string]string{"~/owner/shed": sha})
			return ac
		}, func(t *testing.T, ac *Access) func() {
			mustDo(t, os.WriteFile(ac.StatePath(store.ReposListName), []byte("no line of it\n"), 0o600))
			return func() { everMadeRepos(t, ac, map[string]string{"~/owner/shed": sha}) }
		}},
		{"Make private under way", "", spaceListsWiki, intent(store.SpacePrivate, "frsh", "~/owner/frsh")},
		{"Share… under way", "", spaceListsWiki, intent(store.SpaceShare, "~/owner/frsh", "frsh")},
		{"the open moves unread", "", spaceListsWiki, func(t *testing.T, ac *Access) func() {
			at := ac.StatePath("sequences")
			mustDo(t, os.RemoveAll(filepath.Clean(at)))
			mustDo(t, os.WriteFile(at, nil, 0o600))
			return func() { mustDo(t, os.Remove(at)) }
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.disk != "" {
				accessOnDiskOnly(t, c.disk)
			}
			t.Parallel()
			ac, outsider := c.wiki(t), AsUser("outsider")
			everMadeShown(t, ac, "before", "nolist", true, outsider)
			mend := c.harm(t, ac)
			kept := ac.SpaceLists.Load()
			everMadeShown(t, ac, "not told", "nolist", false, outsider)
			if ac.SpaceLists.Load() != kept {
				t.Error("what couldn't be told was kept")
			}
			mend()
			everMadeShown(t, ac, "mended", "nolist", true, outsider)
		})
	}
}

// A file that can't be read hides only what it may stand for: with no
// folder of the name at the top nor in a user's, there is no registry to
// miss, and messages read as written.
func TestABrokenSpaceFileWithoutAFolderHidesNoMessage(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	writeSpaceFile(t, ac, "barn", "nokey = 1\n")
	everMadeShown(t, ac, "barn's file broken", "nolist", true, AsUser("outsider"))
	everMadeShown(t, ac, "barn's file broken", "newplan", false, AsUser("outsider"))
}

// The names read while the settings changed are read again, and where they
// change each time, not known and not kept.
func TestTheListNamesAreReadAgainWhenTheSettingsChangeMeanwhile(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	kept, reads, changes := ac.SpaceLists.Load(), 0, 1
	ac.Steps = func(at store.Step, _ store.Landing) error {
		if at == stepListNamesRead {
			if reads++; reads <= changes {
				everMadeRegistry(t, ac, "late", "soon")
				writeSpace(t, ac, "late", strings.Repeat("\n", reads)+"members = owner:owns\n")
			}
		}
		return nil
	}
	if names, ok := ac.spaceListNames(); !ok || names["soon"] == nil || reads != 2 {
		t.Errorf("changed once: %v, %v after %d reads", names, ok, reads)
	}
	ac.SpaceLists.Store(kept)
	reads, changes = 0, 9
	if names, ok := ac.spaceListNames(); ok || reads != listNamesTries {
		t.Errorf("changed at each read: %v after %d reads", names, reads)
	}
	if ac.SpaceLists.Load() != kept {
		t.Error("names read under other settings were kept")
	}
}

// The names of a space no store lists are kept while its registry looks
// the same, and read again when it is replaced by hand, at the same size
// and time too.
func TestAnUnlistedSpacesListNamesAreKeptByItsRegistrysStamp(t *testing.T) {
	accessOnDiskOnly(t, "a registry replaced by hand at the same size and time (os.Rename, os.Chtimes)")
	t.Parallel()
	ac := spaceListsWiki(t)
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "frsh")))
	ac.TakeSpacesNow()
	if names, ok := ac.spaceListNames(); !ok || names["newplan"] == nil {
		t.Fatalf("the names read: %v, %v", names, ok)
	}
	kept := ac.SpaceLists.Load()
	if _, ok := ac.spaceListNames(); !ok || ac.SpaceLists.Load() != kept {
		t.Error("read again while nothing changed")
	}
	reg := filepath.Join(ac.Cfg.Data, "frsh", "_tasks", "lists.json")
	was, err := os.Stat(reg)
	mustDo(t, err)
	text, err := os.ReadFile(reg)
	mustDo(t, err)
	mustDo(t, os.WriteFile(reg+".new", []byte(strings.Replace(string(text), "newplan", "oldplan", 1)), 0o644))
	mustDo(t, os.Chtimes(reg+".new", was.ModTime(), was.ModTime()))
	mustDo(t, os.Rename(reg+".new", reg))
	if names, ok := ac.spaceListNames(); !ok || names["oldplan"] == nil || names["newplan"] != nil {
		t.Errorf("the names after the registry was replaced: %v, %v", names, ok)
	}
}

// The spaces read by the disk are counted beside the stores' own, each
// owner once.
func TestTheListNamesOwnersAreTheSpacesOnceMade(t *testing.T) {
	t.Parallel()
	ac := everMadePrivate(t, "members = owner:owns\n")
	everMadeRegistry(t, ac, "lone", "lonelist")
	writeSpace(t, ac, "dev", "members = owner:owns\n")
	everMadeRegistry(t, ac, "dev", "plan")
	writeSpaceFile(t, ac, "~owner/dev", "title = Dev\n") // no folder yet: a carry's first list makes it
	everMadeTake(t, ac)
	owners, err := ac.listNameOwners(ac.Settings())
	mustDo(t, err)
	got := map[string]int{}
	for _, o := range owners {
		got[ac.Layout().OwnerFolder(o)]++
	}
	for _, folder := range []string{place.MainSpaceName, "dev", "~/owner/dev", "lone", "~/owner/shed"} {
		if got[folder] != 1 {
			t.Errorf("%s counted %d times", folder, got[folder])
		}
	}
	if len(got) != 5 {
		t.Errorf("the owners: %v", got)
	}
}

// A commit's source that names a list of a space the reader doesn't see
// is hidden whole, as its message is, in the words of a hidden path; one
// that names none reads as written, a URL's "#" part too.
func TestASourceNamingAListOfASpaceUnseenIsHidden(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	v := storage.VersionAt{Store: place.MainSpaceName, ID: "0123456789abcdef0123456789abcdef01234567"}
	for _, c := range []struct {
		who          Asker
		source, want string
	}{
		{AsUser("outsider"), "the tasks of #newplan", "a private page"},
		{AsUser("owner"), "the tasks of #newplan", "the tasks of #newplan"},
		{AsUser("outsider"), "https://host/x#section", "https://host/x#section"},
	} {
		if got := ac.HideSourceNames(c.who, v, c.source); got != c.want {
			t.Errorf("%s, %q: %q, want %q", c.who.Name, c.source, got, c.want)
		}
	}
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "frsh")))
	ac.TakeSpacesNow()
	if got := ac.HideSourceNames(AsUser("owner"), v, "the tasks of #newplan"); got != "a private page" {
		t.Errorf("the space's file gone: %q", got)
	}
}

// The stores read again alone, under the same settings, while the names
// are read: they are read once more, as a space may have come into the
// table between the listings of those with a store and those without.
func TestTheListNamesAreReadAgainWhenTheStoresChangeMeanwhile(t *testing.T) {
	accessOnDiskOnly(t, "a table of the stores, read from the folders")
	t.Parallel()
	ac := spaceListsWiki(t)
	writeSpace(t, ac, "late", "members = owner:owns\n")
	book, reads := ac.Settings().Spaces(), 0
	ac.Steps = func(at store.Step, _ store.Landing) error {
		if at == stepListNamesRead {
			if reads++; reads == 1 {
				everMadeRegistry(t, ac, "late", "soon")
				if _, err := ac.StartStores(ac.Settings()); err != nil {
					t.Error(err)
				}
			}
		}
		return nil
	}
	if names, ok := ac.spaceListNames(); !ok || names["soon"] == nil || reads != 2 || ac.Settings().Spaces() != book {
		t.Errorf("the stores changed: %v, %v after %d reads", names, ok, reads)
	}
}

// Why the names can't be told is said in the log once, with the folder to
// mend, however many messages are read, and again when it comes back.
func TestWhyTheListNamesArentKnownIsLoggedOnce(t *testing.T) {
	ac := spaceListsWiki(t) // no t.Parallel: stderrOf swaps the process's
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "frsh")))
	ac.TakeSpacesNow()
	const said = "which lists the spaces have can't be told"
	for _, when := range []string{"first", "again after it was mended"} {
		putTestFile(t, ac, "frsh/_tasks/lists.json", "[]")
		log := stderrOf(t, func() {
			for range 3 {
				everMadeShown(t, ac, when, "nolist", false, AsUser("owner"), AsUser("outsider"))
			}
		})
		if strings.Count(log, said) != 1 || !strings.Contains(log, "the space in frsh (_tasks/lists.json)") {
			t.Errorf("%s: the log says %q", when, log)
		}
		everMadeRegistry(t, ac, "frsh", "newplan")
		if log := stderrOf(t, func() { everMadeShown(t, ac, when, "nolist", true, AsUser("outsider")) }); strings.Contains(log, said) {
			t.Errorf("%s, mended: the log says %q", when, log)
		}
	}
}

// A list is named in any letter case, with its "#" escaped and by its
// page's address too, in a message and in a source; a longer name, another
// word and another query name none.
func TestAListIsNamedInEveryFormItIsWrittenIn(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	v := storage.VersionAt{Store: place.MainSpaceName, ID: "0123456789abcdef0123456789abcdef01234567"}
	outsider, owner := AsUser("outsider"), AsUser("owner")
	for text, named := range map[string]bool{
		"see #NewPlan": true, "see %23newplan": true, "see &#35;newplan": true, "see &num;NEWPLAN.": true, "%2523newplan": true,
		"see /tasks?list=newplan": true, "https://host/tasks?view=board&list=frsh/newplan": true, "(/tasks?list=frsh%2Fnewplan).": true,
		"/tasks?view=board&amp;list=newplan": true,
		"see [[tasks: list=newplan]]":        true, "see [[Tasks:view=board  LIST=frsh/NewPlan keep=1]]": true, "[[tasks: list=-newplan-]]": true,
		"%5B%5Btasks:%20list=frsh/newplan%5D%5D": true, "[[tasks: list=main/x list=private/shed/newplan]]": true,
		"[[tasks: list=newplans]]": false, "[[tasks: tag=newplan newplan]]": false, "[[task: list=newplan]]": false, "[[Tasks]] list=newplan": false,
		"[[tasks: view=board]] list=newplan": false,
		"see #newplans":                      false, "see %23newplan-2": false, "see newplan": false, "100% newplan & more": false, "see /tasks?list=newplans": false,
		"see /tasks?task=newplan": false, "https://host/x?list=newplan": false, "see #newpl": false,
	} {
		msg, source := text, text
		if named {
			msg, source = MsgListChangedHidden.With().String(), "a private page"
		}
		if got := ac.HideNames(outsider, text, nil); got != msg {
			t.Errorf("message %q: %q", text, got)
		}
		if got := ac.HideSourceNames(outsider, v, text); got != source {
			t.Errorf("source %q: %q", text, got)
		}
		if got := ac.HideNames(owner, text, nil); got != text {
			t.Errorf("message %q to its owner: %q", text, got)
		}
	}
}

// A source cut off at its 200 characters within a list's name is hidden
// as the name is; a shorter one that ends so says another word.
func TestASourceCutOffInAListsNameIsHidden(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	v := storage.VersionAt{Store: place.MainSpaceName, ID: "0123456789abcdef0123456789abcdef01234567"}
	for _, end := range []string{" #newpl", " %23newpl", " /tasks?list=newpl", " [[tasks: list=newpl", " [[tasks: view=board list=newpl"} {
		whole := strings.Repeat("ü", history.SourceMax-len(end)) + end
		if got := ac.HideSourceNames(AsUser("outsider"), v, whole); got != "a private page" {
			t.Errorf("cut off at %q: %q", end, got)
		}
		for who, source := range map[string]string{"owner": whole, "outsider": whole[len("ü"):]} {
			if got := ac.HideSourceNames(AsUser(who), v, source); got != source {
				t.Errorf("%s, %q: %q", who, source, got)
			}
		}
	}
	for _, end := range []string{" #news", " [[tasks: list=newpl]]"} { // no list's start; an embed not cut off
		other := strings.Repeat("x", history.SourceMax-len(end)) + end
		if got := ac.HideSourceNames(AsUser("outsider"), v, other); got != other {
			t.Errorf("the start of no list's name: %q", got)
		}
	}
}

// everMadeStopped: a wiki of owner and outsider whose made space shed
// (its file saying file; "" none) has the list left, with owner's private
// space of the name, where Make private carried attic before it stopped;
// owner's diary was always private and has the list dreams.
func everMadeStopped(t *testing.T, file string) *Access {
	t.Helper()
	ac, _ := configAccess(t, entriesUser("owner", "")+entriesUser("outsider", ""))
	everMadeRegistry(t, ac, "shed", "left")
	everMadeRegistry(t, ac, "~/owner/shed", "attic")
	everMadeRegistry(t, ac, "~/owner/diary", "dreams")
	writeSpaceFile(t, ac, "~owner/shed", "title = Shed\n")
	writeSpaceFile(t, ac, "~owner/diary", "title = Diary\n")
	if file != "" {
		writeSpaceFile(t, ac, "shed", file)
	}
	everMadeTake(t, ac)
	return ac
}

// The lists' names of every private space beside a made one of its name
// are hidden, whoever owns the made space now and whether or not it was
// ended since: they may have been the made space's, carried by a Make
// private that stopped.
func TestAListCarriedOutOfAMadeSpaceKeepsItsNameHidden(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, file string
		change     func(t *testing.T, ac *Access)
		hidden     bool
	}{
		{"its one owner", "members = owner:owns\n", nil, true},
		{"one of its owners", "members = outsider:owns, owner:owns\n", nil, true},
		{"no user owning", "members = @team:owns, owner:reads\n", nil, true},
		{"no member", "members =\n", nil, true},
		{"a member that can't be read", "members = outsider:owns, b ad\n", nil, true},
		{"no file", "", nil, true},
		{"the private space removed, its folder left", "members = owner:owns\n", func(t *testing.T, ac *Access) {
			mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~owner", "shed")))
		}, true},
		{"another's, who only reads", "members = outsider:owns, owner:reads\n", nil, true},
		{"handed on to another alone", "members = outsider:owns\n", nil, true},
		{"ended with End", "ended = yes\nmembers = owner:owns\n", nil, true},
		{"made private, another's now", "ended = private\nmembers = outsider:owns\n", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ac, outsider := everMadeStopped(t, c.file), AsUser("outsider")
			if c.change != nil {
				c.change(t, ac)
				everMadeTake(t, ac)
			}
			everMadeShown(t, ac, "the carried list", "attic", !c.hidden, outsider)
			everMadeShown(t, ac, "the always private space's", "dreams", true, outsider)
			everMadeShown(t, ac, "no list's", "nolist", true, outsider)
			if c.hidden && c.change == nil {
				everMadeShown(t, ac, "the carried list, to its owner", "attic", true, AsUser("owner"))
			}
		})
	}
}

// A private space's folder that is a link is none: a made space of the
// name hides no message for it.
func TestALinkIsNoPrivateSpaceOfAMadeSpacesOwner(t *testing.T) {
	accessOnDiskOnly(t, "a link in the wiki's folder")
	t.Parallel()
	ac := spaceListsWiki(t)
	mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, "~"), 0o755))
	mustDo(t, os.Symlink(t.TempDir(), filepath.Join(ac.Cfg.Data, "~", "owner")))
	everMadeShown(t, ac, "her folder a link", "nolist", true, AsUser("outsider"))
	everMadeShown(t, ac, "her folder a link", "newplan", false, AsUser("outsider"))
}

// A made space called home stands beside no private space: each user's
// home is their personal one, whose lists' names are not hidden for it.
func TestAMadeSpaceCalledHomeHidesNoPersonalList(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	everMadeRegistry(t, ac, "~/owner/home", "chores")
	writeSpace(t, ac, "home", "members = owner:owns\n")
	everMadeRegistry(t, ac, "home", "ours")
	everMadeTake(t, ac)
	everMadeShown(t, ac, "a personal list", "chores", true, AsUser("outsider"))
	everMadeShown(t, ac, "the made space's", "ours", false, AsUser("outsider"))
}

// A list carried between the reads of two registries, whichever way and
// whichever two (a carry writes the target before it takes the list from
// the source), is in the names read all the same.
func TestAListCarriedWhileTheNamesAreReadIsNotMissed(t *testing.T) {
	t.Parallel()
	for _, way := range [][2]string{{"shed", "~/owner/shed"}, {"~/owner/shed", "shed"}} {
		for at, carried := 1, true; carried; at++ {
			ac := everMadeStopped(t, "members = owner:owns\n")
			everMadeRegistry(t, ac, way[0], "todo", "stays")
			everMadeRegistry(t, ac, way[1], "attic")
			reads := 0
			carried = false
			ac.Steps = func(step store.Step, _ store.Landing) error {
				if step == stepListRegistryRead {
					if reads++; reads == at {
						carried = true
						everMadeRegistry(t, ac, way[1], "attic", "todo")
						everMadeRegistry(t, ac, way[0], "stays")
					}
				}
				return nil
			}
			if names, ok := ac.spaceListNames(); !ok || names["todo"] == nil {
				t.Errorf("%s to %s after %d registries: %v, %v", way[0], way[1], at, names, ok)
			}
			if at > 9 {
				t.Fatal("no end of registries read")
			}
		}
	}
}
