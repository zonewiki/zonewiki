//go:build unix

package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// How far 0.9.0's adopt had come when it was cut off, each with all before
// it: in its stage; the journal at its switch; the folder moved into the
// archive; its own repository in the folder's place; the key listed; the
// space's file written.
const (
	adopt090Stage = iota
	adopt090Switch
	adopt090Archived
	adopt090Placed
	adopt090Listed
	adopt090File
)

// adopt090Archive: where 0.9.0 put the folder it adopted as key (written out
// here, as archiveOf in package store reads it).
var adopt090Archive = map[string]string{
	"dev":             ".zone/archive/adopted/dev-1790000000",
	"~/alice/journal": ".zone/archive/adopted/~-alice-journal-1790000000",
	"~/alice/home":    ".zone/archive/adopted/~-alice-home-1790000000",
}

// adopt090Move: rel of the wiki at dir moved to the path to.
func adopt090Move(t *testing.T, dir, rel, to string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o700), os.Rename(filepath.Join(dir, rel), to)); err != nil {
		t.Fatal(err)
	}
}

// adopt090There: whether something lies at rel in the wiki at dir.
func adopt090There(t *testing.T, dir, rel string) bool {
	t.Helper()
	_, err := os.Lstat(filepath.Join(dir, rel))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// adopt090CutOff: a wiki whose folder at key, the source's repository, was
// being adopted by 0.9.0, cut off at reached, as it left the disk; file: the
// space's file in .zone/spaces ("": a home, which has none).
func adopt090CutOff(t *testing.T, key, file string, reached int) (dir string, getenv func(string) string, head string) {
	t.Helper()
	dir, getenv, head = adoptPlaceWiki(t)
	const stage = ".zone/adopt/1/repo"
	for _, rel := range []string{key, stage} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := adoptPlaceCopy(adoptFrameSource(dir), filepath.Join(dir, rel)); err != nil {
			t.Fatal(err)
		}
	}
	formatFrameGit(t, filepath.Join(dir, stage), "commit", "-q", "--allow-empty", "-m", "Adopt the space")
	adopted := adoptPlaceHead(t, filepath.Join(dir, stage), "HEAD")
	entries, title := []string{}, ""
	if key == "dev" {
		entries = []string{"alice:owns"}
	}
	if file != "" {
		title = "Notes"
	}
	j := map[string]any{"key": key, "folder": key, "n": 1, "step": "stage", "at": 1790000000, "branch": "main", "head": head, "adopted": adopted,
		"entries": entries, "title": title, "archive": "", "version": 1}
	if reached >= adopt090Switch {
		j["step"], j["archive"] = "switch", adopt090Archive[key]
	}
	if reached >= adopt090Archived {
		adopt090Move(t, dir, key, filepath.Join(dir, adopt090Archive[key]))
	}
	if reached >= adopt090Placed {
		adopt090Move(t, dir, stage, filepath.Join(dir, key))
	}
	if reached >= adopt090Listed {
		j["listed"] = true
		formatFrameWrite(t, dir, ".zone/repos", adoptKindsRead(t, dir, ".zone/repos")+key+"\tadopt\t"+adopted+"\n")
	}
	if reached >= adopt090File && file != "" {
		formatFrameWrite(t, dir, ".zone/spaces/"+file, "members = alice:owns\ntitle = Notes\n")
	}
	b, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	formatFrameWrite(t, dir, ".zone/adopt.json", string(b)+"\n")
	return dir, getenv, head
}

// adopt090ByHand: the steps of "An adopt 0.9.0 left" in
// docs/spec/deployment.md done on the wiki at dir, what they move away put
// into away: what step 4's adopt is given, the folder there first, the
// entries and title as adopt.json says them; nil where the adopt is finished.
func adopt090ByHand(t *testing.T, dir, file, away string) (args []string) {
	t.Helper()
	var j struct {
		Key, Archive, Title string
		Entries             []string
	}
	if err := json.Unmarshal([]byte(adoptKindsRead(t, dir, ".zone/adopt.json")), &j); err != nil {
		t.Fatal(err)
	}
	list := adoptKindsRead(t, dir, ".zone/repos")
	finished := file != "" && adopt090There(t, dir, ".zone/spaces/"+file) ||
		file == "" && strings.Contains(list, j.Key+"\tadopt\t") && adopt090There(t, dir, j.Key) // step 1
	adopt090Move(t, dir, ".zone/adopt.json", filepath.Join(away, "adopt.json"))
	adopt090Move(t, dir, ".zone/adopt", filepath.Join(away, "adopt"))
	if finished {
		return nil
	}
	from := filepath.Join(away, "folder") // step 2
	if j.Archive != "" && adopt090There(t, dir, j.Archive) {
		adopt090Move(t, dir, j.Archive, from)
	} else {
		adopt090Move(t, dir, j.Key, from)
	}
	if adopt090There(t, dir, j.Key) { // step 3
		adopt090Move(t, dir, j.Key, filepath.Join(away, "copy"))
	}
	var kept strings.Builder
	for line := range strings.Lines(list) {
		if !strings.HasPrefix(line, j.Key+"\t") {
			kept.WriteString(line)
		}
	}
	formatFrameWrite(t, dir, ".zone/repos", kept.String())
	args = []string{from, j.Key} // step 4
	for _, e := range j.Entries {
		args = append(args, "+"+e)
	}
	if j.Title != "" {
		args = append(args, "--title", j.Title)
	}
	return args
}

// TestAdopt090CutOffFinishedByHand: wherever 0.9.0 was cut off in an adopt
// of each kind of space, a start refuses and changes nothing; once what the
// spec says is done by hand, the start serves the space whole, and the
// folder of a finished one stays in the archive.
func TestAdopt090CutOffFinishedByHand(t *testing.T) {
	for _, k := range []struct {
		key, file, words string
		finished         int // from here on the adopt is finished
	}{
		{"dev", "dev", "members = alice:owns\ntitle = Notes", adopt090File},
		{"~/alice/journal", "~alice/journal", "title = Notes", adopt090File},
		{"~/alice/home", "", "", adopt090Listed},
	} {
		for reached, name := range []string{"in its stage", "at its switch", "folder archived", "copy in place", "listed", "file written"} {
			t.Run(k.key+" "+name, func(t *testing.T) {
				dir, getenv, head := adopt090CutOff(t, k.key, k.file, reached)
				before := adoptStageSnapshot(t, dir)
				err := wiki.NewWiki().Store.TakeFolder(&store.Config{Data: dir, Caps: storage.Caps{History: true}})
				if err == nil || !strings.Contains(err.Error(), "with Zonewiki 0.9.0") {
					t.Errorf("the start: %v, want refused", err)
				}
				formatFrameSame(t, before, adoptStageSnapshot(t, dir))

				away := filepath.Join(filepath.Dir(dir), "away")
				args := adopt090ByHand(t, dir, k.file, away)
				if (args == nil) != (reached >= k.finished) {
					t.Fatalf("to adopt again: %q", args)
				}
				if args != nil {
					if code, _, errs := adoptFrameRun(getenv, args...); code != 0 {
						t.Fatalf("adopt %q: %d %s", args, code, errs)
					}
				} else if page := adoptKindsRead(t, dir, adopt090Archive[k.key]+"/page.md"); page != "# A page\n" {
					t.Errorf("the archive's page: %q", page)
				}
				wk := adoptPlaceStart(t, dir)
				if !wk.Access.CanSee(access.AsUser("alice"), k.key+"/page") || wk.Access.CanSee(access.AsUser("bob"), k.key+"/page") {
					t.Error("alice alone should see its page")
				}
				if adopt090There(t, dir, ".zone/archive") { // of 0.9.0's, looked at above
					adopt090Move(t, dir, ".zone/archive", filepath.Join(away, "archive"))
				}
				adoptPlaceDone(t, dir, k.key, head, k.file, k.words)
			})
		}
	}
}
