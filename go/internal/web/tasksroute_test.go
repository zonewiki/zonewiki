package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/taskfiles"
)

// A task list file that can't be read is answered 503 in the fixed words
// of ErrCorrupt (as MCP says it), whatever wraps it: never a path the
// error carries, by %w or by errors.Join (content's moveStopped,
// FileErr), which the log has instead.
func TestTasksRouteSaysCorruptStorageWithoutThePath(t *testing.T) {
	t.Parallel()
	pathErr := &os.PathError{Op: "write", Path: "/srv/wiki/_tasks/y.json", Err: errors.New("no space left")}
	for _, err := range []error{
		taskfiles.ErrCorrupt,
		fmt.Errorf("read %s: %w", "/srv/wiki/_tasks/x.json", taskfiles.ErrCorrupt),
		errors.Join(pathErr, taskfiles.ErrCorrupt),
	} {
		h := tasksRoute(func(http.ResponseWriter, *http.Request) error { return err })
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest(http.MethodPost, "/api/tasks", nil))
		if body := w.Body.String(); w.Code != http.StatusServiceUnavailable || !strings.Contains(body, "please retry") || strings.Contains(body, "/srv/wiki") {
			t.Errorf("%v: %d %s", err, w.Code, body)
		}
	}
}
