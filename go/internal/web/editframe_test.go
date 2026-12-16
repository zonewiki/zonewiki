package web

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// editFrameChip: the count of the breadcrumb's backlinks chip in body, ""
// without one.
func editFrameChip(body string) string {
	if m := regexp.MustCompile(`class="bl-count">← (\d+)<`).FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}

// The editor's frame (frameEditor) shows its user no more than the view
// does: Bob's private page that links to the shared page x is in neither
// the view's nor the editor's rails or chip for Alice, who sees the shared
// page y that links there in both; Bob sees his page in both. The editor
// has no Commit in its meta row, and its own ⋯ menu. A viewer, who reads x,
// gets no editor and no frame.
func TestEditFrameShowsWhatTheViewShows(t *testing.T) {
	wk := wikitest.New(t, map[string]string{
		"x":                     "# X\n\nShared.\n",
		"y":                     "# Y\n\nSee [[x]].\n",
		"spaces/~/bob/moonbeam": "# Moonbeam plan\n\nSee [[x]].\n",
		"spaces/~/bob/index":    "# Bob\n",
		"spaces/~/alice/index":  "# Alice\n",
		"spaces/~/carol/index":  "# Carol\n",
	})
	wikitest.WithUsers(t, wk, "alice", "bob", "carol")
	wk.Store.Settings().Users["carol"].Role = people.RoleViewer
	for _, c := range []struct {
		who, chip string
		sees      bool
	}{{"alice", "1", false}, {"bob", "2", true}} {
		view, edit := team15aGet(t, wk, c.who, "/page/x"), team15aGet(t, wk, c.who, "/edit/x")
		if view.Code != http.StatusOK || edit.Code != http.StatusOK {
			t.Fatalf("%s: view %d, edit %d", c.who, view.Code, edit.Code)
		}
		for name, body := range map[string]string{"view": view.Body.String(), "edit": edit.Body.String()} {
			if !strings.Contains(body, `href="/page/y"`) {
				t.Errorf("%s's %s: no backlink from y", c.who, name)
			}
			if strings.Contains(body, "Moonbeam") != c.sees {
				t.Errorf("%s's %s: Bob's page shown %v", c.who, name, !c.sees)
			}
			if got := editFrameChip(body); got != c.chip {
				t.Errorf("%s's %s: chip %q, want %q", c.who, name, got, c.chip)
			}
		}
		b := edit.Body.String()
		if strings.Contains(b, "commit-file-form") {
			t.Errorf("%s's editor has Commit", c.who)
		}
		// The ⋯ is the editor's: the switch, Rename… and Delete…, coming
		// back to the editor; none of the view's other items or dialogs.
		for _, want := range []string{`id="editor-switch-item"`, `data-action="rename"`, `data-action="delete"`, `name="from" value="edit"`, `id="page-delete-dialog"`} {
			if !strings.Contains(b, want) {
				t.Errorf("%s's editor menu: no %s", c.who, want)
			}
		}
		for _, not := range []string{`data-action="print"`, `href="/history/x"`, `id="present-btn"`, "menu-watch", `data-action="tell"`, `data-action="privacy"`, `value="page"`} {
			if strings.Contains(b, not) {
				t.Errorf("%s's editor menu has the view's %s", c.who, not)
			}
		}
	}
	if v := team15aGet(t, wk, "carol", "/page/x"); v.Code != http.StatusOK {
		t.Fatalf("carol's view: %d", v.Code)
	}
	edit := team15aGet(t, wk, "carol", "/edit/x")
	if edit.Code != http.StatusForbidden {
		t.Errorf("carol's editor: %d", edit.Code)
	}
	if b := edit.Body.String(); strings.Contains(b, `href="/page/y"`) || strings.Contains(b, "bl-count") || strings.Contains(b, "editor-textarea") {
		t.Error("carol's refused editor shows a frame or the editor")
	}
}
