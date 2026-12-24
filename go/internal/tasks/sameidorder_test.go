package tasks

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// sameIDPut: a task of owner's in their file of that name, more its fields
// beside its id and title.
type sameIDPut struct {
	owner          access.Owner
	file, id, more string
}

// sameIDTitles: the title of the task each read by id gives alice, by the
// read's name, and of the one a write by that id takes. A reference may
// give another task than id's, so it is held to the write by its own id.
func sameIDTitles(t *testing.T, cn *Tasks, id string) (reads map[string]string, write, refWrite string) {
	t.Helper()
	alice := access.AsUser("alice")
	title := func(task *access.Task) string {
		if task == nil {
			return "none"
		}
		return task.Title
	}
	writes := func(id string) string {
		_, _, task, err := findForWriteSameID(cn, alice, id)
		if err != nil {
			t.Fatal(err)
		}
		return title(task)
	}
	found := cn.FindTasks(alice, id)
	ref := cn.ResolveTaskRefs(alice, []string{id})[id]
	if len(found) != 1 || ref == nil {
		t.Fatalf("%d tasks found, the reference's %v", len(found), ref)
	}
	seen, _ := cn.TasksOfIDs(alice, map[string]bool{id: true})
	return map[string]string{"FindTasks": title(found[0]), "TasksByID": title(cn.TasksByID(alice, []string{id})[id]),
		"WholeTaskByID": title(cn.WholeTaskByID(alice, id)), "TasksOfIDs": title(seen[id]), "reference": title(ref)}, writes(id), writes(ref.ID)
}

// Of two tasks of one id, whichever files they are in, who sees both reads
// by the id the one a write by it changes: else what was read of one (its
// tags, its repeat) is written to the other, in another space.
func TestAReadAndAWriteByAnIDTakeTheSameTask(t *testing.T) {
	const id, next, other = "0a1b2c3d-0000-4000-8000-0000000000e1", "0a1b2c3d-0000-4000-8000-0000000000e2", "0a1b2c3d-0000-4000-8000-0000000000e3"
	shared, own, journal := taskmodel.SharedOwner(), taskmodel.UserOwner("alice"), taskmodel.PrivateSpaceOwner("alice", "journal")
	dev, garden := taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("garden")
	made := func(day string) string { return `,"created_at":"` + day + `T00:00:00Z"` }
	shut := func(day string) string { return made("2020-01-01") + `,"closed_at":"` + day + `T00:00:00Z"` }
	after := made("2026-01-01") + `,"spawned_from":"` + id + `"`
	now := testTasks(t, nil).Now().Format("2006-01-02")
	for name, puts := range map[string][]sameIDPut{
		"open, own older than shared":    {{shared, "tasks", id, made("2026-02-01")}, {own, "tasks", id, made("2026-01-01")}},
		"open, garden older than dev":    {{dev, "tasks", id, made("2026-02-01")}, {garden, "tasks", id, made("2026-01-01")}},
		"open, dev older than garden":    {{dev, "tasks", id, made("2026-01-01")}, {garden, "tasks", id, made("2026-02-01")}},
		"open, made at once":             {{dev, "tasks", id, made("2026-01-01")}, {garden, "tasks", id, made("2026-01-01")}},
		"open, journal older than own":   {{own, "tasks", id, made("2026-02-01")}, {journal, "tasks", id, made("2026-01-01")}},
		"shared closed, own open":        {{shared, "closed", id, shut(now)}, {own, "tasks", id, made("2026-01-01")}},
		"both closed this month":         {{shared, "closed", id, shut(now)}, {own, "closed", id, shut(now)}},
		"shared archived, own closed":    {{shared, "closed-2025-03", id, shut("2025-03-02")}, {own, "closed", id, shut(now)}},
		"both archived, own later":       {{shared, "closed-2025-03", id, shut("2025-03-02")}, {own, "closed-2025-09", id, shut("2025-09-02")}},
		"both archived, shared later":    {{shared, "closed-2025-09", id, shut("2025-09-02")}, {own, "closed-2025-03", id, shut("2025-03-02")}},
		"both archived, of one month":    {{shared, "closed-2025-03", id, shut("2025-03-02")}, {own, "closed-2025-03", id, shut("2025-03-09")}},
		"a series in both":               {{shared, "closed", id, shut(now)}, {own, "closed", id, shut(now)}, {shared, "tasks", next, after}, {own, "tasks", next, after}},
		"a series, shared next unnamed":  {{shared, "closed", id, shut(now)}, {shared, "tasks", next, made("2026-01-01")}, {own, "tasks", next, after}},
		"a series with two next, in two": {{shared, "closed", id, shut(now)}, {shared, "tasks", next, after}, {dev, "tasks", other, after}, {garden, "tasks", next, after}},
	} {
		t.Run(name, func(t *testing.T) {
			cn := taskMoveWiki(t)
			writeSpace(t, cn, "~alice/journal", "title = Journal\n")
			storetest.GitOn(t, cn.Store, "~/alice/journal")
			for _, p := range puts {
				path := filepath.Join(filepath.Dir(cn.TaskFiles.OpenPath(p.owner)), p.file+".json")
				storeByHandAt(t, cn, path, `[{"id":"`+p.id+`","title":"of `+p.owner.String()+`"`+p.more+`}]`)
			}
			if open, done := cn.taskRecords(access.AsUser("alice")); len(open)+len(done) != len(puts) {
				t.Fatalf("alice sees %d open and %d closed tasks of %d", len(open), len(done), len(puts))
			}
			reads, write, refWrite := sameIDTitles(t, cn, id)
			for how, got := range reads {
				want := write
				if how == "reference" {
					want = refWrite
				}
				if got != want {
					t.Errorf("%s reads the task %q, the write takes the one %q", how, got, want)
				}
			}
		})
	}
}
