package main

// An export's member lists are of the moment its pages are of (How an
// export is made in docs/spec/deployment.md).

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
)

// Bob is never in dev while the page precious is there: he is put in once
// it was moved out, or taken off before it is moved in. An export made
// meanwhile, whichever of its git calls it falls before, never says he is,
// nor does it keep the file of a space it copied in a round before; and it
// has the page in exactly one of the two spaces.
func TestExportsMemberListsAreOfThePagesMoment(t *testing.T) {
	const with, without = "title = Dev\nmembers = alice:owns, bob:writes\n", "title = Dev\nmembers = alice:owns\n"
	for _, way := range []struct{ name, from, to, before, after string }{
		{"put in after the page moved out", "dev", "main", without, with},
		{"taken off before the page moved in", "main", "dev", with, without},
	} {
		t.Run(way.name, func(t *testing.T) {
			var lists []string
			moved := 0
			for n := 1; ; n++ {
				data := cutWiki(t, way.from)
				transferSpacesWrite(t, data, map[string]string{
					".zone/config":              "[user alice]\npassword = " + people.HashPassword("a") + "\n\n[user bob]\npassword = " + people.HashPassword("b") + "\n",
					people.SpaceFileName("dev"): way.before})
				running := cutRunning(t, data)
				file, err, reached := cutExportAt(t, data, n, func() {
					list := func() { transferSpacesWrite(t, data, map[string]string{people.SpaceFileName("dev"): way.after}) }
					if way.after == without {
						list()
					}
					if err := cutMove(running, way.from+"/precious", way.to+"/precious"); err != nil {
						t.Errorf("the move: %v", err)
					}
					if way.after == with {
						list()
					}
				})
				if err != nil {
					t.Fatalf("call %d: %v", n, err)
				}
				if !reached {
					break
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
					t.Errorf("moved before git call %d: the archive has the page in %q", n, in)
				}
				if slices.Contains(in, way.to) {
					moved++
				}
				bob := strings.Contains(string(b), "bob")
				if bob && slices.Contains(in, "dev") {
					t.Errorf("changed before git call %d: the archive has the page in dev and bob in it", n)
				}
				if what := map[bool]string{true: "with bob", false: "without"}[bob]; !slices.Contains(lists, what) {
					lists = append(lists, what)
				}
			}
			if len(lists) != 2 { // from before the change, and from after it
				t.Errorf("the archives had dev's list only %q", lists)
			}
			if moved < 4 { // before each clone, and in a round
				t.Errorf("the archive had the moved page at its new place %d times only", moved)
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
