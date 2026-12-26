package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// uploadClaimAsk: the status and the words of who's upload of late.txt
// for the task id, with the form's further fields kv.
func uploadClaimAsk(wk *wiki.Wiki, who, id string, kv ...string) (int, string) {
	w := httptest.NewRecorder()
	web(wk).apiUpload(w, uploadHrefsRequest(who, "late.txt", append([]string{"task", id}, kv...)...))
	return w.Code, strings.TrimSpace(w.Body.String())
}

// An upload claims an id no task has only where it says that the task is
// new. Any other is refused as for a task its sender doesn't see, in the
// same words for an id no task ever had, a deleted task's and one in a
// space they aren't in; so an import still brings a deleted task back,
// whoever uploaded to it.
func TestAnUploadToADeletedTaskClaimsNoId(t *testing.T) {
	t.Parallel()
	const never = "0a1b2c3d-0000-4000-8000-0000000000e3"
	for _, who := range []string{"alice", "bob"} { // bob deletes the task
		t.Run(who, func(t *testing.T) {
			wk, ids := unreadSpaceTasks(t)
			var id string
			wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { id = wikitest.NewTask(ph, t, wk, "bob", "Plan", false).ID })
			if w := unreadSpaceAsk(t, wk, "bob", "DELETE", "/api/tasks/"+id, ""); w.Code != http.StatusNoContent {
				t.Fatalf("the delete: %d %s", w.Code, w.Body)
			}
			unseen := map[string]string{"a deleted task": id, "no task's id": never}
			if who == "alice" {
				unseen["a task of a space she isn't in"] = ids.dev
			}
			for what, id := range unseen {
				for _, more := range [][]string{nil, {"unique", "1"}, {"overwrite", "1"}, {"new", "0"}} {
					if code, said := uploadClaimAsk(wk, who, id, more...); code != http.StatusNotFound || said != "No such task" {
						t.Errorf("%s, %v: %d %q", what, more, code, said)
					}
				}
			}
			w := unreadSpaceAsk(t, wk, "bob", "POST", "/api/tasks/import", `{"file":[{"id":"`+id+`","title":"Plan"}],"list":"team"}`)
			if w.Code != http.StatusOK || wk.Tasks.TaskFiles.Find(id) == nil {
				t.Errorf("the deleted task imported: %d %s", w.Code, w.Body)
			}
		})
	}
}

// A new task's dialog says so: its first file claims the id, which then
// takes its sender's files without the word too, and nobody else's with it.
func TestAnUploadForANewTaskClaimsItsId(t *testing.T) {
	t.Parallel()
	const id = "0a1b2c3d-0000-4000-8000-0000000000e4"
	wk, _ := unreadSpaceTasks(t)
	for _, c := range []struct {
		who  string
		kv   []string
		want int
	}{
		{"alice", []string{"new", "1"}, http.StatusOK},
		{"alice", []string{"unique", "1"}, http.StatusOK},
		{"bob", []string{"new", "1"}, http.StatusNotFound},
		{"bob", nil, http.StatusNotFound},
	} {
		if code, said := uploadClaimAsk(wk, c.who, id, c.kv...); code != c.want {
			t.Errorf("%s, %v: %d %q, want %d", c.who, c.kv, code, said, c.want)
		}
	}
}

// An upload the store refuses as its sender only reads the task's space
// (the task moved there while the upload waited) says why, which names the
// space; on a shared screen without it, in the words of the route's own
// look.
func TestAWaitingUploadsRefusalNamesNoSpaceOnASharedScreen(t *testing.T) {
	t.Parallel()
	wk, _ := unreadSpaceTasks(t)
	wikitest.FileSettings(t, wk)
	alice := access.AsUser("alice")
	if _, err := wk.Spaces.MakeSpaceOp(access.AsUser("bob"), "secretlab", "", []people.SpaceEntry{{Who: "alice", Role: people.SpaceReads}}); err != nil {
		t.Fatal(err)
	}
	var id string
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("bob"), "bench", false, false, "secretlab", ""); err != nil {
			t.Fatal(err)
		}
		id = wikitest.NewTask(ph, t, wk, "bob", "Plan", false, "list", "secretlab/bench").ID
	})
	for sharing, want := range map[bool]string{false: "You can read secretlab but not change it", true: "You can't add a file there."} {
		r := uploadHrefsRequest("alice", "late.txt", "task", id)
		if sharing {
			r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
		}
		w := httptest.NewRecorder()
		stored := web(wk).saveUpload(w, r, "late.txt", func(ph shared.PagesHeld, via commitwords.Subject) error {
			return wk.Pages.StoreUpload(ph, alice, place.PlaceOfTask(id), "late.txt", strings.NewReader("late"), via, shared.UploadSeen{})
		})
		if said := w.Body.String(); stored || w.Code != http.StatusForbidden || !strings.HasPrefix(said, want) || sharing && strings.Contains(said, "secretlab") {
			t.Errorf("sharing %v: %v %d %q, want %q", sharing, stored, w.Code, said, want)
		}
	}
}
