// The doors' probe's wikis (DoorsWikis): one with files in places that
// are no one's and one without, for the tests that ask each door of a
// place who may not see it.

package wikitest

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
)

// DoorsAim: a place of the doors' probe: Rel its
// page (DoorsPage), Folder its folder (its upload _assets/x.png), Addr
// its upload address's space (/uploads/<Addr>/x.png), Word the word only
// its files hold, Leaf the word only its pages hold (its page and its
// draft, beside Word), Task the id of the open task in its list general, titled with its
// word ("" for a place without one; beside it one closed this year
// and one closed in DoorsClosedYear), Draft its page left uncommitted
// (DoorsDraft in its folder; "" for a no one's place).
type DoorsAim struct {
	Rel, Folder, Addr, Word, Leaf, Task, Draft string
}

// DoorsClosedYear: the past year each place has a task closed in.
const DoorsClosedYear = "2025"

// DoorsDraft: the name of each place's page left uncommitted.
const DoorsDraft = "draftling"

// DoorsSpaces: the probe's places that are spaces, by DoorsAims' names.
var DoorsSpaces = []string{"main", "dev", "home", "journal"}

// DoorsNoOnes: the probe's places that are no one's (design-R7 section
// 6), as spelled: a folded case of a store's name, a file at the wiki's
// top, an unclean rel.
var DoorsNoOnes = []string{"Dev", "MAIN", "~/Alice/home", "main.md", "_tasks/tasks.json", "dev/../main", "main/"}

// DoorsNoOnesWord: the word in the files of no one's places alone.
const DoorsNoOnesWord = "wraithlute"

// DoorsPage: the name of each place's page, in no other word.
const DoorsPage = "quillon"

// DoorsGarden: the missing page of the main space every place's page
// links to.
const DoorsGarden = place.MainSpaceName + "/garden"

// DoorsLost: a missing page of DoorsPage's name in the space of each
// place's page, which links to it: what /relink offers the pages of that
// name for.
const DoorsLost = "lost/" + DoorsPage

// DoorsAims: the probe's places by name: main, dev, home (~/alice/home)
// and journal (~/alice/journal, her private space), and DoorsNoOnes's.
func DoorsAims() map[string]DoorsAim {
	aims := map[string]DoorsAim{
		"main":    {Folder: place.MainSpaceName, Addr: "main", Word: "maizeword"},
		"dev":     {Folder: "dev", Addr: "dev", Word: "devword", Task: "d0000000-0000-4000-8000-00000000000d"},
		"home":    {Folder: "~/alice/home", Addr: "~alice", Word: "homeword", Task: "d0000000-0000-4000-8000-00000000000e"},
		"journal": {Folder: "~/alice/journal", Addr: "~alice/journal", Word: "journalword", Task: "d0000000-0000-4000-8000-00000000000f"},
	}
	for _, name := range DoorsNoOnes {
		aims[name] = DoorsAim{Folder: name, Addr: name, Word: DoorsNoOnesWord}
	}
	for name, a := range aims {
		a.Leaf = "leaf" + a.Word
		a.Rel = a.Folder + "/" + DoorsPage // as spelled: dev/../main/quillon, main//quillon
		if doorsTopFile(name) {
			a.Rel = name
		}
		if !slices.Contains(DoorsNoOnes, name) {
			a.Draft = a.Folder + "/" + DoorsDraft
		}
		aims[name] = a
	}
	return aims
}

// DoorsWikis: the probe's wikis, wk on the stores main, dev,
// ~/alice/home and ~/alice/journal, and bare as wk but without the files
// of no one's places, both with git: in each the page DoorsPage and the
// upload _assets/x.png of every place of DoorsAims, holding its word, and
// its list general with its task (DoorsAim.Task), tagged with its word,
// and two closed ones,
// committed, and its draft (DoorsAim.Draft) not (no one's put there after, by hand: no store keeps them); alice in the
// group dev with her private space journal, bob in none. What a door
// answers of a no one's place is held to bare's answer, which can't tell
// what it holds. Skipped without git, or where the wiki is kept in
// another store.
func DoorsWikis(t *testing.T) (wk, bare *wiki.Wiki) {
	t.Helper()
	return doorsWiki(t, true), doorsWiki(t, false)
}

// DoorsWikiHushed: a wiki as DoorsWikis's bare with every place of the
// probe (DoorsSpaces) named as not for sharing, for the asker in sharing
// mode, who is to be told of no page of it. Skipped as DoorsWikis is.
func DoorsWikiHushed(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk, aims := doorsWiki(t, false), DoorsAims()
	folders := []string{}
	for _, name := range DoorsSpaces {
		folders = append(folders, aims[name].Folder+"/")
	}
	wk.Store.Settings().NoshareFolder = folders
	return wk
}

// doorsWiki: DoorsWikis's wiki, with the files of no one's places where
// noOnes.
func doorsWiki(t *testing.T, noOnes bool) *wiki.Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := New(t, nil)
	// alice's private space journal, by its file (as MakePrivateSpaceOp
	// writes it), written before the groups' spaces, whose writing takes
	// up the spaces' files at once: a tool called outside a request (the
	// MCP probe's) reads no later look.
	doorsPut(t, filepath.Join(filepath.Dir(wk.Store.ConfigPath()), people.SpaceFilesDir, "~alice", "journal"), "title = Journal\n")
	WithGroups(t, wk, nil, "alice:dev", "bob")
	OnStores(t, wk, "main", "dev", "~/alice/home", "~/alice/journal")
	aims := DoorsAims()
	for _, byHand := range []bool{false, true} {
		for name, a := range aims {
			if slices.Contains(DoorsNoOnes, name) != byHand || byHand && !noOnes || name == "dev/../main" || name == "main/" {
				continue
			}
			file, text := a.Rel, "# X "+a.Word+" "+a.Leaf+"\n\n"+a.Word+" "+a.Leaf+"\n"
			if path.Ext(file) == "" {
				// links to the missing pages lost/quillon of its space and
				// garden, which /link-new and /relink take from the page
				// they are on
				file, text = file+".md", text+"\n[["+DoorsLost+"]]\n\n[[/"+DoorsGarden+"]]\n"
			}
			doorsPut(t, filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(file)), text)
			if doorsTopFile(name) {
				continue
			}
			doorsPut(t, filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(path.Join(a.Folder, "_assets", "x.png"))), a.Word)
			if !byHand {
				doorsPut(t, filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(path.Join(a.Folder, "_tasks", "lists.json"))),
					`{"lists":[{"name":"general"}]}`)
			}
			if a.Task != "" {
				doorsPut(t, filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(path.Join(a.Folder, "_tasks", "tasks.json"))),
					`[{"id":"`+a.Task+`","title":"X `+a.Word+`","list":"general","tags":["`+a.Word+`"],"created_by":"alice","comments":[{"id":"c0000000","at":"2026-01-01T00:00","by":"alice","text":"Y `+a.Word+`"}]}]`)
				doorsPut(t, filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(path.Join(a.Folder, "_tasks", "closed.json"))),
					`[`+doorsClosed("c"+a.Task[1:], a.Word, wk.Access.TaskFiles.CurrentYear())+`,`+doorsClosed("b"+a.Task[1:], a.Word, DoorsClosedYear)+`]`)
			}
		}
		if byHand {
			doorsDrafts(t, wk, aims)
		} else {
			storetest.GitOn(t, wk.Store)
		}
	}
	return wk
}

// doorsClosed: the task id of the list general, titled with word, closed
// on the first day of year.
func doorsClosed(id, word, year string) string {
	return `{"id":"` + id + `","title":"Z ` + word + `","list":"general","created_by":"alice","done":true,"closed_at":"` + year + `-01-01T00:00:00"}`
}

// doorsDrafts: each place's draft (DoorsAim.Draft) in wk, holding its word.
func doorsDrafts(t *testing.T, wk *wiki.Wiki, aims map[string]DoorsAim) {
	t.Helper()
	for _, a := range aims {
		if a.Draft != "" {
			doorsPut(t, filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(a.Draft+".md")), "# Draft "+a.Word+" "+a.Leaf+"\n")
		}
	}
}

// doorsTopFile: the no one's place of DoorsNoOnes that is a file at the
// wiki's top, its own rel there.
func doorsTopFile(name string) bool { return name == "main.md" || name == "_tasks/tasks.json" }

// doorsPut: text in the file at p, its folders made.
func doorsPut(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// DoorsFiles: every page, upload and task file of the wiki by its path
// to its text, git's and Zonewiki's own aside: what a refused write
// leaves as it was.
func DoorsFiles(t *testing.T, wk *wiki.Wiki) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(wk.Store.Cfg.Data, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && strings.HasPrefix(d.Name(), ".") && p != wk.Store.Cfg.Data { // git's and Zonewiki's own
			return filepath.SkipDir
		}
		if ext := filepath.Ext(p); !d.IsDir() && (ext == ".md" || ext == ".png" || ext == ".json") {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			out[p] = string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
