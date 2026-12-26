package main

// An export's member lists are of the moment its pages are of (How an
// export is made in docs/spec/deployment.md).

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"zonewiki/internal/people"
)

// Bob is never in dev while the page precious is there: he is put in once
// it was moved out, or taken off before it is moved in. An export made
// meanwhile, whichever of its git calls it falls before, never says he is,
// nor does it keep the file of a space it copied in a round before; and it
// has the page in exactly one of the two spaces.
func TestExportsMemberListsAreOfThePagesMoment(t *testing.T) {
	const bobIn, bobOut = "title = Dev\nmembers = alice:owns, bob:writes\n", "title = Dev\nmembers = alice:owns\n"
	for _, way := range []struct {
		name, from, to, before, after string
		putIn                         bool
	}{
		{"put in after the page moved out", "dev", "main", bobOut, bobIn, true},
		{"taken off before the page moved in", "main", "dev", bobIn, bobOut, false},
	} {
		t.Run(way.name, func(t *testing.T) {
			data := cutWiki(t, way.from)
			transferSpacesWrite(t, data, map[string]string{
				".zone/config":              "[user alice]\npassword = " + people.HashPassword("a") + "\n\n[user bob]\npassword = " + people.HashPassword("b") + "\n",
				people.SpaceFileName("dev"): way.before})
			cutRunning(t, data)                   // before the calls are counted, as each trial does
			var moved, with, without atomic.Int32 // the archives with the page at its new place; with bob in dev's list, and without
			cutAtEachCall(t, data, func(t *testing.T, c cutTrial) {
				running := cutRunning(t, c.data)
				file, err := c.export(t, func() {
					list := func() { transferSpacesWrite(t, c.data, map[string]string{people.SpaceFileName("dev"): way.after}) }
					if !way.putIn {
						list()
					}
					if err := cutMove(running, way.from+"/precious", way.to+"/precious"); err != nil {
						t.Errorf("the move: %v", err)
					}
					if way.putIn {
						list()
					}
				})
				if err != nil {
					t.Fatal(err)
				}
				to := filepath.Join(t.TempDir(), "w")
				if err := transferSpacesImport(t, file, to); err != nil {
					t.Fatalf("import: %v", err)
				}
				b, err := os.ReadFile(filepath.Join(to, filepath.FromSlash(people.SpaceFileName("dev"))))
				if err != nil {
					t.Fatal(err)
				}
				in := cutPlaces(to)
				if len(in) != 1 {
					t.Errorf("the archive has the page in %q", in)
				}
				if slices.Contains(in, way.to) {
					moved.Add(1)
				}
				if !strings.Contains(string(b), "bob") {
					without.Add(1)
					return
				}
				with.Add(1)
				if slices.Contains(in, "dev") {
					t.Error("the archive has the page in dev and bob in it")
				}
			})
			if with.Load() == 0 || without.Load() == 0 { // from before the change, and from after it
				t.Errorf("dev's list had bob in %d archives, and not in %d", with.Load(), without.Load())
			}
			if n := moved.Load(); n < 4 { // before each clone, and in a round
				t.Errorf("the archive had the moved page at its new place %d times only", n)
			}
		})
	}
}

// The settings copied in a round hold nothing of the round before: a
// space's file that went meanwhile isn't in the copy.
func TestExportsSettingsAreOfOneRound(t *testing.T) {
	data := cutWiki(t, "main")
	transferSpacesWrite(t, data, map[string]string{people.SpaceFileName("empty"): "title = E\n"})
	wk := cutRunning(t, data)
	r := &exportRun{clone: t.TempDir()}
	for _, there := range []bool{true, false} {
		if err := r.copySettings(wk); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(r.clone, filepath.FromSlash(people.SpaceFileName("empty")))); (err == nil) != there {
			t.Errorf("the file in the copy: %v; want there: %v", err, there)
		}
		if there {
			if err := os.Remove(filepath.Join(data, filepath.FromSlash(people.SpaceFileName("empty")))); err != nil {
				t.Fatal(err)
			}
		}
	}
}
