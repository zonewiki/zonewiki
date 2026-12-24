package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/people"
)

// While the spaces' files' folder is a link that leads nowhere the host
// makes no space either, on a folder that is there or not, and adopt
// takes none in: each is told the folder, and not to remove it. With the
// folder back both go on.
func TestTheHostMakesNoSpaceWhileTheSpacesFilesAreAway(t *testing.T) {
	wk, _ := spacesConfig(t, spacesEntriesUser("alice", ""))
	dir := wk.StatePath(people.SpaceFilesDir)
	mustDo(t, os.MkdirAll(dir, 0o700))
	mustDo(t, os.MkdirAll(filepath.Join(wk.Cfg.Data, "barn"), 0o700))
	mustDo(t, errors.Join(os.Rename(dir, dir+"-away"), os.Symlink(filepath.Join(t.TempDir(), "disk"), dir)))
	wk.TakeSpacesNow()
	owns := entries(t, wk, "alice:owns")
	want := msgSpaceFilesUnread.With(spaceFilesPath).String()
	for name, existing := range map[string]bool{"garden": false, "barn": true} {
		if _, err := wk.MakeSpaceOnHost(name, owns, existing); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want refused as %q", name, err, want)
		}
	}
	refused := func(key string, e []people.SpaceEntry) bool {
		_, refusals := wk.AdoptSpaceChecks(key, "", e, false)
		return slices.ContainsFunc(refusals, func(r AdoptRefusal) bool { return r.Text == want })
	}
	if !refused("garden", owns) || !refused("~/alice/journal", nil) {
		t.Error("adopt takes a space in while the spaces' files are away")
	}
	mustDo(t, errors.Join(os.Remove(dir), os.Rename(dir+"-away", dir)))
	wk.TakeSpacesNow()
	if refused("garden", owns) {
		t.Error("adopt refuses with the files back")
	}
	if _, err := wk.MakeSpaceOnHost("garden", owns, false); err != nil {
		t.Errorf("with the files back: %v", err)
	}
}
