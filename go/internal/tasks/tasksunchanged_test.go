package tasks

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
)

// unchangedHistory: a store's history that counts its logs; afterStatus
// (nil: nothing) runs once what isn't committed was asked, and head (nil:
// the store's own) answers Head.
type unchangedHistory struct {
	storage.History
	logs        int
	afterStatus func()
	head        func() (storage.Version, error)
}

func (h *unchangedHistory) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	files, err := h.History.Unversioned(ctx, ask)
	if h.afterStatus != nil {
		h.afterStatus()
	}
	return files, err
}

func (h *unchangedHistory) Head(ctx context.Context) (storage.Version, error) {
	if h.head != nil {
		return h.head()
	}
	return h.History.Head(ctx)
}

func (h *unchangedHistory) Log(ctx context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	h.logs++
	return h.History.Log(ctx, ask, see)
}

// Whether the task files are as the mark's commit left them: no log is
// asked where that is still the newest commit; a page's commit after it
// leaves them so, a task file's by hand doesn't, one made just after what
// isn't committed was asked neither; a newest commit the history can't
// say, or doesn't have, is never taken for the mark's; and a mark whose
// commit is gone, or no longer in the history, says nothing.
func TestTasksUnchangedSinceTheMarksCommit(t *testing.T) {
	const page, task = "main/c.md", "main/_tasks/tasks.json"
	for name, c := range map[string]struct {
		after, meanwhile string          // a file committed by hand after the mark; and once the status was asked
		git              []string        // run in the store after that
		mark             storage.Version // "": the commit before all that
		head             func() (storage.Version, error)
		want             bool
		logs             int
	}{
		"nothing since":           {want: true},
		"a page since":            {after: page, want: true, logs: 1},
		"a task file since":       {after: task, logs: 1},
		"a task file meanwhile":   {meanwhile: task, logs: 1},
		"HEAD detached":           {git: []string{"checkout", "-q", "--detach"}, want: true},
		"amended since":           {git: []string{"commit", "-q", "--amend", "--allow-empty", "-m", "Another"}, logs: 1},
		"the mark's commit gone":  {mark: storage.Version(strings.Repeat("1", 40)), logs: 1},
		"the newest can't be had": {head: func() (storage.Version, error) { return "", errors.New("on purpose") }},
		"no commit at all":        {head: func() (storage.Version, error) { return "", nil }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tk := r5MarkSplit(t)
			mark := cmp.Or(c.mark, r5MarkHead(t, tk, "main"))
			commit := func(rel string) {
				if rel == "" {
					return
				}
				path := filepath.Join(tk.Cfg.Data, filepath.FromSlash(rel))
				accesstest.ByHandAt(t, tk.Access, path, "[]\n")
				if err := storeCommit(t, tk, "alice", "By hand", path); err != nil {
					t.Fatal(err)
				}
			}
			commit(c.after)
			if c.git != nil {
				listMove4g2Git(t, tk, "main", c.git...)
			}
			own, err := tk.HistoryIn("main")
			if err != nil {
				t.Fatal(err)
			}
			h := &unchangedHistory{History: own, head: c.head, afterStatus: func() { commit(c.meanwhile) }}
			if got := tasksUnchangedSince(context.Background(), h, mark, storage.Under("main/_tasks")); got != c.want {
				t.Errorf("unchanged: %v, want %v", got, c.want)
			}
			if h.logs != c.logs {
				t.Errorf("%d logs asked, want %d", h.logs, c.logs)
			}
		})
	}
}
