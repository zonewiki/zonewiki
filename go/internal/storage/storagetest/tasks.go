// The contract of a task write's landing, as the task store makes one
// (go/internal/taskfiles): task rels under _tasks folders, taken by the
// wiki's file rule; a move between owners' files as barriers (Durable:
// held where the store places files one by one, TaskLandingNoter), the
// emptied archive removed with its folder (TaskLandingFolders where the
// store keeps folders of its own); Placing before the first
// write is in place and its func after the last, the new texts there to
// a reader; and each written rel's stamp in Landed.At as Stat then gives
// it, another one for another text of the same size: what the task
// store's parse cache is keyed by.

package storagetest

import (
	"context"
	"io"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// taskLandingRules: Rules, and the task files' rels the wiki's file rule
// takes (taskfiles.TaskRel's: an owner's or a list's tasks.json,
// closed.json, closed-YYYY-MM.json, and lists.json, under the shared
// _tasks or a space's).
func taskLandingRules() storage.NameRules {
	r := Rules()
	file := r.File
	r.File = func(rel string) bool {
		dir, name := path.Split(rel)
		tasks := strings.HasPrefix(dir, "_tasks/") || strings.HasPrefix(dir, place.SpacesDir+"/") && strings.Contains(dir, "/_tasks/")
		return file(rel) || tasks && strings.HasSuffix(name, ".json") && !strings.Contains(name, "~")
	}
	return r
}

// TaskLandingNoter: a store under test that places a Landing's writes
// one by one and makes them durable at its barriers (the git store's
// test hook): from the call on it notes each placing ("write " + its
// rel) and each barrier's sync ("sync"), in their order, which the func
// it returns gives. A store that lands in one transaction asks nothing
// more of Durable (storage.Write) and has none.
type TaskLandingNoter interface {
	NoteLanding() func() []string
}

// TaskLandingFolders: a store under test that keeps folders of its own
// (the git store's on its disk): every folder below under that it holds,
// an empty one too (which Files leaves out), as a rel. A store with no
// folders has none to leave behind.
type TaskLandingFolders interface {
	FoldersBelow(under string) []string
}

// taskLandingWiki: a shared archive of March holding one task, and alice's
// open tasks: what each of the task landings starts from.
var taskLandingWiki = map[string]string{
	"index.md":                              "# Home\n",
	"_tasks/tasks.json":                     `[{"id":"s1"}]`,
	"_tasks/lists/shop/closed-2026-03.json": `[{"id":"m1"}]`,
	alice + "/_tasks/tasks.json":            `[{"id":"a1"}]`,
}

// contractTaskLanding: a task write's landing on a store opened with the
// wiki's task rules.
func contractTaskLanding(t *testing.T, make StoreMaker, _ Unlistable, _ Failing) {
	ctx := context.Background()
	for name, f := range map[string]func(t *testing.T, ctx context.Context, st landPages){
		"a move between owners":       taskLandingMove,
		"placed after the last write": taskLandingPlacing,
		"each stamp as Stat gives it": taskLandingStamps,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := make(t, taskLandingRules(), storage.Hooks{}, maps.Clone(taskLandingWiki)).(landPages)
			f(t, ctx, st)
		})
	}
}

// taskLandingText: rel's text in st, "" where it isn't there or can't be
// read.
func taskLandingText(ctx context.Context, st landPages, rel string) string {
	files, ok := st.(interface{ Files() storage.Files })
	if !ok {
		return ""
	}
	f, err := files.Files().Open(ctx, rel)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	return string(b)
}

// taskLandingFiles: st's files, which a store of the contract has.
func taskLandingFiles(t *testing.T, st landPages) storage.Files {
	t.Helper()
	files, ok := st.(interface{ Files() storage.Files })
	if !ok {
		t.Fatal("the store has no Files: a task landing can't be read back")
	}
	return files.Files()
}

// taskLandingMove: a task moved from the shared archive (left empty:
// removed) to alice's file, the gain a barrier and the removal one:
// both in place, synced each before what follows it where the store
// places files one by one, nothing left in the archive's list folder,
// not the folder either.
func taskLandingMove(t *testing.T, ctx context.Context, st landPages) {
	files := taskLandingFiles(t, st)
	before, err := files.Stat(ctx, "_tasks/lists/shop/closed-2026-03.json")
	if err != nil {
		t.Fatal(err)
	}
	noted := func() []string { return nil }
	if n, ok := st.(TaskLandingNoter); ok {
		noted = n.NoteLanding()
	}
	d, err := st.Land(ctx, storage.Landing{User: "alice", Message: "Move", Writes: []storage.Write{
		{Rel: alice + "/_tasks/tasks.json", Text: Text(`[{"id":"a1"},{"id":"m1"}]`), Durable: true},
		{Rel: "_tasks/lists/shop/closed-2026-03.json", Durable: true},
	}, Expect: []storage.Expect{{Rel: "_tasks/lists/shop/closed-2026-03.json", At: before.At}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := taskLandingText(ctx, st, alice+"/_tasks/tasks.json"); got != `[{"id":"a1"},{"id":"m1"}]` {
		t.Errorf("alice's file: %q", got)
	}
	if _, err := files.Stat(ctx, "_tasks/lists/shop/closed-2026-03.json"); err == nil {
		t.Error("the emptied archive stayed")
	}
	var left []string
	if err := files.Entries(ctx, storage.Under("_tasks/lists"), func(e storage.Entry) bool { left = append(left, e.Rel); return true }); err != nil || len(left) != 0 {
		t.Errorf("under the emptied list's folder: %q, %v", left, err)
	}
	if f, ok := st.(TaskLandingFolders); ok {
		if left := f.FoldersBelow("_tasks/lists"); len(left) != 0 {
			t.Errorf("folders left below the emptied list's: %q", left)
		}
	}
	if _, ok := st.(TaskLandingNoter); ok {
		want := []string{"write " + alice + "/_tasks/tasks.json", "sync", "write _tasks/lists/shop/closed-2026-03.json", "sync"}
		if got := noted(); !slices.Equal(got, want) {
			t.Errorf("placed and synced %q, want %q: each barrier synced before what follows it", got, want)
		}
	}
	if d.At[alice+"/_tasks/tasks.json"].IsZero() {
		t.Errorf("no stamp for the written file: %+v", d.At)
	}
}

// taskLandingPlacing: Placing is called before the first write is in
// place (a reader still finds the old texts) and its func after the last
// (the new ones there), once each.
func taskLandingPlacing(t *testing.T, ctx context.Context, st landPages) {
	var calls, placed int
	var atPlacing, atPlaced [2]string
	read := func() [2]string {
		return [2]string{taskLandingText(ctx, st, alice+"/_tasks/tasks.json"), taskLandingText(ctx, st, "_tasks/tasks.json")}
	}
	_, err := st.Land(ctx, storage.Landing{User: "alice", Message: "Move", Writes: []storage.Write{
		{Rel: alice + "/_tasks/tasks.json", Text: Text(`[{"id":"a1"},{"id":"s1"}]`), Durable: true},
		{Rel: "_tasks/tasks.json", Text: Text(`[]`)},
	}, Placing: func() func() {
		calls++
		atPlacing = read()
		return func() { placed++; atPlaced = read() }
	}})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || placed != 1 {
		t.Fatalf("Placing called %d times, its func %d: want once each", calls, placed)
	}
	if atPlacing != [2]string{`[{"id":"a1"}]`, `[{"id":"s1"}]`} {
		t.Errorf("at Placing a reader found %q: want the old texts", atPlacing)
	}
	if atPlaced != [2]string{`[{"id":"a1"},{"id":"s1"}]`, `[]`} {
		t.Errorf("at its func a reader found %q: want the new texts", atPlaced)
	}
}

// taskLandingStamps: each rel's stamp in Landed.At is the one Stat gives
// it after the landing, and another text of the same size another stamp:
// a cache keyed by it sees every change, by the store's word alone.
func taskLandingStamps(t *testing.T, ctx context.Context, st landPages) {
	files := taskLandingFiles(t, st)
	var stamps []storage.Stamp
	for _, text := range []string{`[{"id":"s2"}]`, `[{"id":"s3"}]`} {
		d, err := st.Land(ctx, storage.Landing{User: "alice", Message: "Edit", Writes: []storage.Write{{Rel: "_tasks/tasks.json", Text: Text(text)}}})
		if err != nil {
			t.Fatal(err)
		}
		info, err := files.Stat(ctx, "_tasks/tasks.json")
		if err != nil || info.At != d.At["_tasks/tasks.json"] || info.At.IsZero() {
			t.Errorf("Stat gives %+v, %v; the landing said %q", info, err, d.At["_tasks/tasks.json"])
		}
		stamps = append(stamps, info.At)
	}
	if stamps[0] == stamps[1] {
		t.Errorf("two texts of one size, one stamp %q", stamps[0])
	}
}
