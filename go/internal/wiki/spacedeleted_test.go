package wiki_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasks"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// spaceDeletedMarks: the spaces of spaceDeletedWiki by their store's key,
// each with the word of its own that every text of it has.
var spaceDeletedMarks = map[string]string{"dev": "markedpageA", "dev2": "markedpageB", "~/alice/dev": "markedpageC", "~/bob/dev": "markedpageD"}

// spaceDeletedWiki: a wiki on the store on, started, with the spaces of
// spaceDeletedMarks, each with a page and a deleted one.
func spaceDeletedWiki(t *testing.T, on string) *wiki.Wiki {
	t.Helper()
	spacesAwayOn(t, on)
	dir := t.TempDir()
	t.Setenv("ZONE_DATA", dir)
	wikitest.Set(t, &people.ReloadEvery, 0)
	password := "password = " + people.HashPassword("pw") + "\n"
	spaceDeletedPut(t, dir, "config", "[user alice]\n"+password+"[user bob]\n"+password+"[user dana]\nrole = admin\n"+password)
	for key := range spaceDeletedMarks {
		spaceDeletedFile(t, dir, key, "")
	}
	wk := spaceDeletedStart(t)
	for key, mark := range spaceDeletedMarks {
		user := "alice"
		if strings.HasPrefix(key, "~/bob/") {
			user = "bob"
		}
		text := "# " + mark + "\n\nQuokkas and " + mark + ".\n"
		for _, name := range []string{mark, "gone" + mark} {
			wikitest.LandTexts(t, wk, user, "Write "+mark, map[string]*string{key + "/" + name + ".md": &text})
		}
		wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := wk.Pages.DeletePageOp(ph, access.AsUser(user), key+"/gone"+mark, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	return wk
}

// spaceDeletedStart: the wiki in ZONE_DATA's folder started as main starts
// it, but for the folder's lock (OpenFolder), which a process has once.
func spaceDeletedStart(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := wiki.NewWiki()
	c, s, err := wk.Store.LoadConfig(store.Environ)
	if err != nil {
		t.Fatal(err)
	}
	if err := wk.Store.TakeFolder(c); err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(wk.StartFromSettings(s))
	t.Cleanup(wk.Settle)
	return wk
}

// spaceDeletedPut: text written at rel in the .zone of the wiki in dir.
func spaceDeletedPut(t *testing.T, dir, rel, text string) {
	t.Helper()
	path := filepath.Join(dir, people.StateDirName, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// spaceDeletedFile: the file of the space key written, with the lines more.
func spaceDeletedFile(t *testing.T, dir, key, more string) {
	t.Helper()
	text := "title = Dev\n"
	if !strings.HasPrefix(key, "~") {
		text += "members = alice:owns\n"
	}
	spaceDeletedPut(t, dir, people.SpaceFilesDir+"/"+strings.Replace(key, "~/", "~", 1), text+more)
}

// spaceDeletedNow: the space key closed and then deleted for good by dana.
func spaceDeletedNow(t *testing.T, wk *wiki.Wiki, key string) {
	t.Helper()
	spaceDeletedFile(t, wk.Store.Cfg.Data, key, "ended = yes\n")
	storetest.StartStores(t, wk.Store, wk.Store.Settings())
	file, dana := strings.Replace(key, "~/", "~", 1), access.AsUser("dana")
	wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err := wk.Spaces.DeleteSpaceOp(ph, dana, file, "", "", wk.Search.DropSpace)
		answer, err := wk.Spaces.DeleteSpaceOp(ph, dana, file, "dev", wikitest.AskDigest(t, err), wk.Search.DropSpace)
		if err != nil || !strings.HasSuffix(answer, " is deleted for good.") {
			t.Fatalf("%s: %q, %v", key, answer, err)
		}
	})
}

// spaceDeletedHolds: spaceDropHolds but the store's own files, whose number
// says nothing of a space that is there.
func spaceDeletedHolds(t *testing.T, wk *wiki.Wiki, mark string) []string {
	t.Helper()
	return slices.DeleteFunc(spaceDropHolds(t, wk, mark), func(path string) bool {
		return strings.HasPrefix(filepath.Base(path), store.DBName)
	})
}

// spaceDeletedLeavesNothing: a space deleted for good leaves a word of its
// own nowhere below the data folder, in SQLite's file neither, and its key
// in no line of the task files' mark (.zone/redirects, which 0.9 left and
// nothing reads, stays as it is); every one of its
// neighbours' stays where it was.
func spaceDeletedLeavesNothing(t *testing.T, on string) {
	for _, key := range []string{"dev", "~/alice/dev"} {
		t.Run(key, func(t *testing.T) {
			wk := spaceDeletedWiki(t, on)
			var redirects, queries, embedded strings.Builder
			heads := map[storage.StoreKey]storage.Version{}
			for k, mark := range spaceDeletedMarks {
				spaceDropMarked(t, wk, k, mark)
				redirects.WriteString("spaces/" + mark[len(mark)-1:] + "\t" + k + "\n")
				queries.WriteString(`{"q":"` + mark + `","results":["` + k + "/" + mark + `"]}` + "\n")
				embedded.WriteString(`,"` + k + "/" + mark + `":{"stamp":"1","chunks":[["h` + mark + `","` + mark + `"]]}`)
				heads[storage.StoreKey(k)] = storage.Version(strings.Repeat("a", 40))
			}
			for rel, text := range map[string]string{"redirects": redirects.String(), "queries.jsonl": queries.String(), "tasks-checked": tasks.TasksCheckedMark(heads),
				"index/embeddings.json": `{"pages":{` + embedded.String()[1:] + `},"tasks":{},"vectors":{}}`} {
				spaceDropPut(t, wk, rel, text)
			}
			before := map[string][]string{}
			for k, mark := range spaceDeletedMarks {
				if before[k] = spaceDeletedHolds(t, wk, mark); len(before[k]) < 7 {
					t.Fatalf("%s is in %v alone", k, before[k])
				}
			}
			spaceDeletedNow(t, wk, key)
			for k, mark := range spaceDeletedMarks {
				if k != key {
					if held := spaceDeletedHolds(t, wk, mark); !slices.Equal(held, before[k]) {
						t.Errorf("%s is in %v, was in %v", k, held, before[k])
					}
				} else if held := spaceDropHolds(t, wk, mark); len(held) > 0 {
					t.Errorf("still in %v", held)
				}
			}
			if b, _ := os.ReadFile(wk.Content.StatePath("redirects")); string(b) != redirects.String() {
				t.Errorf("the redirects, which nothing writes\n%s", b)
			}
			b, _ := os.ReadFile(wk.Content.StatePath("tasks-checked"))
			left := tasks.TasksMarkHeads(string(b))
			for k := range spaceDeletedMarks {
				if _, there := left[storage.StoreKey(k)]; there == (k == key) {
					t.Errorf("the task files' mark: %s there %v", k, there)
				}
			}
		})
	}
}

func TestADeletedSpaceLeavesNothingGit(t *testing.T)    { spaceDeletedLeavesNothing(t, "git") }
func TestADeletedSpaceLeavesNothingSQLite(t *testing.T) { spaceDeletedLeavesNothing(t, "SQLite") }

// spaceDeletedSeen: where alice finds mark: Deleted Pages, the pages' last
// changes, Changes and search.
func spaceDeletedSeen(t *testing.T, wk *wiki.Wiki, mark string) (in []string) {
	t.Helper()
	alice := access.AsUser("alice")
	deleted, err := wk.Pages.DeletedPagesFor(&shared.Req{User: alice})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(deleted, func(p pages.DeletedPageShown) bool { return strings.Contains(p.Slug+p.Title, mark) }) {
		in = append(in, "deleted")
	}
	if !wk.Pages.LastCommitsNow(&shared.Req{User: alice}) {
		t.Fatal("the last changes aren't known")
	}
	wk.Pages.LastCommits.RLock()
	for slug := range wk.Pages.LastCommits.Pages {
		if strings.Contains(slug, "/"+mark) {
			in = append(in, "last")
		}
	}
	wk.Pages.LastCommits.RUnlock()
	changes, err := wk.Content.WikiChanges(alice, history.ChangesOf{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(changes, func(e history.LogEntry) bool { return strings.Contains(e.Msg+strings.Join(e.Files, " "), mark) }) {
		in = append(in, "changes")
	}
	hits := wk.Search.Retrieve(&shared.Req{User: alice}, mark, 10, "", false) // a word like it too
	if slices.ContainsFunc(hits, func(d *search.SearchDoc) bool { return strings.Contains(d.Slug, mark) }) {
		in = append(in, "search")
	}
	return in
}

// spaceDeletedNextHolder: a new private space at the key of one deleted for
// good shows its reader nothing of the old one, on the running server,
// which had shown them all of it, and after a start; the reader's other
// spaces show as before.
func spaceDeletedNextHolder(t *testing.T, on string) {
	wk := spaceDeletedWiki(t, on)
	const key = "~/alice/dev"
	every := []string{"deleted", "last", "changes", "search"}
	looks := func(when string, wk *wiki.Wiki, want []string) {
		t.Helper()
		if in := spaceDeletedSeen(t, wk, spaceDeletedMarks[key]); !slices.Equal(in, want) {
			t.Errorf("%s: the space is seen in %q, want %q", when, in, want)
		}
		if in := spaceDeletedSeen(t, wk, spaceDeletedMarks["dev"]); !slices.Equal(in, every) {
			t.Errorf("%s: another space is seen in %q", when, in)
		}
	}
	looks("before", wk, every)
	spaceDeletedNow(t, wk, key)
	wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser("alice"), "dev", "New"); err != nil {
			t.Fatal(err)
		}
	})
	looks("on the running server", wk, nil)
	page := "# New\n"
	wikitest.LandTexts(t, wk, "alice", "Write", map[string]*string{key + "/new.md": &page})
	looks("with a page of its own", wk, nil)
	wk.Settle()
	looks("after a start", spaceDeletedStart(t), nil)
}

func TestTheNextSpaceOfAKeyShowsNothingOfTheOldGit(t *testing.T) { spaceDeletedNextHolder(t, "git") }
func TestTheNextSpaceOfAKeyShowsNothingOfTheOldSQLite(t *testing.T) {
	spaceDeletedNextHolder(t, "SQLite")
}
