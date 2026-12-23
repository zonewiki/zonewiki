package wiki_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasks"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// spaceDropPut: text written at rel in wk's .zone, with its folders.
func spaceDropPut(t *testing.T, wk *wiki.Wiki, rel, text string) {
	t.Helper()
	path := wk.Content.StatePath(filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// spaceDropMarked: mark put for the space key in every file of .zone that is
// of one space or one user.
func spaceDropMarked(t *testing.T, wk *wiki.Wiki, key, mark string) {
	t.Helper()
	page := key + "/" + mark
	for _, user := range []string{"gone", "_"} {
		spaceDropPut(t, wk, "drafts/"+user+"/"+page+".json", `{"content":"`+mark+`"}`)
	}
	spaceDropPut(t, wk, "watch/w"+mark[len(mark)-1:]+".json", `{"watch":{"`+page+`":1,"`+key+`/":1},"mentions":{"`+page+`":{"at":1,"by":"bob"}},"seen":{"`+page+`":{"at":1}}}`)
	spaceDropPut(t, wk, "moves/"+mark+".json", `{"from":{"store":"main"},"to":{"store":"`+key+`"},"pairs":[["main/a.md","`+page+`.md"]]}`)
	spaceDropPut(t, wk, "archive/adopted/"+strings.ReplaceAll(key, "/", "-")+"-17/"+mark+".md", mark)
	if !strings.Contains(key, "/") {
		spaceDropPut(t, wk, "index/spaces/"+key+"/pages.idx", mark)
	}
	wk.Content.SaveArchiveDocs(filepath.Join(wk.Content.Cfg.Data, filepath.FromSlash(key), "_tasks", "archive", mark+".md"), "s", nil)
}

// spaceDropHolds: the files below the data folder whose path or text has
// mark.
func spaceDropHolds(t *testing.T, wk *wiki.Wiki, mark string) (files []string) {
	t.Helper()
	err := filepath.WalkDir(wk.Content.Cfg.Data, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		held := strings.Contains(path, mark)
		if !held && e.Type().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			held = strings.Contains(string(b), mark)
		}
		if held {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// Dropping a space's other places leaves a marked string of its nowhere
// below the data folder, its owner no user any more, and every one of its
// neighbours' where it was.
func TestDropSpacePlacesLeavesNothingOfTheSpace(t *testing.T) {
	marks := map[string]string{"dev": "markedpageA", "dev2": "markedpageB", "~/alice/dev": "markedpageC", "~/alicia/dev": "markedpageD", "Dev": "markedpageE"}
	for _, key := range []string{"dev", "~/alice/dev"} {
		wk := wikitest.New(t, nil)
		var redirects, queries, pages strings.Builder
		heads := map[storage.StoreKey]storage.Version{}
		for k, mark := range marks {
			spaceDropMarked(t, wk, k, mark)
			redirects.WriteString("spaces/" + mark[len(mark)-1:] + "\t" + k + "\n")
			queries.WriteString(`{"q":"` + mark + `","results":["` + k + "/" + mark + `"]}` + "\n")
			pages.WriteString(`,"` + k + "/" + mark + `":{"stamp":"1","chunks":[["h` + mark + `","` + mark + `"]]}`)
			if k == "Dev" {
				continue // no store's key: no line of the mark names it
			}
			heads[storage.StoreKey(k)] = storage.Version(strings.Repeat("a", 40))
		}
		spaceDropPut(t, wk, "redirects", redirects.String())
		spaceDropPut(t, wk, "queries.jsonl", queries.String())
		spaceDropPut(t, wk, "queries.1.jsonl", queries.String())
		spaceDropPut(t, wk, "tasks-checked", tasks.TasksCheckedMark(heads))
		spaceDropPut(t, wk, "index/embeddings.json", `{"pages":{`+pages.String()[1:]+`},"tasks":{},"vectors":{}}`)
		before := map[string]int{}
		for _, mark := range marks {
			before[mark] = len(spaceDropHolds(t, wk, mark))
		}
		delete(heads, storage.StoreKey(key))
		for range 2 {
			wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
				if err := wk.Spaces.DropSpacePlaces(ph, storage.StoreKey(key), wk.Search.DropSpace); err != nil {
					t.Fatal(err)
				}
			})
			for k, mark := range marks {
				held := spaceDropHolds(t, wk, mark)
				if k == key && len(held) > 0 {
					t.Errorf("%s: still in %v", key, held)
				} else if k != key && len(held) != before[mark] {
					t.Errorf("%s dropped: %s is in %d places, was in %d: %v", key, k, len(held), before[mark], held)
				}
			}
			if b, _ := os.ReadFile(wk.Content.StatePath("redirects")); strings.Contains(string(b), "\t"+key+"\n") || strings.Count(string(b), "\n") != len(marks) {
				t.Errorf("%s: the redirects\n%s", key, b)
			}
			if b, _ := os.ReadFile(wk.Content.StatePath("tasks-checked")); string(b) != tasks.TasksCheckedMark(heads) {
				t.Errorf("%s: the task files' mark\n%s", key, b)
			}
		}
	}
}

// What the drop deleted or wrote is synced before it says that it is done,
// and a sync that fails is an error: the run after it, which finds nothing
// left to drop, syncs all the same.
func TestDropSpacePlacesIsOnDisk(t *testing.T) {
	wk := wikitest.New(t, nil)
	spaceDropMarked(t, wk, "dev", "markedpageA")
	spaceDropPut(t, wk, "watch/both.json", `{"watch":{"dev/p":1,"dev2/p":1}}`)
	spaceDropPut(t, wk, "index/embeddings.json", `{"pages":{"dev/p":{"chunks":[]}}}`)
	var synced []string
	var fails error
	was := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = was })
	var mu sync.Mutex
	atomicfile.SyncFile = func(f *os.File) error {
		mu.Lock()
		defer mu.Unlock()
		rel, _ := filepath.Rel(wk.Content.StatePath(), f.Name())
		synced = append(synced, filepath.ToSlash(rel))
		return fails
	}
	drop := func() (err error) {
		wk.Content.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.Spaces.DropSpacePlaces(ph, "dev", wk.Search.DropSpace) })
		return err
	}
	fails = errors.New("the disk refuses")
	err := drop()
	for _, part := range []string{"watch files", "drafts", "moves' pairings", "adopted spaces' archives", "task archives", "search index", "cache"} {
		if err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("a sync of the %s that fails: %v", part, err)
		}
	}
	fails = nil
	for run := range 2 {
		if synced = nil; drop() != nil {
			t.Fatal("not dropped")
		}
		for _, rel := range []string{"watch/both.json", "watch", "drafts/_", "drafts/gone", "index/spaces", "index/tasks", "index/embeddings.json", "index", "moves", "archive/adopted"} {
			if !slices.Contains(synced, rel) {
				t.Errorf("run %d: %s isn't synced, but %q", run, rel, synced)
			}
		}
	}
}
