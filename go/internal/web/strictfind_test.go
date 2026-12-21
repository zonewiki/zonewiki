package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki/wikitest"
)

// A restore or an import that keeps a task's id isn't made while a task
// file of any owner can't be read (here bob's, which alice doesn't see):
// whether the id is free can't be told, and a task of it may be there.
// The refusal is a 503 that names neither bob nor his file.
func TestATaskRestoreOrImportIsRefusedWhileAnyTaskFileCantBeRead(t *testing.T) {
	wikitest.OnDiskOnly(t, "a task file whose mode refuses its reading")
	const id = "0a1b2c3d-0000-4000-8000-00000000eeee"
	for path, body := range map[string]string{
		"/api/tasks/restore": `{"tasks": [{"id": "` + id + `", "title": "Sow the beans"}]}`,
		"/api/tasks/import":  `{"file": {"tasks": [{"id": "` + id + `", "title": "Sow the beans"}]}}`,
	} {
		t.Run(path, func(t *testing.T) {
			wk := wikitest.New(t, map[string]string{"~/bob/home/x": "# X\n"}) // bob's store made, his task file in it
			wikitest.WithUsers(t, wk, "alice", "bob")
			bobs := wk.Access.TaskFiles.OpenPath(taskmodel.UserOwner("bob"))
			if err := os.MkdirAll(filepath.Dir(bobs), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(bobs, []byte(`[{"id":"`+id+`","title":"Bob's","created_at":"2026-01-01T00:00:00Z"}]`), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(bobs, 0); err != nil {
				t.Fatal(err)
			}
			if _, err := os.ReadFile(bobs); err == nil {
				t.Skip("this process reads past a file's mode")
			}
			mux := http.NewServeMux()
			web(wk).tasksRoutes(mux)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", path, strings.NewReader(body)), "alice"))
			// Refused as "try later", naming neither bob nor his file.
			if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), taskfiles.ErrCorrupt.Error()) {
				t.Errorf("%s: %d %s", path, w.Code, w.Body)
			}
			if strings.Contains(w.Body.String(), "bob") || strings.Contains(w.Body.String(), layouttest.Tasks(layouttest.Main)) {
				t.Errorf("%s names bob's file: %s", path, w.Body)
			}
			filepath.WalkDir(wk.Store.Cfg.Data, func(p string, d os.DirEntry, err error) error {
				if b, _ := os.ReadFile(p); err == nil && !d.IsDir() && strings.Contains(string(b), "Sow the beans") {
					t.Errorf("a task file holds it: %s", p)
				}
				return nil
			})
		})
	}
}
