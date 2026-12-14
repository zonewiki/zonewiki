package content

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// The x1 piece's helpers for content's tests on either store (beside
// storesuite_test.go's): drafts, and the last versions read back.

// x1Draft: user's draft of the page rel (a page "# P"): on git the file
// written and its writer noted (NoteDraft), as a write that doesn't land
// yet does; on the SQLite store, which keeps its drafts' writers itself,
// a draft landed as user's.
func x1Draft(t *testing.T, cn *Content, rel, user string) {
	t.Helper()
	if store.OpenStore == nil {
		writeTestPage(t, cn, rel)
		cn.NoteDraft(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), user)
		return
	}
	text := "# P\n"
	cn.PageStore()
	if _, err := cn.Land(store.Landing{User: user, Message: "Save " + rel, Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// x1Last: "author: subject" of the last version that changed rel (git
// log -1 --format=%an: %s on git; the store's history elsewhere).
func x1Last(t *testing.T, cn *Content, rel string) string {
	t.Helper()
	if store.OpenStore == nil {
		return strings.TrimSpace(cn.RunGit("log", "-1", "--format=%an: %s", "--", rel).Stdout)
	}
	var got string
	err := cn.HistoryStore().Log(context.Background(), storage.LogAsk{Rel: rel, Max: 1}, func(c storage.Change) bool {
		subject, _, _ := strings.Cut(c.Message, "\n")
		got = c.Author + ": " + subject
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// x1HeadCommit: the last version's author and subject, a line each, then
// its Task: trailers' values (catchUpCommit of HEAD on git).
func x1HeadCommit(t *testing.T, cn *Content) string {
	t.Helper()
	if store.OpenStore == nil {
		return catchUpCommit(cn, "HEAD")
	}
	c, err := cn.HistoryStore().Change(context.Background(), storage.Version(storeHead(t, cn)))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(c.Message), "\n")
	out := []string{c.Author, lines[0]}
	for _, l := range lines[1:] {
		if v, ok := strings.CutPrefix(l, "Task: "); ok {
			out = append(out, v)
		}
	}
	return strings.Join(out, "\n")
}

// x1PageText: the page slug's text as the wiki's store holds it
// (pagefiles.ReadText of its file on git); an error where it can't be
// read.
func x1PageText(cn *Content, slug string) (string, error) {
	if store.OpenStore == nil {
		return pagefiles.ReadText(cn.SafePath(slug))
	}
	text, _, err := cn.PageStore().Read(context.Background(), slug)
	return text, err
}

// x1FolderMade: the folder rel (from the wiki's folder) is there: on git
// on disk; on the SQLite store, which keeps no folders, where it holds a
// task registry or task file in it.
func x1FolderMade(cn *Content, rel string) bool {
	if store.OpenStore == nil {
		_, err := os.Stat(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
		return err == nil
	}
	for _, f := range []string{"lists.json", "tasks.json"} {
		if _, ok := storeRead(cn, rel+"/"+f); ok {
			return true
		}
	}
	return false
}

// x1LookAtTasks: lookAtTasks's d filled from the wiki's store (a store
// other than git's): every task file's tasks, by id, and whose
// _tasks/files/<id>/ holds a file, by id.
func x1LookAtTasks(t *testing.T, cn *Content, d taskDisk) {
	t.Helper()
	var rels []string
	err := cn.FileStore().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		rels = append(rels, e.Rel)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	owners := cn.TaskFiles.EveryOwner()
	for _, rel := range rels {
		if owner, ok := cn.TaskFiles.FileOwner(rel); ok {
			raw, ok := storeRead(cn, rel)
			tasks, parsed := taskmodel.Parse([]byte(raw))
			if !ok || !parsed {
				t.Fatalf("%s: unreadable", rel)
			}
			for _, x := range tasks {
				d.tasks[x.ID] = append(d.tasks[x.ID], heldBy{owner, x})
			}
		}
		for _, o := range owners {
			prefix := strings.TrimPrefix(place.OwnerFolder(o)+"/"+place.TaskFilesDir+"/", "/")
			if id, ok := strings.CutPrefix(rel, prefix); ok {
				id, _, _ = strings.Cut(id, "/")
				if !slices.Contains(d.files[id], o) {
					d.files[id] = append(d.files[id], o)
				}
			}
		}
	}
}

// x1ReadAll: the bytes of rel in files.
func x1ReadAll(files storage.Files, rel string) ([]byte, error) {
	f, err := files.Open(context.Background(), rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// x1EditOnCommit: the file path put with text by hand once, when cn's
// next commit is made (inside an operation, after its reads):
// moveLandingEditOnCommit's, its folder made where it isn't there.
func x1EditOnCommit(t *testing.T, cn *Content, path, text string) {
	t.Helper()
	was, done := cn.Committed, false
	cn.Committed = func(c store.Commit) {
		was(c)
		if !done {
			done = true
			storeByHandAt(t, cn, path, text)
		}
	}
}

// x1LandDraft: user's draft of rel with text, landed through the wiki's
// store (a write that places its text and commits it later).
func x1LandDraft(t *testing.T, cn *Content, rel, user, text string) {
	t.Helper()
	cn.PageStore()
	if _, err := cn.Land(store.Landing{User: user, Message: "Save " + rel, Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// x1NothingAfter: the wiki's history holds nothing after head but hand
// edits (storeLandByHand's versions, "By hand", on a store that makes
// one of each): on git, head is its last commit still.
func x1NothingAfter(t *testing.T, cn *Content, head string) bool {
	t.Helper()
	v := storage.Version(storeHead(t, cn))
	for string(v) != head {
		c, err := cn.HistoryStore().Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		if store.OpenStore == nil || c.Message != "By hand" || len(c.Parents) == 0 {
			return false
		}
		v = c.Parents[0]
	}
	return true
}
