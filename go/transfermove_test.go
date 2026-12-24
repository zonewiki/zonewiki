package main

// An import cut off while it moves the wiki into place is started over by
// the next one, from wherever it stopped, and what somebody wrote beside
// it stays (How an import is made in docs/spec/deployment.md).

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wikiarchive"
)

// movePrepared: an import of the archive file into the new folder data,
// done up to its move: the wiki whole in its stage, the settings lock's
// file in the folder.
func movePrepared(t *testing.T, file, data string) (*importRun, *wiki.Wiki) {
	t.Helper()
	wk := wiki.NewWiki()
	r, _, err := importOptions([]string{file}, nil, io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.openWiki(wk, transferSpacesEnv(data)); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, step := range []func() error{func() error { return r.makeStage(wk) }, r.makeUnpacked, func() error { return r.unpack(f) },
		r.archiveFormat, r.readSettings, r.checkRepoOwners, r.fetchHistory, r.writeState} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	h, err := wk.Store.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	h.Unlock()
	return r, wk
}

// moveWholeArchive: an archive of an older wiki, kept whole in one
// repository at its top.
func moveWholeArchive(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	transferSpacesWrite(t, dir, map[string]string{store.OldFormatFileName: "3\n", "home.md": "# Home\n", "notes/a.md": "# A\n"})
	transferSpacesGit(t, dir, "init", "-q", "-b", "main")
	transferSpacesGit(t, dir, "add", "-A")
	transferSpacesGit(t, dir, "commit", "-q", "-m", "first")
	file := filepath.Join(t.TempDir(), "w.tar.gz")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := wikiarchive.Write(f, dir, []string{""}, 3, false); err != nil {
		t.Fatal(err)
	}
	return file
}

// moveRefused: the next import of file refuses the folder data, naming
// what somebody wrote at name, which stays with all beside it; then name
// is removed.
func moveRefused(t *testing.T, when, file, data, name string) {
	t.Helper()
	before := folderNames(t, data)
	err := transferSpacesImport(t, file, data)
	if err == nil || name != "~" && !strings.Contains(err.Error(), "isn't empty (it holds "+name+")") { // a ~ without .zone/format is refused before
		t.Errorf("%s, %s written beside: %v", when, name, err)
	}
	if b, err := os.ReadFile(filepath.Join(data, name, "mine.md")); err != nil || string(b) != "mine" || !slices.Equal(folderNames(t, data), before) {
		t.Errorf("%s: %s after the refusal: %q, %v; the folder holds %q, was %q", when, name, b, err, folderNames(t, data), before)
	}
	if err := os.RemoveAll(filepath.Join(data, name)); err != nil {
		t.Fatal(err)
	}
}

// Killed after any step of its move, the stage's removal too, an import is
// started over by the next, which brings the whole wiki; before that, what
// somebody wrote beside it, at a name of its own or at one the move hadn't
// got to, makes the next refuse, and stays. Once the stage is gone the wiki
// is whole.
func TestImportStartsOverFromEveryStopOfItsMove(t *testing.T) {
	for kind, file := range map[string]string{"spaces": transferSpacesExport(t, transferClosedWiki(t)), "whole": moveWholeArchive(t)} {
		t.Run(kind, func(t *testing.T) {
			for n := 0; ; n++ {
				data := filepath.Join(t.TempDir(), "w")
				r, wk := movePrepared(t, file, data)
				names, err := r.toMove()
				if err != nil {
					t.Fatal(err)
				}
				if err := r.beginMove(data, names); err != nil {
					t.Fatal(err)
				}
				steps := r.moveSteps(data, names)
				// The stage's emptying stopped inside: its .zone gone, then its wiki.
				at := len(names)
				steps = slices.Insert(steps, at, func() error { return os.RemoveAll(filepath.Join(r.wiki, ".zone")) }, func() error { return os.RemoveAll(r.wiki) })
				if n > len(steps) {
					break
				}
				for _, step := range steps[:n] {
					if err := step(); err != nil {
						t.Fatal(err)
					}
				}
				when := fmt.Sprintf("stopped after step %d of %d (%q)", n, len(steps), names)
				if n >= len(steps)-1 { // the stage is out of its place
					if left := wk.Store.UnfinishedImport(); left != nil {
						t.Errorf("%s: %v", when, left)
					}
					continue
				}
				transferSpacesWrite(t, data, map[string]string{"precious/mine.md": "mine"})
				moveRefused(t, when, file, data, "precious")
				if last := names[len(names)-1]; n < len(names) && kind == "spaces" { // the stage still holds it
					transferSpacesWrite(t, data, map[string]string{last + "/mine.md": "mine"})
					moveRefused(t, when, file, data, last)
				}
				if err := transferSpacesImport(t, file, data); err != nil {
					t.Errorf("%s: %v", when, err)
					continue
				}
				for _, name := range names {
					if _, err := os.Stat(filepath.Join(data, filepath.FromSlash(name))); err != nil {
						t.Errorf("%s: not whole: %v", when, err)
					}
				}
				if _, err := os.Stat(filepath.Join(data, store.ImportDirName)); err == nil {
					t.Errorf("%s: the stage is left", when)
				}
			}
		})
	}
}

// Killed while it starts over, after any of its removals, an import is
// started over again.
func TestImportStartsOverFromAStopOfStartingOver(t *testing.T) {
	for kind, file := range map[string]string{"spaces": transferSpacesExport(t, transferClosedWiki(t)), "whole": moveWholeArchive(t)} {
		for _, all := range []bool{false, true} { // the move stopped before its last name, or after it
			for k := 0; ; k++ {
				data := filepath.Join(t.TempDir(), "w")
				r, _ := movePrepared(t, file, data)
				names, err := r.toMove()
				if err != nil {
					t.Fatal(err)
				}
				if err := r.beginMove(data, names); err != nil {
					t.Fatal(err)
				}
				n := len(names)
				if !all {
					n--
				}
				for _, step := range r.moveSteps(data, names)[:n] {
					if err := step(); err != nil {
						t.Fatal(err)
					}
				}
				others, _, err := writtenBeside(data)
				if err != nil {
					t.Fatal(err)
				}
				gone := append(slices.Clone(others[max(0, len(others)-k):]), store.ImportDirName+"/"+moveListName, store.ImportDirName+"/"+wikiarchive.Top)
				gone = gone[:min(k, len(gone))]
				if k > len(others)+2 {
					break
				}
				for _, name := range gone {
					if err := os.RemoveAll(filepath.Join(data, filepath.FromSlash(name))); err != nil {
						t.Fatal(err)
					}
				}
				if err := transferSpacesImport(t, file, data); err != nil {
					t.Errorf("%s, all moved: %v, %q removed: %v", kind, all, gone, err)
				}
			}
		}
	}
}

// With its list gone, or one that can't be read, nothing beside the stage
// is taken for the import's: the next refuses, and all stays.
func TestImportWithoutItsListRemovesNothing(t *testing.T) {
	file := transferSpacesExport(t, transferSpacesWiki(t, nil))
	for what, spoil := range map[string]func(list string) error{
		"gone":  os.Remove,
		"empty": func(list string) error { return os.WriteFile(list, nil, 0o600) },
		"cut off": func(list string) error {
			return os.WriteFile(list, []byte(`[".zone/config", "main", "de`), 0o600)
		},
		"a folder": func(list string) error {
			if err := os.Remove(list); err != nil {
				return err
			}
			return os.Mkdir(list, 0o700)
		},
	} {
		data := filepath.Join(t.TempDir(), "w")
		r, _ := movePrepared(t, file, data)
		names, err := r.toMove()
		if err != nil {
			t.Fatal(err)
		}
		if err := r.beginMove(data, names); err != nil {
			t.Fatal(err)
		}
		for _, step := range r.moveSteps(data, names)[:len(names)] {
			if err := step(); err != nil {
				t.Fatal(err)
			}
		}
		if err := spoil(filepath.Join(r.stage, moveListName)); err != nil {
			t.Fatal(err)
		}
		if err := transferSpacesImport(t, file, data); err == nil || !strings.Contains(err.Error(), "isn't empty (it holds .zone/config") {
			t.Errorf("the list %s: %v", what, err)
		}
		for _, name := range names {
			if _, err := os.Stat(filepath.Join(data, filepath.FromSlash(name))); err != nil {
				t.Errorf("the list %s: %v", what, err)
			}
		}
	}
}

// Stopped (^C, a kill) before the move began, the import moves nothing,
// whether the stop's cleanup runs or is still to come: the folder is left
// without a wiki or a stage. Stopped once it has begun, the cleanup keeps
// the stage, from which the next import starts over.
func TestImportStoppedBesideItsMove(t *testing.T) {
	file := transferSpacesExport(t, transferSpacesWiki(t, nil))
	for _, cleaning := range []bool{false, true} {
		data := filepath.Join(t.TempDir(), "w")
		r, wk := movePrepared(t, file, data)
		ctx, cancel := context.WithCancel(t.Context())
		r.stop = &transferStop{ctx: ctx}
		if cleaning { // the stop's cleanup holds this to its exit
			r.stop.running.Lock()
		}
		cancel()
		ended := make(chan error, 1)
		go func() { ended <- r.moveIntoPlace(wk) }() // waits for the exit, which never comes here
		select {
		case err := <-ended:
			t.Errorf("cleaning up %v: the move went on: %v", cleaning, err)
		case <-time.After(200 * time.Millisecond):
		}
		r.giveUp()
		if names := folderNames(t, data); !slices.Equal(names, []string{".zone"}) || !slices.Equal(folderNames(t, filepath.Join(data, ".zone")), []string{store.StateIgnoreName, "config.lock"}) {
			t.Errorf("cleaning up %v: the folder holds %q", cleaning, names)
		}
	}

	data := filepath.Join(t.TempDir(), "w")
	r, _ := movePrepared(t, file, data)
	names, err := r.toMove()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.beginMove(data, names); err != nil {
		t.Fatal(err)
	}
	r.giveUp()
	if err := r.moveSteps(data, names)[0](); err != nil {
		t.Errorf("the stage went under the move: %v", err)
	}
	if err := transferSpacesImport(t, file, data); err != nil {
		t.Errorf("started over: %v", err)
	}
}

// What somebody wrote at a name the move hasn't got to, once it was seen
// that nothing lies beside the stage, is not replaced: the move stops
// there, and the next import refuses, naming it and what to do.
func TestImportsMoveReplacesNothing(t *testing.T) {
	file := moveWholeArchive(t)
	data := filepath.Join(t.TempDir(), "w")
	r, _ := movePrepared(t, file, data)
	names, err := r.toMove()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.beginMove(data, names); err != nil {
		t.Fatal(err)
	}
	transferSpacesWrite(t, data, map[string]string{"home.md": "mine"})
	var stopped error
	for _, step := range r.moveSteps(data, names) {
		if stopped = step(); stopped != nil {
			break
		}
	}
	if b, err := os.ReadFile(filepath.Join(data, "home.md")); stopped == nil || !strings.Contains(stopped.Error(), "home.md") || err != nil || string(b) != "mine" {
		t.Fatalf("the move: %v; home.md: %q, %v", stopped, b, err)
	}
	if err := transferSpacesImport(t, file, data); err == nil || !strings.Contains(err.Error(), "isn't empty (it holds home.md)") ||
		!strings.Contains(err.Error(), "Move that away, then run the import again") {
		t.Errorf("the next import: %v", err)
	}
	if err := os.Remove(filepath.Join(data, "home.md")); err != nil {
		t.Fatal(err)
	}
	if err := transferSpacesImport(t, file, data); err != nil {
		t.Errorf("moved away: %v", err)
	}
}
