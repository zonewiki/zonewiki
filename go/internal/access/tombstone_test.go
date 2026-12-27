package access

// The file of a space deleted for good (its tombstone), which keeps its
// name taken.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store/storetest"
)

// tombstoneWritten: WriteTombstone of shed under the settings lock.
func tombstoneWritten(t *testing.T, ac *Access) error {
	t.Helper()
	h, err := ac.LockSettings()
	mustDo(t, err)
	defer h.Unlock()
	return ac.WriteTombstone(h, "shed")
}

// tombstoneFile: the text of shed's file.
func tombstoneFile(t *testing.T, ac *Access) string {
	t.Helper()
	b, err := os.ReadFile(ac.StatePath(people.SpaceFilesDir, "shed"))
	mustDo(t, err)
	return string(b)
}

// everMadePrivate: a wiki of owner, outsider and the admin boss whose made
// space shed is closed for good (its file with more).
func everMadePrivate(t *testing.T, more string) *Access {
	t.Helper()
	ac, _ := configAccess(t, storetest.EntriesUser("owner", "")+storetest.EntriesUser("outsider", "")+storetest.EntriesUser("boss", "role = admin\n"))
	writeSpace(t, ac, "shed", "ended = private\n"+more)
	return ac
}

// The tombstone says that the space was deleted, nothing else the file
// said, a list's name 0.10.0 kept there neither; written again it is the
// same. A file that can't be read is refused, as it was.
func TestWriteTombstone(t *testing.T) {
	t.Parallel()
	ac := everMadePrivate(t, "# by hand\ntitle = Secret\nmembers = owner:owns\nrepo = abc\nlisted = yes\n")
	for _, before := range []string{"", "ended = erased\n", "ended = erased\nlists = attic, left\n", "ended = erased\nlists = ,\n"} {
		if before != "" {
			writeSpaceFile(t, ac, "shed", before)
		}
		mustDo(t, tombstoneWritten(t, ac))
		if got := tombstoneFile(t, ac); got != "ended = erased\n" {
			t.Errorf("after %q: %q", before, got)
		}
	}
	for _, text := range []string{"ended = erased\nlists = secret\nnokey = 1\n", "ended = erased\nlists = a,\nsecret, b = 1\n"} {
		writeSpaceFile(t, ac, "shed", text)
		if err := tombstoneWritten(t, ac); err == nil || strings.Contains(err.Error(), "secret") || tombstoneFile(t, ac) != text {
			t.Errorf("%q: %v, now %q", text, err, tombstoneFile(t, ac))
		}
	}
}

// What isn't a regular file at the space's file's name, a link or a folder,
// is refused, and what a link leads to left as it was: the book reads
// neither, so the name would be free.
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
		if err := tombstoneWritten(t, ac); err == nil || !strings.Contains(err.Error(), ".zone/spaces/shed") {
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

// Where the file can't be looked at, nothing is written.
func TestWriteTombstoneWhereTheFileCantBeLookedAt(t *testing.T) {
	t.Parallel()
	ac := everMadePrivate(t, "")
	was, dir := tombstoneFile(t, ac), ac.StatePath(people.SpaceFilesDir)
	mustDo(t, os.Chmod(dir, 0o600))
	defer func() { _ = os.Chmod(dir, 0o700) }()
	if _, err := os.Lstat(filepath.Join(dir, "shed")); err == nil {
		t.Skip("this user looks at every file")
	}
	if err := tombstoneWritten(t, ac); err == nil {
		t.Errorf("written: %v", err)
	}
	mustDo(t, os.Chmod(dir, 0o700))
	if got := tombstoneFile(t, ac); got != was {
		t.Errorf("the file is now %q", got)
	}
}
