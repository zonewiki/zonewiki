package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/storage"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// taskLandingSaidWiki: a wiki whose task writes land and then fail with
// fail, whose text names where on the server the old files are kept, as
// a take-back's does (gitstore's keptFolder); and that path.
func taskLandingSaidWiki(t *testing.T, fail error) (*wiki.Wiki, string) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	kept := filepath.Join(wk.Cfg.Data, ".zone", "aside", "kept-7")
	land := wk.TaskFiles.Land
	wk.TaskFiles.Land = func(user, message string, tasks []string, l storage.Landing) (storage.Landed, error) {
		d, err := land(user, message, tasks, l)
		if err == nil {
			err = fmt.Errorf("%w: disk full; taking back: denied; the old files set aside are kept in %s", fail, kept)
		}
		return d, err
	}
	return wk, kept
}

// A task write the store placed but took back only in part says "saved in
// part" through the task API and an assistant's tool, one placed and not
// committed "not yet in the history"; neither names the folder on the
// server the store's own error names.
func TestATaskWriteThatFailedAfterPlacingSaysWhatItSaved(t *testing.T) {
	for _, c := range []struct {
		fail error
		said string
	}{
		{storage.ErrTakeBack, taskSavedInPart},
		{storage.ErrNotCommitted, taskNotInHistory},
	} {
		t.Run(c.said, func(t *testing.T) {
			wk, kept := taskLandingSaidWiki(t, c.fail)
			mux := http.NewServeMux()
			web(wk).tasksRoutes(mux)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", "/api/tasks", strings.NewReader(`{"title": "Sow the beans"}`)), "alice"))
			var got map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusInternalServerError || got["error"] != c.said {
				t.Errorf("the API: %d %s", w.Code, w.Body)
			}
			_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "create_task",
				jsonobj.Obj{"title": json.RawMessage(`"Plant the peas"`)})
			if err == nil || err.Error() != c.said {
				t.Errorf("the tool: %v", err)
			}
			for _, said := range []string{w.Body.String(), fmt.Sprint(err)} {
				if strings.Contains(said, kept) || strings.Contains(said, "kept-7") {
					t.Errorf("names the server's folder: %s", said)
				}
			}
		})
	}
}
