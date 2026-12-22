package access

// The names of the lists of a space deleted for good, kept in its file
// (its tombstone) and hidden from everyone.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// tombstoneHarmed: harm that writes text into the file of the space gone,
// deleted for good, and its mending.
func tombstoneHarmed(text string) func(*testing.T, *Access) func() {
	return func(t *testing.T, ac *Access) func() {
		writeSpaceFile(t, ac, "gone", text)
		return func() { writeSpaceFile(t, ac, "gone", "ended = erased\nlists = a, b\n") }
	}
}

// tombstoneWritten: WriteTombstone of shed under the settings lock.
func tombstoneWritten(t *testing.T, ac *Access, lists ...string) error {
	t.Helper()
	h, err := ac.LockSettings()
	mustDo(t, err)
	defer h.Unlock()
	return ac.WriteTombstone(h, "shed", lists)
}

// tombstoneFile: the text of shed's file.
func tombstoneFile(t *testing.T, ac *Access) string {
	t.Helper()
	b, err := os.ReadFile(ac.StatePath(people.SpaceFilesDir, "shed"))
	mustDo(t, err)
	return string(b)
}

// A made space's lists' names stay hidden through its deletion for good:
// from its registry before, everything hidden while it is under way at its
// start, from its tombstone alone from the stage gone on, after a start
// too; from its owner as from everyone. A name none of its lists had reads
// as written again.
func TestADeletedSpacesListNamesStayHiddenOnSQLiteToo(t *testing.T) {
	t.Parallel()
	ac := everMadePrivate(t, "members = owner:owns\n")
	all := append(everMadeOthers(), AsUser("owner"))
	everMadeShown(t, ac, "before", "left", false, all...)
	accessByHand(t, ac, "shed/_tasks/lists.json", nil)
	mustDo(t, os.RemoveAll(filepath.Join(ac.Cfg.Data, "shed"))) // as if never written in, which a deletion takes without a repository
	si, err := ac.WriteSpaceIntent(store.SpaceIntent{User: "owner", Old: "shed", Direction: store.SpaceErase, Erase: &store.SpaceErased{Lists: []string{"left"}}})
	mustDo(t, err)
	everMadeShown(t, ac, "at the start", "left", false, all...)
	everMadeShown(t, ac, "at the start", "nolist", false, all...)
	mustDo(t, ac.EraseSpaceStore(si.ID))
	mustDo(t, tombstoneWritten(t, ac, si.Erase.Lists...))
	ac.TakeSpacesNow()
	everMadeShown(t, ac, "the tombstone written", "nolist", false, all...)
	mustDo(t, ac.StageSpaceIntent(si.ID, store.SpaceStageGone))
	for _, when := range []string{"gone", "gone, after a start"} {
		everMadeShown(t, ac, when, "left", false, all...)
		everMadeShown(t, ac, when, "nolist", true, all...)
		everMadeTake(t, ac)
	}
	if _, there := ac.Space("shed"); there {
		t.Error("the tombstone is told as a space")
	}
}

// A kept book of names never goes on without a tombstone's names: one that
// comes, changes or goes is read at once, and what doesn't change is kept.
func TestATombstonesNamesAreInTheBooksWord(t *testing.T) {
	t.Parallel()
	ac, outsider := spaceListsWiki(t), AsUser("outsider")
	everMadeShown(t, ac, "no tombstone", "attic", true, outsider)
	writeSpaceFile(t, ac, "gone", "ended = erased\nlists = attic, cellar\n")
	everMadeShown(t, ac, "a tombstone", "attic", false, outsider, AsUser("owner"))
	everMadeShown(t, ac, "a tombstone", "cellar", false, outsider)
	kept := ac.SpaceLists.Load()
	if _, ok := ac.spaceListNames(); !ok || ac.SpaceLists.Load() != kept {
		t.Error("the names were read again, or not kept")
	}
	writeSpaceFile(t, ac, "gone", "ended = erased\nlists = cellar\n")
	everMadeShown(t, ac, "changed", "attic", true, outsider)
	everMadeShown(t, ac, "changed", "cellar", false, outsider)
}

// A living made space's list of a tombstone's name reads as written to who
// sees that list, and to nobody else.
func TestATombstonesNameIsReadByWhoHasSuchAList(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	writeSpaceFile(t, ac, "gone", "ended = erased\nlists = newplan\n")
	everMadeShown(t, ac, "frsh's too", "newplan", true, AsUser("owner"))
	everMadeShown(t, ac, "frsh's too", "newplan", false, AsUser("outsider"))
}

// The tombstone says that the space was deleted, and its lists' names,
// nothing else the file said; written again it is the same, and keeps the
// names it had. A name that can't be kept, or a file that can't be read,
// is refused, the file as it was, and no refusal says a name.
func TestWriteTombstone(t *testing.T) {
	t.Parallel()
	ac := everMadePrivate(t, "# by hand\ntitle = Secret\nmembers = owner:owns\nrepo = abc\nlisted = yes\n")
	for _, c := range []struct {
		lists []string
		want  string
	}{
		{nil, "ended = erased\n"},
		{[]string{"left", "attic"}, "ended = erased\nlists = attic, left\n"},
		{[]string{"left"}, "ended = erased\nlists = attic, left\n"},
	} {
		mustDo(t, tombstoneWritten(t, ac, c.lists...))
		if got := tombstoneFile(t, ac); got != c.want {
			t.Errorf("%q: %q, want %q", c.lists, got, c.want)
		}
	}
	for _, bad := range []string{"a,secret", "", "secret\nended = no", " secret"} {
		was := tombstoneFile(t, ac)
		if err := tombstoneWritten(t, ac, bad); err == nil || strings.Contains(err.Error(), "secret") || tombstoneFile(t, ac) != was {
			t.Errorf("%q: %v, the file %q", bad, err, tombstoneFile(t, ac))
		}
	}
	for _, text := range []string{"ended = erased\nlists = secret,,b\n", "ended = erased\nlists = secret\nnokey = 1\n",
		"ended = erased\nlists = a,\nsecret, b = 1\n"} {
		writeSpaceFile(t, ac, "shed", text)
		if err := tombstoneWritten(t, ac, "left"); err == nil || strings.Contains(err.Error(), "secret") || tombstoneFile(t, ac) != text {
			t.Errorf("%q: %v, now %q", text, err, tombstoneFile(t, ac))
		}
	}
}

// What isn't a regular file at the space's file's name, a link or a folder,
// is refused, and what a link leads to left as it was: the book reads
// neither, so the names would be nowhere.
func TestWriteTombstoneRefusesALinkAndAFolder(t *testing.T) {
	t.Parallel()
	const text = "title = Shed\n"
	at, target := "", filepath.Join(t.TempDir(), "shed")
	for name, put := range map[string]func() error{
		"a link":                    func() error { return os.Symlink(target, at) },
		"a link that leads nowhere": func() error { return os.Symlink(target+"-none", at) },
		"a folder":                  func() error { return os.Mkdir(at, 0o700) },
	} {
		ac := everMadePrivate(t, "")
		at = ac.StatePath(people.SpaceFilesDir, "shed")
		mustDo(t, os.WriteFile(target, []byte(text), 0o600))
		mustDo(t, os.Remove(at))
		mustDo(t, put())
		if err := tombstoneWritten(t, ac, "left"); err == nil || !strings.Contains(err.Error(), ".zone/spaces/shed") || strings.Contains(err.Error(), "left") {
			t.Errorf("%s: %v", name, err)
		}
		if b, err := os.ReadFile(target); err != nil || string(b) != text {
			t.Errorf("%s: what it led to is now %q, %v", name, b, err)
		}
		if fi, err := os.Lstat(at); err != nil || fi.Mode().IsRegular() {
			t.Errorf("%s was replaced: %v", name, err)
		}
	}
}

// Where the file can't be looked at, nothing is written and the error says
// no name.
func TestWriteTombstoneWhereTheFileCantBeLookedAt(t *testing.T) {
	t.Parallel()
	ac := everMadePrivate(t, "")
	was, dir := tombstoneFile(t, ac), ac.StatePath(people.SpaceFilesDir)
	mustDo(t, os.Chmod(dir, 0o600))
	defer func() { _ = os.Chmod(dir, 0o700) }()
	if _, err := os.Lstat(filepath.Join(dir, "shed")); err == nil {
		t.Skip("this user looks at every file")
	}
	if err := tombstoneWritten(t, ac, "left"); err == nil || strings.Contains(err.Error(), "left") {
		t.Errorf("written: %v", err)
	}
	mustDo(t, os.Chmod(dir, 0o700))
	if got := tombstoneFile(t, ac); got != was {
		t.Errorf("the file is now %q", got)
	}
}
