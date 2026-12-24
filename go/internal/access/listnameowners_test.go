package access

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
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
	storetest.StartStores(t, ac.Store, ac.Settings())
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

// everMadePrivate: a wiki of owner, outsider and the admin boss whose made
// space shed is closed for good (its file with more) and has the list
// left; owner has a private space of the name, with the list attic, and
// another, diary, with the list dreams.
func everMadePrivate(t *testing.T, more string) *Access {
	t.Helper()
	ac, _ := configAccess(t, storetest.EntriesUser("owner", "")+storetest.EntriesUser("outsider", "")+storetest.EntriesUser("boss", "role = admin\n"))
	everMadeRegistry(t, ac, "shed", "left")
	everMadeRegistry(t, ac, "~/owner/shed", "attic")
	everMadeRegistry(t, ac, "~/owner/diary", "dreams")
	writeSpaceFile(t, ac, "~owner/shed", "title = Shed\n")
	writeSpaceFile(t, ac, "~owner/diary", "title = Diary\n")
	writeSpace(t, ac, "shed", "ended = private\n"+more)
	return ac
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

// A made space's lists' names stay hidden from everyone who doesn't see
// its tasks, however it was closed and whoever has a private space of its
// name: closed, closed for good, its file gone or broken.
func TestAClosedSpaceKeepsItsListNamesHiddenOnSQLiteToo(t *testing.T) {
	for _, c := range []struct{ name, file string }{
		{"closed for good", "ended = private\nmembers = owner:owns\n"},
		{"closed for good, of no one", "ended = private\nmembers =\n"},
		{"closed", "ended = yes\nmembers = owner:owns\n"},
		{"broken", "nokey = 1\n"},
		{"its file gone", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ac := everMadePrivate(t, "members = owner:owns\n")
			if c.file == "" {
				mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "shed")))
			} else {
				writeSpaceFile(t, ac, "shed", c.file)
			}
			everMadeTake(t, ac)
			everMadeShown(t, ac, c.name, "left", false, everMadeOthers()...)
			everMadeShown(t, ac, c.name, "left", false, AsUser("owner"))
			everMadeShown(t, ac, c.name, "nolist", true, everMadeOthers()...)
		})
	}
}

// The spaces' files listed but not to be looked at: the made spaces are
// told by their folders, so their lists' names stay hidden, while a
// message that names none reads as written.
func TestSpaceFilesNotToBeLookedAtKeepListNamesHiddenOnSQLiteToo(t *testing.T) {
	t.Parallel()
	ac := everMadePrivate(t, "members = owner:owns\n")
	dir := ac.StatePath(people.SpaceFilesDir)
	modetest.Unreadable(t, dir)
	mustDo(t, os.Chmod(dir, 0o400))
	ac.TakeSpacesNow()
	everMadeShown(t, ac, "not to be looked at", "left", false, append(everMadeOthers(), AsUser("owner"))...)
	everMadeShown(t, ac, "not to be looked at", "nolist", true, everMadeOthers()...)
}

// everMadeOthers: who sees nothing of owner's private spaces: a user, an
// admin, a visitor, no one, owner's connection without Private.
func everMadeOthers() []Asker {
	return []Asker{AsUser("outsider"), AsUser("boss"), AsUser(store.Visitor), {}, Less{NoPrivate: true}.Asker("owner")}
}

// A private space's list name hides no message by itself, that of a
// private space with a made one's name neither: the one accepted
// loosening, as nothing carries a made space's lists there any more. A
// name someone writes reads as written, as that of any private space's
// list, so nobody learns by writing one that it is a list's. What its
// lists hold stays its user's: no one else sees the list, nor the past of
// its registry, nor reads of a commit that wrote it.
func TestAPrivateSpacesListNameHidesNoMessageOnSQLiteToo(t *testing.T) {
	for _, file := range []string{"ended = private\nmembers = owner:owns\n", "members = owner:owns\n", "members = outsider:owns\n", "ended = yes\nmembers = owner:owns\n"} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			ac := everMadePrivate(t, "members = owner:owns\n")
			writeSpace(t, ac, "shed", file)
			for _, list := range []string{"attic", "dreams"} {
				everMadeShown(t, ac, "a private space's", list, true, append(everMadeOthers(), AsUser("owner"))...)
			}
			const registry = "~/owner/shed/_tasks/lists.json"
			for _, user := range everMadeOthers() {
				if ac.CanSeeInHistory(user, registry) || ac.CanSeeList(user, tasksyntax.ListInfo{Owner: taskmodel.PrivateSpaceOwner("owner", "shed"), Name: "attic"}) {
					t.Errorf("%q sees the private list or its past", user.Name)
				}
				if got := ac.HideNames(user, "Rename #attic to x", []string{registry}); strings.Contains(got, "attic") {
					t.Errorf("%q reads of a commit that wrote it: %q", user.Name, got)
				}
			}
		})
	}
}

// Where a name may be missed, no message with "#" is read, nothing is
// kept, and once it is mended the names are read again.
func TestTheListNamesArentKnownWhereASpaceCantBeTold(t *testing.T) {
	frsh := func(t *testing.T) *Access { // its file gone: read from its folder
		ac := spaceListsWiki(t)
		mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "frsh")))
		ac.TakeSpacesNow()
		return ac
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
	away := func(t *testing.T, ac *Access) func() {
		dir, disk := ac.StatePath(people.SpaceFilesDir), filepath.Join(t.TempDir(), "disk")
		mustDo(t, os.Rename(dir, disk+".off"))
		mustDo(t, os.Symlink(disk, dir))
		ac.TakeSpacesNow()
		return func() { mustDo(t, os.Rename(disk+".off", disk)); ac.TakeSpacesNow() }
	}
	unlisted := func(folder string) func(*testing.T, *Access) func() { // searched still, so what is in it opens
		return func(t *testing.T, ac *Access) func() {
			dir := filepath.Join(ac.Cfg.Data, folder)
			modetest.Unreadable(t, dir)
			mustDo(t, os.Chmod(dir, 0o300))
			return func() { mustDo(t, os.Chmod(dir, 0o755)) }
		}
	}
	shed := func(t *testing.T) *Access { return everMadePrivate(t, "members = owner:owns\n") }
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
		{"the spaces' files not listed", "", shed, unread(0)},
		{"the spaces' files on a disk not mounted", "", shed, away},
		{"the wiki's top not listed", "a folder's mode", spaceListsWiki, unlisted("")},
		{"the wiki's top not listed, in a database", "", spaceListsWiki, func(t *testing.T, ac *Access) func() {
			if !storetest.KeptWhole() {
				t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
			}
			putTestFile(t, ac, "frsh/0.md", "# 0\n") // before frsh's registry, whose own row stays whole
			seenStoresDamage(t, ac, "frsh/0.md")
			if spaces, err := ac.madeSpaces(); err == nil {
				t.Errorf("the made spaces listed: %v", spaces)
			}
			return func() { seenStoresStamp(t, ac, "frsh/0.md", "1") }
		}},
		{"a tombstone's names unreadable", "", spaceListsWiki, tombstoneHarmed("ended = erased\nlists = a,,b\n")},
		{"a tombstone no space's file, its names there", "", spaceListsWiki, tombstoneHarmed("ended = erased\nlists = a\nnokey = 1\n")},
		{"a tombstone emptied", "", spaceListsWiki, tombstoneHarmed("")},
		{"a tombstone that is a folder", "", spaceListsWiki, func(t *testing.T, ac *Access) func() {
			at := ac.StatePath(people.SpaceFilesDir, "gone")
			mustDo(t, os.Mkdir(at, 0o700))
			ac.TakeSpacesNow()
			return func() { mustDo(t, os.Remove(at)); ac.TakeSpacesNow() }
		}},
		{"a deletion for good at its start", "", spaceListsWiki, func(t *testing.T, ac *Access) func() {
			si, err := ac.WriteSpaceIntent(store.SpaceIntent{User: "owner", Key: "~/owner/unwritten", Direction: store.SpaceErase, Erase: &store.SpaceErased{Owner: "owner"}})
			mustDo(t, err)
			return func() {
				mustDo(t, ac.EraseSpaceStore(si.ID))
				mustDo(t, ac.StageSpaceIntent(si.ID, store.SpaceStageGone))
			}
		}},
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

// A user's folder that can't be listed hides no message: whose lists'
// names count is the made spaces' alone.
func TestAnUnlistedUsersFolderHidesNoMessage(t *testing.T) {
	accessOnDiskOnly(t, "a folder's mode")
	t.Parallel()
	ac := everMadePrivate(t, "members = owner:owns\n")
	dir := filepath.Join(ac.Cfg.Data, "~", "owner")
	modetest.Unreadable(t, dir)
	mustDo(t, os.Chmod(dir, 0o300)) // searched still, so what is in it opens
	everMadeShown(t, ac, "unlisted", "nolist", true, everMadeOthers()...)
	everMadeShown(t, ac, "unlisted", "left", false, everMadeOthers()...)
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
func TestTheListNamesOwnersAreTheMadeSpaces(t *testing.T) {
	t.Parallel()
	ac := everMadePrivate(t, "members = owner:owns\n")
	everMadeRegistry(t, ac, "lone", "lonelist")
	writeSpace(t, ac, "dev", "members = owner:owns\n")
	everMadeRegistry(t, ac, "dev", "plan")
	writeSpaceFile(t, ac, "~owner/dev", "title = Dev\n")
	everMadeTake(t, ac)
	owners, _, err := ac.listNameOwners(ac.Settings())
	mustDo(t, err)
	got := map[string]int{}
	for _, o := range owners {
		got[place.OwnerFolder(o)]++
	}
	for _, folder := range []string{place.MainSpaceName, "dev", "lone", "shed"} {
		if got[folder] != 1 {
			t.Errorf("%s counted %d times", folder, got[folder])
		}
	}
	if len(got) != 4 {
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
	storetest.Unmade(t, ac.Store, "late") // the read's own scan finds its folder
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
	ac := spaceListsWiki(t) // no t.Parallel: plaintest.StderrOf swaps the process's
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "frsh")))
	ac.TakeSpacesNow()
	const said = "which lists the spaces have can't be told"
	for _, when := range []string{"first", "again after it was mended"} {
		putTestFile(t, ac, "frsh/_tasks/lists.json", "[]")
		log := plaintest.StderrOf(t, func() {
			for range 3 {
				everMadeShown(t, ac, when, "nolist", false, AsUser("owner"), AsUser("outsider"))
			}
		})
		if strings.Count(log, said) != 1 || !strings.Contains(log, "the space in frsh (_tasks/lists.json)") {
			t.Errorf("%s: the log says %q", when, log)
		}
		everMadeRegistry(t, ac, "frsh", "newplan")
		if log := plaintest.StderrOf(t, func() { everMadeShown(t, ac, when, "nolist", true, AsUser("outsider")) }); strings.Contains(log, said) {
			t.Errorf("%s, mended: the log says %q", when, log)
		}
	}
}

// The log says why a registry can't be read, not that the task storage is
// unavailable for now, which is what a write's user is told: a folder that
// is a link, of a space with a file, or a file that is no registry.
func TestTheLogSaysWhyARegistryCantBeRead(t *testing.T) {
	for _, c := range []struct {
		name, disk string
		harm       func(t *testing.T, ac *Access)
		want       string
	}{
		{"a link", "a link in the wiki's folder", func(t *testing.T, ac *Access) {
			dir := filepath.Join(ac.Cfg.Data, "shed")
			mustDo(t, os.Rename(dir, filepath.Join(t.TempDir(), "aside")))
			mustDo(t, os.Symlink(t.TempDir(), dir))
		}, "is a link"},
		{"no registry", "", func(t *testing.T, ac *Access) { putTestFile(t, ac, "shed/_tasks/lists.json", "[]") }, "isn't a list registry"},
		{"no registry in a folder no store lists", "", func(t *testing.T, ac *Access) { putTestFile(t, ac, "lone/_tasks/lists.json", "[]") }, "isn't a list registry"},
	} {
		t.Run(c.name, func(t *testing.T) { // no t.Parallel: plaintest.StderrOf swaps the process's
			if c.disk != "" {
				accessOnDiskOnly(t, c.disk)
			}
			ac := everMadePrivate(t, "members = owner:owns\n")
			c.harm(t, ac)
			log := plaintest.StderrOf(t, func() { everMadeShown(t, ac, "not told", "nolist", false, AsUser("owner"), AsUser("outsider")) })
			if strings.Count(log, "can't be told") != 1 || !strings.Contains(log, c.want) || strings.Contains(log, "please retry") {
				t.Errorf("the log says %q", log)
			}
		})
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
		"/tasks?list=+newplan":               true, "/tasks?list=%20newplan": true, "/tasks?list=frsh/newplan+": true, "/tasks?list=%23+NewPlan&view=board": true,
		"/tasks?view=board&amp;list=%20newplan": true, "/tasks?list=-newplan-": true, "/tasks?list=100%&list=+newplan": true, "/tasks?list=+newplan%": true,
		"/tasks?list=new+plan": false, "/tasks?list=+newplans": false, "/tasks?list=newplan+b": false, "/tasks?tag=+newplan": false,
		"/tasks?list=newplan+#top": true, "[x](/tasks?list=newplan+)": true, "/tasks?list=newplan-.": true, "see #newplan-, too": true, "see #newplan--b": false,
		"/tasks?list=newplan&eth=1": true, "/tasks?l%69st=%20newplan": true, "/tasks?list": false,
		"see [[tasks: list=newplan]]": true, "see [[Tasks:view=board  LIST=frsh/NewPlan keep=1]]": true, "[[tasks: list=-newplan-]]": true,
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
	for _, end := range []string{" #newpl", " %23newpl", " /tasks?list=newpl", " /tasks?list=+newpl", " [[tasks: list=newpl", " [[tasks: view=board list=newpl",
		" /tasks?list=newpl%", " /tasks?list=newpl%6", " /tasks?list=newpl%C3", " /tasks?list=newpl%C3%A"} {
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

// A made space called home hides its own lists' names, not those of a
// user's home, their personal space.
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
	for _, way := range [][2]string{{"shed", "dev"}, {"dev", "shed"}} {
		for at, carried := 1, true; carried; at++ {
			ac := everMadePrivate(t, "")
			writeSpace(t, ac, "dev", "members = owner:owns\n")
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

// What the message or the Source of a commit names of a space its reader
// isn't in is hidden, in either store: a page's path (hideStoreWords), a
// list (NamesListUnseen), a list's name a Source's length cut off; the
// space's owner reads all of it as written.
func TestAMessageAndASourceNameNoUnseenSpaceOnSQLiteToo(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	v := storage.VersionAt{Store: place.MainSpaceName, ID: "0123456789abcdef0123456789abcdef01234567"}
	cut := strings.Repeat("x", history.SourceMax-len(" #newpl")) + " #newpl"
	message := func(who Asker, text string) string { return ac.HideCommitNames(who, v, text, nil) }
	source := func(who Asker, text string) string { return ac.HideSourceNames(who, v, text) }
	for _, c := range []struct {
		what       string
		read       func(Asker, string) string
		text, want string
	}{
		{"message", message, "Edit frsh/plan", "Edit a group's page"},
		{"message", message, "Rename #newplan to x", MsgListChangedHidden.With().String()},
		{"source", source, "see frsh/plan", "see a group's page"},
		{"source", source, "the tasks of #newplan", "a private page"},
		{"source", source, cut, "a private page"},
	} {
		if got := c.read(AsUser("outsider"), c.text); got != c.want {
			t.Errorf("%s %q to an outsider: %q, want %q", c.what, c.text, got, c.want)
		}
		if got := c.read(AsUser("owner"), c.text); got != c.text {
			t.Errorf("%s %q to the owner: %q", c.what, c.text, got)
		}
	}
}

// A version that says a list came to the space frsh, whose registry holds
// it, tells frsh's owner so; the same version as a merge (two parents)
// tells no one, in either store: one that keeps every space's registry
// could hold such a merge.
func TestAMergeSaysNoListCameOnSQLiteToo(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	storetest.GitOn(t, ac.Store)
	frsh := taskmodel.SpaceOwner("frsh")
	msg := commitwords.ListMovedTo.Say("hiring", tasksyntax.PlaceWords(frsh).String())
	text := `{"lists": [{"name": "newplan"}, {"name": "hiring"}]}` + "\n"
	accessLandTexts(t, ac, "owner", msg, map[string]*string{"frsh/_tasks/lists.json": &text})
	at := movedHeadAt(t, ac, "frsh")
	h, err := ac.HistoryIn(at.Store)
	if err != nil {
		t.Fatal(err)
	}
	c, err := h.Change(context.Background(), at.ID)
	if err != nil {
		t.Fatal(err)
	}
	came := func() bool {
		return ac.listCameToSeen(context.Background(), h, AsUser("owner"), c, msg, []string{"hiring"})
	}
	if !came() {
		t.Fatalf("the list came to frsh: not told its owner (%+v)", c)
	}
	c.Parents = []storage.Version{"a", "b"}
	if came() {
		t.Error("a merge says the list came")
	}
}
