package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// reorderFiles: a store that can't list the folder of dev's list general.
type reorderFiles struct{ storage.Files }

func (u reorderFiles) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	err := u.Files.Entries(ctx, in, func(e storage.Entry) bool { return strings.HasPrefix(e.Rel, "dev/_tasks/lists/general/") || see(e) })
	if in.Covers("dev/_tasks/lists/general/tasks.json") {
		err = errors.Join(err, errors.New("can't list general"))
	}
	return err
}

// A reorder that names a task (moved, or a neighbour) whose folder can't be
// listed is to be tried again, not answered as made. One of others is made,
// and one of who doesn't see that space, though the id is the same.
func TestAReorderBesideAFailedFolderIsntDone(t *testing.T) {
	t.Parallel()
	wk, ids := unreadSpaceTasks(t)
	files := wk.Access.TaskFiles.Storage
	move := func(who, id, after string) int {
		return unreadSpaceAsk(t, wk, who, http.MethodPost, "/api/tasks/reorder", `{"moves": [{"id": "`+id+`", "after": "`+after+`", "before": ""}]}`).Code
	}
	for _, fails := range []bool{true, false} {
		if fails {
			wk.Access.TaskFiles.Storage = func() storage.Files { return reorderFiles{files()} }
		} else {
			wk.Access.TaskFiles.Storage = files
		}
		want := map[bool]int{true: http.StatusServiceUnavailable, false: http.StatusNoContent}[fails]
		for _, c := range []struct {
			who, id, after string
			want           int
		}{{"bob", ids.dev, "", want}, {"bob", ids.mine, ids.dev, want}, {"bob", ids.mine, "", http.StatusNoContent}, {"alice", ids.dev, "", http.StatusNoContent}} {
			if code := move(c.who, c.id, c.after); code != c.want {
				t.Errorf("%s moves %s after %q (the folder fails: %v): %d, want %d", c.who, c.id, c.after, fails, code, c.want)
			}
		}
	}
}
