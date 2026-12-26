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
	"sync/atomic"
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
	if dir, err = filepath.EvalSymlinks(t.TempDir()); err != nil { // as a git run in it is told its folder
		t.Fatal(err)
	}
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

// cutBeside: how many trials of cutAtEachCall run side by side.
const cutBeside = 8

// cutTrial: one export of cutAtEachCall, in a folder of its own.
type cutTrial struct {
	at   string // the folder: the wiki, the archive and the marks of the export's git calls
	data string // its copy of the wiki
	call string // the export's git call before which the wiki changes: "in 3", the third run in at, or "out 1", the first run elsewhere; "": none
}

// cutAtEachCall: trial run once for each git call an export of the wiki in
// data makes, each on a copy of it; how many calls that is. The git on the
// PATH is put there once: it tells the trials apart by the folder it runs
// in, so they run side by side; but for a call run in none of them (git
// version), whose trial (named in the file alone) runs by itself.
func cutAtEachCall(t *testing.T, data string, trial func(t *testing.T, c cutTrial)) (calls int) {
	t.Helper()
	root := cutGit(t, `rel=${PWD#"$dir/"}
if [ "$rel" != "$PWD" ]; then kind=in at=$dir/${rel%%/*}; else kind=out at=$(cat "$dir/alone" 2>/dev/null); fi
if [ -n "$at" ] && [ -e "$at/call" ] && [ ! -e "$at/busy" ]; then
 echo $kind >> "$at/made"
 if [ "$kind $(grep -c "^$kind\$" "$at/made")" = "$(cat "$at/call")" ]; then
  touch "$at/busy" "$at/asked"
  while [ -e "$at/call" ] && [ ! -e "$at/done" ]; do sleep 0.01; done
  rm "$at/busy"
 fi
fi`)
	alone := filepath.Join(root, "alone")
	run := func(t *testing.T, name, call string, trial func(t *testing.T, c cutTrial)) {
		c := cutTrial{at: filepath.Join(root, name), data: filepath.Join(root, name, "wiki"), call: call}
		if err := os.CopyFS(c.data, os.DirFS(data)); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(call, "in ") {
			if err := os.WriteFile(alone, []byte(c.at), 0o666); err != nil {
				t.Fatal(err)
			}
			defer os.Remove(alone)
		}
		trial(t, c)
	}
	var made []string
	run(t, "unchanged", "", func(t *testing.T, c cutTrial) {
		if _, err := c.export(t, nil); err != nil {
			t.Fatalf("nothing changed: %v", err)
		}
		b, err := os.ReadFile(filepath.Join(c.at, "made"))
		if err != nil {
			t.Fatal(err)
		}
		made = strings.Fields(string(b))
	})
	t.Run("before git call", func(t *testing.T) {
		free, nth := make(chan struct{}, cutBeside), map[string]int{}
		for i, kind := range made {
			nth[kind]++
			call := fmt.Sprintf("%s %d", kind, nth[kind])
			t.Run(fmt.Sprintf("%d, %s", i+1, call), func(t *testing.T) {
				if kind == "in" {
					t.Parallel() // begins once the trials alone are done
					free <- struct{}{}
					defer func() { <-free }()
				}
				run(t, fmt.Sprint(i+1), call, trial)
			})
		}
	})
	return len(made)
}

// export: an export of the trial's wiki, with do run before its git call
// c.call; its file and its error.
func (c cutTrial) export(t *testing.T, do func()) (file string, err error) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(c.at, "call"), []byte(c.call), 0o666); err != nil {
		t.Fatal(err)
	}
	file = filepath.Join(c.at, "w.tar.gz")
	ended := make(chan error, 1)
	go func() {
		r, _ := exportOptions([]string{"--output", file}, io.Discard, io.Discard)
		ended <- exportWiki(wiki.NewWiki(), r, transferSpacesEnv(c.data))
	}()
	if c.call == "" {
		return file, <-ended
	}
	for {
		select {
		case err := <-ended:
			t.Fatalf("the export ended before its git call %s: %v", c.call, err)
		case <-time.After(5 * time.Millisecond):
		}
		if _, err := os.Stat(filepath.Join(c.at, "asked")); err == nil {
			break
		}
	}
	do()
	if err := os.WriteFile(filepath.Join(c.at, "done"), nil, 0o666); err != nil {
		t.Error(err)
	}
	return file, <-ended
}

// A page moved between two spaces by hand with git while an export is
// made, before any of the export's git calls (between two clones, and in a
// round of comparing), is in the archive in one of the two spaces: never in
// none, never in both. Moved by Zonewiki:
// TestExportsMemberListsAreOfThePagesMoment.
func TestExportHoldsAPageMovedMeanwhileOnce(t *testing.T) {
	for _, way := range []struct{ from, to string }{{"main", "dev"}, {"dev", "main"}} {
		t.Run("git from "+way.from, func(t *testing.T) {
			data := cutWiki(t, way.from)
			cutRunning(t, data)
			var moved atomic.Int32
			cutAtEachCall(t, data, func(t *testing.T, c cutTrial) {
				file, err := c.export(t, func() {
					if err := os.Rename(filepath.Join(c.data, way.from, "precious.md"), filepath.Join(c.data, way.to, "precious.md")); err != nil {
						t.Error(err)
					}
					for _, space := range []string{way.to, way.from} {
						transferSpacesGit(t, filepath.Join(c.data, space), "add", "-A")
						transferSpacesGit(t, filepath.Join(c.data, space), "commit", "-q", "-m", "moved")
					}
				})
				if err != nil {
					t.Fatal(err)
				}
				in := cutHolds(t, file)
				if len(in) != 1 {
					t.Errorf("the archive has the page in %q", in)
				}
				if slices.Contains(in, way.to) {
					moved.Add(1)
				}
			})
			if n := moved.Load(); n < 4 { // before each clone, and in a round
				t.Errorf("the archive had the moved page at its new place %d times only", n)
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

// cutRefused: err is the export's refusal over a move stopped halfway,
// saying what finishes it.
func cutRefused(t *testing.T, err error) {
	t.Helper()
	if err == nil || !strings.HasPrefix(err.Error(), "A move of pages or tasks between spaces isn't finished (.zone/sequences/") ||
		!strings.Contains(err.Error(), "Start Zonewiki once") {
		t.Errorf("the export: %v", err)
	}
}

// A move stopped between its two commits before the export makes it
// refuse, saying what finishes the move; once a start did, the export goes on.
func TestExportRefusesAMoveHalfMade(t *testing.T) {
	t.Parallel() // the refusal takes the seconds a move is waited for
	data := cutWiki(t, "main")
	running := cutRunning(t, data)
	cutHalve(t, running)
	_, err := transferClosedExport(t, data)
	cutRefused(t, err)
	if err := running.Store.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in := cutHolds(t, transferSpacesExport(t, data)); !slices.Equal(in, []string{"dev"}) {
		t.Errorf("finished: the page in %q", in)
	}
}

// The same of a move stopped before any of the export's git calls up to
// the last comparing.
func TestExportRefusesAMoveHalvedMeanwhile(t *testing.T) {
	var passed atomic.Int32
	data := cutWiki(t, "main")
	cutRunning(t, data) // before the calls are counted, as each trial does
	calls := cutAtEachCall(t, data, func(t *testing.T, c cutTrial) {
		running := cutRunning(t, c.data)
		file, err := c.export(t, func() { cutHalve(t, running) })
		if err != nil {
			cutRefused(t, err)
			return
		}
		passed.Add(1) // begun once dev was compared: the archive is from before it
		if in := cutHolds(t, file); !slices.Equal(in, []string{"main"}) {
			t.Errorf("exported with the page in %q", in)
		}
	})
	// The calls after the last comparing (what isn't in the copies) export.
	if exported := int(passed.Load()); calls-exported < 11 || exported == 0 {
		t.Errorf("%d git calls, refused at %d, exported at %d", calls, calls-exported, exported)
	}
}

// Changes across spaces whose record can't be read, or that no start
// finishes, make the export refuse too, saying so; a folder without a
// record (nothing landed yet) doesn't.
func TestExportRefusesAChangeAcrossSpacesUntold(t *testing.T) {
	t.Parallel() // as TestExportRefusesAMoveHalfMade
	const part = `{"store": "dev", "user": "alice", "email": "", "message": "m", "quiet": false, "writes": [{"rel": "dev/x.md", "text": null, "durable": false, "mayFail": false}], "expect": [], "also": []}`
	for name, tc := range map[string]struct{ intent, want string }{
		"no record": {"", ""},
		"no start finishes it": {`{"format": 1, "id": "00000000000000aa", "kind": "move", "user": "alice", "at": "", "pairs": [], "parts": [{"store": "dev", "before": "", "state": "left", "version": ""}]}`,
			"won't finish it by itself"},
		"not read": {`{"format": 1, "kind": "move"}`, "can't be read, so whether a move of pages is finished can't be told"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data := cutWiki(t, "main")
			files := map[string]string{"part-1.json": part}
			if tc.intent != "" {
				files["intent.json"] = tc.intent
			}
			transferSpacesWrite(t, filepath.Join(data, ".zone", "sequences", "00000000000000aa"), files)
			if _, err := transferClosedExport(t, data); tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("the export: %v, want %q", err, tc.want)
			}
		})
	}
	data := cutWiki(t, "main")
	running := cutRunning(t, data)
	if err := os.WriteFile(filepath.Join(data, ".zone", "sequences"), nil, 0o600); err != nil {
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
