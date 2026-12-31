package content

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

const commitAllTask = "d0000000-0000-4000-8000-00000000000e"

// commitAllWiki: alice owns dev, bob writes there and has the private space
// plans, carol is in the main space alone; one page in each and a file of a
// task of dev's lie uncommitted. put writes a file by hand.
func commitAllWiki(t *testing.T) (cn *Content, put func(rel, text string)) {
	t.Helper()
	cn = testContent(t, map[string]string{"main/index": "# M\n", "dev/index": "# D\n", "~/bob/plans/index": "# P\n"})
	accesstest.TakeConfig(t, cn.Access, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("carol", ""))
	accesstest.WriteSpace(t, cn.Access, "main", "members = everyone:writes, admins:owns\n")
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns, bob:writes\n")
	accesstest.WriteSpace(t, cn.Access, "~bob/plans", "title = Plans\n")
	cn.Settings().NoshareTags = map[string]bool{"noshare": true}
	put = func(rel, text string) {
		t.Helper()
		file := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(layouttest.TasksFile("dev"), `[{"id":"`+commitAllTask+`","title":"Prune","list":"general","created_by":"alice"}]`)
	put(layouttest.ListsFile("dev"), `{"lists":[{"name":"general"}]}`)
	storetest.GitOn(t, cn.Store)
	for _, rel := range []string{"main/p.md", "dev/p.md", "~/bob/plans/p.md", layouttest.TaskUpload("dev", commitAllTask, "x.pdf")} {
		put(rel, "# By hand\n")
	}
	return cn, put
}

// Commit all is told every file the user may commit or an error, never the
// files of the spaces that could be read alone; who can't miss one of
// theirs is told as ever.
func TestCommitAllIsToldEverySpaceOrNone(t *testing.T) {
	storeOnDiskOnly(t, "files on disk git hasn't committed")
	t.Parallel()
	upload := layouttest.TaskUpload("dev", commitAllTask, "x.pdf")
	bobs, carols := []string{upload, "dev/p.md", "main/p.md", "~/bob/plans/p.md"}, []string{"main/p.md"}
	// link: the entry name of the spaces' files is a link leading nowhere.
	link := func(name string) func(*testing.T, *Content, func(rel, text string)) {
		return func(t *testing.T, cn *Content, _ func(rel, text string)) {
			p := cn.StatePath(people.SpaceFilesDir, name)
			if err := os.Rename(p, cn.StatePath("away")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("nowhere", p); err != nil {
				t.Fatal(err)
			}
			cn.TakeSpacesNow()
			t.Cleanup(func() { // the check at the test's end wants each page in a space
				_ = os.Remove(p)
				_ = os.Rename(cn.StatePath("away"), p)
				cn.TakeSpacesNow()
			})
		}
	}
	for _, c := range []struct {
		name    string
		change  func(t *testing.T, cn *Content, put func(rel, text string))
		sharing bool
		bob     bool // told
		carol   bool
	}{
		{"healthy", func(*testing.T, *Content, func(rel, text string)) {}, false, true, true},
		{"healthy, sharing", func(*testing.T, *Content, func(rel, text string)) {}, true, true, true},
		{"the spaces' files can't be listed", link(""), false, false, false},
		{"bob's private spaces' files can't be listed", link("~bob"), false, false, true},
		{"dev's file can't be read", link("dev"), false, false, false},
		{"dev's file can't be read once the uncommitted files are listed", func(t *testing.T, cn *Content, put func(rel, text string)) {
			cn.Routed = func(string) { // as their titles are read
				cn.Routed = nil
				link("dev")(t, cn, put)
			}
		}, false, false, false},
		{"a folder of bob's private space can't be opened", func(t *testing.T, cn *Content, put func(rel, text string)) {
			put("~/bob/plans/sub/new.md", "# By hand\n")
			modetest.Unreadable(t, filepath.Join(cn.Cfg.Data, "~", "bob", "plans", "sub"))
			for user, told := range map[string]bool{"bob": true, "carol": false} { // the list goes on, and says it
				if files, err := cn.UncommittedEntries(access.AsUser(user)); len(files) == 0 || storage.OnlySkipped(err) != told || (err != nil) != told {
					t.Errorf("%s's list: %d files, %v; want told %v", user, len(files), err, told)
				}
			}
		}, false, false, true},
		{"dev's tasks can't be read", func(_ *testing.T, _ *Content, put func(rel, text string)) {
			put(layouttest.TasksFile("dev"), "no tasks")
		}, false, false, true},
		{"a page of dev can't be read, sharing", func(t *testing.T, cn *Content, _ func(rel, text string)) {
			modetest.Unreadable(t, filepath.Join(cn.Cfg.Data, "dev", "p.md"))
		}, true, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cn, put := commitAllWiki(t)
			c.change(t, cn, put)
			for user, want := range map[string][]string{"bob": bobs, "carol": carols} {
				told := map[string]bool{"bob": c.bob, "carol": c.carol}[user]
				shown, notShared, err := cn.CommitAllFiles(&shared.Req{User: access.AsUser(user), Sharing: c.sharing})
				got := uncommittedFilesRels(append(shown, notShared...))
				slices.Sort(got)
				if told && (err != nil || !slices.Equal(got, want)) {
					t.Errorf("%s: %q, %v; want %q", user, got, err, want)
				} else if !told && (err == nil || len(got) > 0) {
					t.Errorf("%s: %q, %v; want none, and an error", user, got, err)
				}
			}
		})
	}
}
