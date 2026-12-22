//go:build unix

package spaces

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// privateChecksSkips: spacesS3Skips' kinds of entry a page listing
// skips, but a socket in place of the pipe: no file either, and one that
// a read which got past the listing can't hang on (open fails at once),
// so a check taken away fails its test, not the run's timeout.
var privateChecksSkips = map[string]func(t *testing.T, wk *spacesTestWiki, rel string){
	"socket":        privateChecksSocket,
	"locked folder": spacesS3Skips["locked folder"],
}

// privateChecksSocket plants a socket at rel (a page's path) in wk:
// bound where its name is short enough, then moved there.
func privateChecksSocket(t *testing.T, wk *spacesTestWiki, rel string) {
	t.Helper()
	short, err := os.MkdirTemp("", "zs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: filepath.Join(short, "s")}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(short, "s"), p); err != nil {
		t.Fatal(err)
	}
}

// privateChecksEach runs test once for each kind of skipped entry.
func privateChecksEach(t *testing.T, test func(t *testing.T, skip func(t *testing.T, wk *spacesTestWiki, rel string))) {
	for kind, skip := range privateChecksSkips {
		t.Run(kind, func(t *testing.T) { test(t, skip) })
	}
}

// Only me of a name at whose place a folder lies that no space keeps is
// refused as taken, also where its listing skips an entry (a socket named
// as a page, a folder below that can't be listed): nothing in it changed,
// no space's file written. Where alice's folder itself can't be listed what
// lies there can't be told, and the name is taken too.
func TestOnlyMeRefusesAFolderWhosePagesCantAllBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	privateChecksEach(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		day := layouttest.Private("alice", "journal", "day")
		for _, below := range []string{"deep", "aaa"} {
			wk := listNamesWiki(t, map[string]string{layouttest.Own("alice", "x"): "# X\n"})
			adoptPut(t, wk, day+".md", "# Day\n\n[[tasks: list=todo]]\n")
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				spacesMustList(ph, t, wk, "alice", "todo", true)
			})
			skip(t, wk, layouttest.Private("alice", "journal", below, "odd.md"))
			var err error
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				_, err = wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "")
			})
			if !spacesRefusedWith(err, refusal.RefusedExists) || !strings.Contains(err.Error(), layouttest.Private("alice", "journal")) || strings.Contains(err.Error(), wk.Cfg.Data) {
				t.Errorf("%s: %v", below, err)
			}
			if text := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, day+".md")); !strings.Contains(text, "[[tasks: list=todo]]") {
				t.Errorf("%s: the page was re-pointed: %s", below, text)
			}
			if spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "journal")) {
				t.Errorf("%s: the space's file was written", below)
			}
		}
	})
	if !modetest.FolderModeHolds(t) {
		return
	}
	for _, top := range []string{"~/alice"} {
		wk := listNamesWiki(t, map[string]string{layouttest.Own("alice", "journal", "day"): "# Day\n\n[[tasks: list=todo]]\n"})
		dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(top))
		if err := os.Chmod(dir, 0o311); err != nil {
			t.Fatal(err)
		}
		var err error
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err = wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "")
		})
		_ = os.Chmod(dir, 0o755)
		if _, refused := refusal.RefusalOf(err); !refused || strings.Contains(err.Error(), wk.Cfg.Data) {
			t.Errorf("%s not listed: %v", top, err)
		}
		if spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "journal")) {
			t.Errorf("%s not listed: the space's file was written", top)
		}
	}
}

// Only me of journal isn't stopped by another folder of alice's Private
// that can't be listed, nor by one below it, nor by one of its name there:
// only its own place is looked at (privateKeyClaimed).
func TestOnlyMeIsntStoppedByAnotherFolderOfPrivate(t *testing.T) {
	spacesOnDiskOnly(t, "a folder whose mode keeps it from being read")
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	for _, locked := range []string{"aaa", "other", "other/deep"} {
		wk := listNamesWiki(t, map[string]string{layouttest.Own("alice", "journal", "day"): "# Day\n\n[[tasks: list=todo]]\n"})
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			spacesMustList(ph, t, wk, "alice", "todo", true)
		})
		spacesS3Skips["locked folder"](t, wk, layouttest.Own("alice", locked, "odd.md"))
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", ""); err != nil {
				t.Errorf("%s locked: %v", locked, err)
			}
		})
		if !spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "journal")) {
			t.Errorf("%s locked: no space's file", locked)
		}
	}
}
