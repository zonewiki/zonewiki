package access

// A task write over several stores writes each store's part plainly:
// "Change tasks" and the assistant's mark, never the summary or source
// (docs/spec/rendering.md, A change across several repositories).

import (
	"strings"
	"testing"

	"zonewiki/internal/history"
	"zonewiki/internal/taskmodel"
)

// tasksPlainSaid: an assistant's message moving a task, its summary and
// source naming both spaces.
const tasksPlainSaid = "Move task to another space: from main/ to dev/ (MCP)\n\nAssistant: Claude\nSource: https://x.example/dev/notes"

// An assistant's move of a task from main to dev with a summary and a
// source: each store's commit says "Change tasks" with the assistant's
// mark and its own task, no summary, no source, no other store's folder.
func TestTaskMoveAcrossStoresPartsSayNoSummary(t *testing.T) {
	ac := taskMove4g1Access(t)
	lockRead(ac.TaskFiles, "alice")
	err := ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
		{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: "Moved", Owner: taskmodel.SpaceOwner("dev")},
	}, tasksPlainSaid)
	ac.TaskFiles.Unlock()
	mustDo(t, err)
	for _, key := range []string{"dev", "main"} {
		msg := taskMove4g1Git(t, ac, key, "log", "-1", "--format=%B")
		if !strings.HasPrefix(msg, "Change tasks (MCP)\n\nAssistant: Claude\n") || !strings.Contains(msg, "\nTask: m1") {
			t.Errorf("%s's commit %q: want Zonewiki's words, the assistant's mark and the task m1", key, msg)
		}
		other := map[string]string{"dev": "main/", "main": "dev/"}[key]
		for _, never := range []string{"from main", "Source", "x.example", other} {
			if strings.Contains(msg, never) {
				t.Errorf("%s's commit says %q: %q", key, never, msg)
			}
		}
		if m := history.CommitMarkOfMessage(msg); m.Assistant != "Claude" || m.Source != "" || m.Move == "" {
			t.Errorf("%s's commit marked %+v, want Claude's, no source, a move", key, m)
		}
	}
}

// A task write in one store keeps its summary and source.
func TestTaskWriteInOneStoreKeepsItsSummary(t *testing.T) {
	ac := taskMove4g1Access(t)
	const said = "Update task: retitle (MCP)\n\nAssistant: Claude\nSource: a mail from Bob"
	lockRead(ac.TaskFiles, "alice")
	err := ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}}, said)
	ac.TaskFiles.Unlock()
	mustDo(t, err)
	if msg := taskMove4g1Git(t, ac, "main", "log", "-1", "--format=%B"); !strings.HasPrefix(msg, said) {
		t.Errorf("main's commit %q, want it to start %q", msg, said)
	}
}
