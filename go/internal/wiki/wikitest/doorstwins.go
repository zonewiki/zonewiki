// The doors' probe on two layouts (DoorsTwins): one wiki on the stores
// of place.SpaceStores and its twin under place.OneStore, the same places
// holding the same files, for the tests that ask each door the same of
// both and hold the answers to each other.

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
	"zonewiki/internal/wiki"
)

// DoorsAim: a place of the doors' probe as one layout keeps it: Rel its
// page (DoorsPage), Folder its folder (its upload _assets/x.png), Addr
// its upload address's space (/uploads/<Addr>/x.png), Word the word only
// its files hold.
type DoorsAim struct {
	Rel, Folder, Addr, Word string
}

// DoorsNoOnes: the probe's places that are no one's under SpaceStores
// (design-R7 section 6), as spelled there: a folded case of a store's
// name, a file at the wiki's top, an unclean rel (DoorsAims has them
// under SpaceStores alone).
var DoorsNoOnes = []string{"Dev", "MAIN", "~/Alice/home", "main.md", "_tasks/tasks.json", "dev/../main", "main/"}

// DoorsNoOnesWord: the word in the files of no one's places alone.
const DoorsNoOnesWord = "wraithlute"

// DoorsPage: the name of each place's page, in no other word.
const DoorsPage = "quillon"

// DoorsAims: the probe's places under l by name: main, dev, home
// (~/alice/home) and journal (~/alice/journal, her private space), and
// under SpaceStores DoorsNoOnes's, each as l keeps it.
func DoorsAims(l place.StoreLayout) map[string]DoorsAim {
	journal, _ := l.PrivateSpaceFolder("alice", "journal")
	aims := map[string]DoorsAim{
		"main":    {Folder: l.MainFolder(), Addr: "main", Word: "maizeword"},
		"dev":     {Folder: l.SpaceFolder("dev"), Addr: "dev", Word: "devword"},
		"home":    {Folder: l.UserFolder("alice"), Addr: "~alice", Word: "homeword"},
		"journal": {Folder: journal, Addr: "~alice/journal", Word: "journalword"},
	}
	for _, name := range DoorsNoOnes {
		if l == place.SpaceStores {
			aims[name] = DoorsAim{Folder: name, Addr: name, Word: DoorsNoOnesWord}
		}
	}
	for name, a := range aims {
		switch {
		case a.Folder == "":
			a.Rel = DoorsPage
		case doorsTopFile(name):
			a.Rel = name
		default:
			a.Rel = a.Folder + "/" + DoorsPage // as spelled: dev/../main/quillon, main//quillon
		}
		aims[name] = a
	}
	return aims
}

// DoorsTwins: the probe's wikis, spaced on the stores main, dev,
// ~/alice/home and ~/alice/journal, twin under OneStore, and bare as
// spaced but without the files of no one's places, all with git: in each
// the page DoorsPage and the upload _assets/x.png of every place of
// DoorsAims, holding its word, committed (no one's put there after, by
// hand: no store keeps them under SpaceStores); alice in the group dev
// with her private space journal, bob in none. A no one's place has no
// twin under OneStore, where its spelling is the main space's or a
// space's: what a door answers of it is held to bare's answer, which
// can't tell what it holds. Skipped without git, or where the wiki is
// kept in another store.
func DoorsTwins(t *testing.T) (spaced, twin, bare *wiki.Wiki) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	return doorsWiki(t, true, true), doorsWiki(t, false, true), doorsWiki(t, true, false)
}

// doorsWiki: DoorsTwins's wiki, on SpaceStores where spaced, with the
// files of no one's places where noOnes.
func doorsWiki(t *testing.T, spaced, noOnes bool) *wiki.Wiki {
	t.Helper()
	wk := New(t, nil)
	WithGroups(t, wk, nil, "alice:dev", "bob")
	// alice's private space journal, by its file (as MakePrivateSpaceOp
	// writes it), taken up at the wiki's next read of its spaces.
	doorsPut(t, filepath.Join(filepath.Dir(wk.Store.ConfigPath()), people.SpaceFilesDir, "~alice", "journal"), "title = Journal\n")
	if spaced {
		OnSpaceStores(t, wk, "main", "dev", "~/alice/home", "~/alice/journal")
	}
	aims := DoorsAims(wk.Store.Layout())
	for _, byHand := range []bool{false, true} {
		for name, a := range aims {
			if slices.Contains(DoorsNoOnes, name) != byHand || byHand && !noOnes || name == "dev/../main" || name == "main/" {
				continue
			}
			file := a.Rel
			if path.Ext(file) == "" {
				file += ".md"
			}
			doorsPut(t, filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(file)), "# X "+a.Word+"\n\n"+a.Word+"\n")
			if doorsTopFile(name) {
				continue
			}
			doorsPut(t, filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(path.Join(a.Folder, "_assets", "x.png"))), a.Word)
		}
		if !byHand {
			wk.Store.Cfg.Caps.History = true
			if err := wk.Store.GitSetup(); err != nil {
				t.Fatal(err)
			}
		}
	}
	return wk
}

// doorsTopFile: the no one's place of DoorsNoOnes that is a file at the
// wiki's top under SpaceStores, its own rel there.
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
