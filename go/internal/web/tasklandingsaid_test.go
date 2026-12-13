package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// landingSaidWiki: a wiki whose task writes land and then fail with
// fail, whose text names where on the server the old files are kept, as
// a take-back's does (gitstore's keptFolder); and that path.
func landingSaidWiki(t *testing.T, fail error) (*wiki.Wiki, string) {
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
// committed "not committed to the history"; both say "not committed", and
// neither names the folder on the server the store's own error names.
func TestATaskWriteThatFailedAfterPlacingSaysWhatItSaved(t *testing.T) {
	for _, c := range []struct {
		fail error
		said string
	}{
		{storage.ErrTakeBack, savedInPart},
		{storage.ErrNotCommitted, savedNotCommitted},
	} {
		t.Run(c.said, func(t *testing.T) {
			wk, kept := landingSaidWiki(t, c.fail)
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
			if err == nil || err.Error() != c.said || !strings.Contains(c.said, "not committed") {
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

// A list renamed by an assistant whose filing fails whole on a full disk
// (the store's error names the temporary file's path on the server): the
// tool says the settled words, not the store's text.
func TestARenameTaskListOnAFullDiskSaysNoPath(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	if _, err := wk.CreateListOp(access.Asker{Name: "alice"}, "shop", false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	sv := web(wk)
	call := func(tool string, args jsonobj.Obj) error {
		_, err := sv.callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), tool, args)
		return err
	}
	if err := call("create_task", jsonobj.Obj{"title": json.RawMessage(`"Beans"`), "list": json.RawMessage(`"shop"`)}); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(wk.Cfg.Data, "_tasks", "lists", "market", ".tasks.json-123")
	land := wk.TaskFiles.Land
	wk.TaskFiles.Land = func(user, message string, tasks []string, l storage.Landing) (storage.Landed, error) {
		if len(l.Writes) > 0 && strings.Contains(message, "market") {
			return storage.Landed{}, fmt.Errorf("gitstore: write 0, %q: open %s: no space left on device", l.Writes[0].Rel, temp)
		}
		return land(user, message, tasks, l)
	}
	err := call("rename_task_list", jsonobj.Obj{"list": json.RawMessage(`"shop"`), "new_name": json.RawMessage(`"market"`)})
	if err == nil || err.Error() != savedNotCommitted {
		t.Errorf("the tool: %v", err)
	}
}

// A page write by an assistant whose commit fails says the same words as
// a task write's, not git's or the store's text.
func TestAPageWriteNotCommittedSaysTheTaskWritesWords(t *testing.T) {
	wk := wikitest.ImportOpWiki(t)
	call := func(tool string, args jsonobj.Obj) error {
		_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), tool, args)
		return err
	}
	wk.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit {
			return fmt.Errorf("git commit in %s failed", wk.Cfg.Data)
		}
		return nil
	}
	err := call("append_to_page", jsonobj.Obj{"slug": json.RawMessage(`"index"`), "content": json.RawMessage(`"More."`)})
	if err == nil || err.Error() != savedNotCommitted {
		t.Errorf("the tool: %v", err)
	}
}

// A page write by an assistant refused part way, nothing changed (a text
// not in git yet that couldn't be committed first), says what it left,
// not the commit's error, which names the wiki's folder on the server.
func TestAPageWriteRefusedPartWaySaysNoPath(t *testing.T) {
	wk := wikitest.ImportOpWiki(t)
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "index.md"), []byte("# Home\n\nOnly on disk.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit {
			return fmt.Errorf("git commit in %s failed", wk.Cfg.Data)
		}
		return nil
	}
	_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "append_to_page",
		jsonobj.Obj{"slug": json.RawMessage(`"index"`), "content": json.RawMessage(`"More."`)})
	if err == nil || strings.Contains(err.Error(), wk.Cfg.Data) || err.Error() == savedNotCommitted {
		t.Errorf("the tool: %v", err)
	}
}
