package spaces

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// A command's change of the settings ends the share links of who lost their
// right by it, under the settings it wrote and with nobody running: given
// back before anyone looks, the right opens no link again. Whatever the
// command's own ZONE_SHARE_LINKS (off here), as a server may have it on. No
// file of links: none is made. One that can't be written: the change stands
// and the error says what is left.
func TestACommandsChangeEndsTheShareLinks(t *testing.T) {
	t.Parallel()
	wk := twinsWiki(t)
	disabled := func(yes bool) error {
		f, err := people.ReadConfigFile(wk.ConfigPath())
		mustDo(t, err)
		SetUserDisabled(f, "ben", yes)
		return wk.SaveConfig(f)
	}
	left := func(when string, want ...string) {
		t.Helper()
		links, err := wk.Shares()
		var by []string
		for _, l := range links {
			by = append(by, l.By)
		}
		if err != nil || !slices.Equal(by, want) {
			t.Errorf("%s: links by %q, %v; want %q", when, by, err, want)
		}
	}
	made := func(user string) {
		t.Helper()
		_, _, err := wk.MakeShare(access.AsUser(user), "barn/x", false, 7)
		mustDo(t, err)
	}
	mustDo(t, disabled(true))
	mustDo(t, disabled(false))
	for _, file := range []string{"share-links", "share-links.lock"} {
		if _, err := os.Lstat(wk.StatePath(file)); !os.IsNotExist(err) {
			t.Errorf("without a link, .zone/%s: %v", file, err)
		}
	}
	made("ben")
	made("root")
	mustDo(t, disabled(true))
	mustDo(t, disabled(false))
	left("disabled and enabled", "root")

	made("ben")
	lock := wk.StatePath("share-links.lock")
	mustDo(t, os.Remove(lock))
	mustDo(t, os.Mkdir(lock, 0o700))
	err := disabled(true)
	var why *fs.PathError
	if !SharesLeft(err) || !errors.As(err, &why) || !strings.Contains(err.Error(), ".zone/share-links") {
		t.Errorf("links that can't be ended: %v", err)
	}
	if s := SettingsOf(spacesFileText(t, wk, wk.ConfigPath())); !s.Users["ben"].Disabled {
		t.Error("the change doesn't stand")
	}
	mustDo(t, os.Remove(lock))
	mustDo(t, disabled(true)) // run again
	left("mended", "root")

	away := wk.ConfigPath() + ".away"
	mustDo(t, os.Rename(wk.ConfigPath(), away))
	unnamed := settingsfile.Empty()
	unnamed.Set("", "base-url", "https://wiki.example.org")
	mustDo(t, wk.SaveConfig(unnamed))
	mustDo(t, os.Rename(away, wk.ConfigPath()))
	left("the settings file away as a command wrote one without a user", "root")
}
