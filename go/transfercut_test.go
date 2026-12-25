package main

// An export is one state of all the wiki's repositories, whatever is
// written while they are cloned one after the other (How an export is made
// in docs/spec/deployment.md).

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// cutGit puts a git first on the PATH that runs the shell lines script
// before the real one (git in them is the real one, without the
// environment that names the caller's repository); its folder, for marks.
func cutGit(t *testing.T, script string) (dir string) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	dir = t.TempDir()
	text := "#!/bin/sh\ndir='" + dir + "'\ngit() { env -u GIT_DIR -u GIT_WORK_TREE '" + git + "' -c user.name=T -c user.email=t@example.org \"$@\"; }\n" +
		script + "\nexec '" + git + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return dir
}

// cutWiki: transferSpacesWiki's with alice owning dev and the main space,
// and the page precious in the space in.
func cutWiki(t *testing.T, in string) string {
	t.Helper()
	data := transferSpacesWiki(t, map[string]map[string]string{in: {"precious.md": "# Precious\n"}})
	transferSpacesWrite(t, data, map[string]string{
		people.SpaceFileName("dev"): "title = Dev\nmembers = alice:owns\n", people.SpaceFileName("main"): "members = alice:owns\n"})
	return data
}

// cutRunning: transferRunning's Zonewiki, its repositories set up as the
// start does, which a move between two of them needs.
func cutRunning(t *testing.T, data string) *wiki.Wiki {
	t.Helper()
	running := transferRunning(t, data)
	if err := running.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return running
}

// cutMove: alice's move of the page from to to by a running Zonewiki.
func cutMove(running *wiki.Wiki, from, to string) (err error) {
	running.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		alice := access.AsUser("alice")
		_, _, err = running.Pages.RenamePageOp(ph, alice, from, to, "", "")
		var ask *shared.AskError
		if errors.As(err, &ask) {
			_, _, err = running.Pages.RenamePageOp(ph, alice, from, to, "", ask.Digest())
		}
	})
	return err
}

// cutHolds: the spaces the archive file, imported, has the page precious in.
func cutHolds(t *testing.T, file string) (in []string) {
	t.Helper()
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, file, to); err != nil {
		t.Fatalf("import: %v", err)
	}
	return cutPlaces(to)
}

// cutPlaces: the spaces the wiki in the folder to has the page precious in.
func cutPlaces(to string) (in []string) {
	for _, space := range []string{"dev", "main"} {
		if _, err := os.Stat(filepath.Join(to, space, "precious.md")); err == nil {
			in = append(in, space)
		}
	}
	return in
}

// cutExportAt: an export of the wiki in data, with do run before its nth
// git call; its file, its error and whether it made as many calls.
func cutExportAt(t *testing.T, data string, n int, do func()) (file string, err error, reached bool) {
	t.Helper()
	path := os.Getenv("PATH")
	defer os.Setenv("PATH", path)
	marks := cutGit(t, fmt.Sprintf(`if [ ! -e "$dir/busy" ]; then
 printf x >> "$dir/calls"
 if [ "$(wc -c < "$dir/calls")" -eq %d ]; then
  touch "$dir/busy" "$dir/asked"
  while [ ! -e "$dir/done" ]; do sleep 0.01; done
  rm "$dir/busy"
 fi
fi`, n))
	file = filepath.Join(t.TempDir(), "w.tar.gz")
	ended := make(chan error, 1)
	go func() {
		r, _ := exportOptions([]string{"--output", file}, io.Discard, io.Discard)
		ended <- exportWiki(wiki.NewWiki(), r, transferSpacesEnv(data))
	}()
	for {
		select {
		case err := <-ended:
			return file, err, false
		case <-time.After(5 * time.Millisecond):
		}
		if _, err := os.Stat(filepath.Join(marks, "asked")); err == nil {
			break
		}
	}
	do()
	if err := os.WriteFile(filepath.Join(marks, "done"), nil, 0o666); err != nil {
		t.Error(err)
	}
	return file, <-ended, true
}

// A page moved between two spaces by hand with git while an export is
// made, before any of the export's git calls (between two clones, and in a
// round of comparing), is in the archive in one of the two spaces: never in
// none, never in both. Moved by Zonewiki:
// TestExportsMemberListsAreOfThePagesMoment.
func TestExportHoldsAPageMovedMeanwhileOnce(t *testing.T) {
	for _, way := range []struct{ from, to string }{{"main", "dev"}, {"dev", "main"}} {
		t.Run("git from "+way.from, func(t *testing.T) {
			moved := 0
			for n := 1; ; n++ {
				data := cutWiki(t, way.from)
				cutRunning(t, data)
				file, err, reached := cutExportAt(t, data, n, func() {
					if err := os.Rename(filepath.Join(data, way.from, "precious.md"), filepath.Join(data, way.to, "precious.md")); err != nil {
						t.Error(err)
					}
					for _, space := range []string{way.to, way.from} {
						transferSpacesGit(t, filepath.Join(data, space), "add", "-A")
						transferSpacesGit(t, filepath.Join(data, space), "commit", "-q", "-m", "moved")
					}
				})
				if err != nil {
					t.Fatalf("call %d: %v", n, err)
				}
				if !reached {
					break
				}
				in := cutHolds(t, file)
				if len(in) != 1 {
					t.Errorf("moved before git call %d: the archive has the page in %q", n, in)
				}
				if slices.Contains(in, way.to) {
					moved++
				}
			}
			if moved < 4 { // before each clone, and in a round
				t.Errorf("the archive had the moved page at its new place %d times only", moved)
			}
		})
	}
}

// cutHalve: alice's move of precious from main to dev by running, stopped
// between its two commits as a kill would.
func cutHalve(t *testing.T, running *wiki.Wiki) {
	t.Helper()
	wikitest.AfterSequenceGain(running, func() error { return errors.New("stopped") })
	if err := cutMove(running, "main/precious", "dev/precious"); err == nil {
		t.Error("the move isn't stopped")
	}
}

// A move stopped between its two commits, before the export or before any
// of its git calls up to the last comparing, makes it refuse, saying what
// finishes the move; once a start did, the export goes on.
func TestExportRefusesAMoveHalfMade(t *testing.T) {
	refused := func(when string, err error) {
		t.Helper()
		if err == nil || !strings.HasPrefix(err.Error(), "A move of pages or tasks between spaces isn't finished (.zone/sequences/") ||
			!strings.Contains(err.Error(), "Start Zonewiki once") {
			t.Errorf("%s: %v", when, err)
		}
	}
	data := cutWiki(t, "main")
	running := cutRunning(t, data)
	cutHalve(t, running)
	_, err := transferClosedExport(t, data)
	refused("before the export", err)
	if err := running.Store.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in := cutHolds(t, transferSpacesExport(t, data)); !slices.Equal(in, []string{"dev"}) {
		t.Errorf("finished: the page in %q", in)
	}
	n, passed := 1, 0
	for ; ; n++ {
		data := cutWiki(t, "main")
		running := cutRunning(t, data)
		file, err, reached := cutExportAt(t, data, n, func() { cutHalve(t, running) })
		if !reached {
			break
		}
		if err != nil {
			refused(fmt.Sprintf("before git call %d", n), err)
			continue
		}
		passed++ // begun once dev was compared: the archive is from before it
		if in := cutHolds(t, file); !slices.Equal(in, []string{"main"}) {
			t.Errorf("before git call %d: exported with the page in %q", n, in)
		}
	}
	// The calls after the last comparing (what isn't in the copies) export.
	if refusals := n - 1 - passed; refusals < 11 || passed == 0 {
		t.Errorf("%d git calls, refused at %d, exported at %d", n-1, refusals, passed)
	}
}

// Changes across spaces whose record can't be read, or that no start
// finishes, make the export refuse too, saying so; a folder without a
// record (nothing landed yet) doesn't.
func TestExportRefusesAChangeAcrossSpacesUntold(t *testing.T) {
	data := cutWiki(t, "main")
	dir := filepath.Join(data, ".zone", "sequences")
	const part, intent = "00000000000000aa/part-1.json", "00000000000000aa/intent.json"
	for _, tc := range []struct{ rel, text, want string }{
		{part, `{"store": "dev", "user": "alice", "email": "", "message": "m", "quiet": false, "writes": [{"rel": "dev/x.md", "text": null, "durable": false, "mayFail": false}], "expect": [], "also": []}`, ""},
		{intent, `{"format": 1, "id": "00000000000000aa", "kind": "move", "user": "alice", "at": "", "pairs": [], "parts": [{"store": "dev", "before": "", "state": "left", "version": ""}]}`, "won't finish it by itself"},
		{intent, `{"format": 1, "kind": "move"}`, "can't be read, so whether a move of pages is finished can't be told"},
	} {
		transferSpacesWrite(t, dir, map[string]string{tc.rel: tc.text})
		if _, err := transferClosedExport(t, data); tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v, want %q", tc.text, err, tc.want)
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	running := cutRunning(t, data)
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := noMoveOpen(running); err == nil || !strings.Contains(err.Error(), "can't be told") {
		t.Errorf("the records can't be listed: %v", err)
	}
}

// A wiki written in without a pause, a history made anew and a repository
// without a commit are refused: the copy is never said to be whole.
func TestExportRefusesACutItCantMake(t *testing.T) {
	const looked = `case "$*" in rev-parse*HEAD^{commit}*) if [ "$(pwd -P)" = "$(cat "$dir/dev")" ]; then ` // the export asks dev's last commit
	for name, tc := range map[string]struct{ do, want string }{
		"written in all the time": {`git commit -q --allow-empty -m more`, "The wiki kept changing while the copy was made"},
		"a history made anew":     {`git commit -q --amend -m anew`, "dev: its history was made anew"},
		"its commits gone":        {`git update-ref -d HEAD`, "dev: its last commit can't be read"},
	} {
		t.Run(name, func(t *testing.T) {
			data := cutWiki(t, "main")
			dir := cutGit(t, looked+tc.do+"; fi;; esac")
			dev, err := filepath.EvalSymlinks(filepath.Join(data, "dev"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "dev"), []byte(dev), 0o666); err != nil {
				t.Fatal(err)
			}
			if _, err := transferClosedExport(t, data); err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("the export: %v, want %q", err, tc.want)
			}
		})
	}
	data := cutWiki(t, "main")
	transferSpacesGit(t, filepath.Join(data, "dev"), "update-ref", "-d", "HEAD")
	if _, err := transferClosedExport(t, data); err == nil || !strings.Contains(err.Error(), "dev: its last commit can't be read") {
		t.Errorf("without a commit from the start: %v", err)
	}
}
