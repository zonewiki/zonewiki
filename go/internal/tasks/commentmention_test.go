package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
)

// mentionedIn: whom the task's history in its file says was mentioned, the
// oldest first.
func mentionedIn(cn *Tasks, id string) []string {
	var out []string
	for _, e := range cn.TaskFiles.Find(id).History {
		if e.Event == "mentioned" {
			out = append(out, e.By+" "+e.To)
		}
	}
	return out
}

// An edit of a comment tells who it names now and the text before didn't,
// once, and never who wrote it; the hook gets it as an edit. A name taken out
// in one edit and written again in a later one is a new one, as in a
// description, which goes through the same texts here.
func TestACommentsEditTellsWhoItNamesNow(t *testing.T) {
	t.Parallel()
	cn, got := taskWrittenContent(t)
	carol := access.AsUser("carol")
	add := func(description string) string {
		data := jsonobj.Obj{}
		for k, v := range map[string]string{"title": "Offer", "list": "team", "assignee": "bob", "description": description} {
			data.Set(k, v)
		}
		task, err := cn.CreateTask(carol, data, "Create task")
		if err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	id, described := add(""), add("Sent")
	commented, err := cn.AddComment(carol, id, "Sent", "Comment")
	if err != nil {
		t.Fatal(err)
	}
	cid := commented.Comments[0].ID
	for _, step := range []struct {
		text  string
		named []string
	}{
		{"Sent, @bob, says @carol", []string{"bob"}},
		{"Sent, @bob, says @carol", nil},
		{"Sent today, @bob and @alice", []string{"alice"}},
		{"Sent today, `@bob`", nil},
		{"Sent today, @bob", []string{"bob"}},
	} {
		*got = nil
		task, err := cn.EditComment(carol, id, cid, nil, " "+step.text+"\r\n")
		if err != nil {
			t.Fatal(err)
		}
		want := []TaskWrite{{By: "carol", Task: task, Named: step.named, Comment: step.text, Commented: true, Edited: true}}
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("%q: the hook got %+v, want %+v", step.text, *got, want)
		}
		text, _ := json.Marshal(step.text)
		if _, err := cn.UpdateTask(carol, described, jsonobj.Obj{"description": text}, ""); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"carol bob", "carol alice", "carol bob"}
	if a, b := mentionedIn(cn, id), mentionedIn(cn, described); !reflect.DeepEqual(a, want) || !reflect.DeepEqual(b, want) {
		t.Errorf("mentioned by the comment %q, by the description %q, want %q", a, b, want)
	}
}

// Who doesn't see the task (carol) is not told by an edit either; a refused
// edit tells no one and logs nothing, nor does a comment's delete or its undo.
func TestACommentsEditTellsNoOneItMayNot(t *testing.T) {
	cn := undoCommentWiki(t)
	var got []TaskWrite
	cn.hooks.TaskWritten = func(w ...TaskWrite) { got = append(got, w...) }
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	older := "Older"
	if _, err := cn.EditComment(bob, sameIDWritten, "c2", &older, "@alice"); !storetest.RefusedWith(err, refusal.RefusedConflict) {
		t.Error("a conflict:", err)
	}
	if _, err := cn.EditComment(bob, sameIDWritten, "c1", nil, "@alice"); !errors.Is(err, errNotYourComment) {
		t.Error("another's:", err)
	}
	if named := mentionedIn(cn, sameIDWritten); len(got) != 0 || named != nil {
		t.Fatalf("refused, and told: %+v, %q", got, named)
	}
	if _, err := cn.EditComment(bob, sameIDWritten, "c2", nil, "@carol @alice"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0].Named, []string{"alice"}) {
		t.Errorf("told %+v, want alice alone", got)
	}
	if news := cn.NewsAll(cn.TaskFiles.Find(sameIDWritten), alice); len(news) == 0 || news[len(news)-1].Kind != "mention" || news[len(news)-1].By != "bob" {
		t.Errorf("alice's news: %+v", news)
	}
	undeleteComment(t, cn, alice, sameIDWritten, "c2")
	for _, w := range got[1:] {
		if w.Named != nil || w.Commented {
			t.Errorf("a delete undone tells %+v", w)
		}
	}
	if named := mentionedIn(cn, sameIDWritten); !reflect.DeepEqual(named, []string{"bob alice"}) {
		t.Errorf("mentioned: %q", named)
	}
}

// An edit whose write fails, or is taken back or put back in part, tells no
// one (one only not committed does:
// TestATaskWriteTellsWhereOnlyItsCommitFailed).
func TestACommentsEditNotWrittenTellsNoOne(t *testing.T) {
	for name, failed := range map[string]error{
		"not written":        errors.New("no space left on device"),
		"taken back in part": pagefiles.NotCommitted(fmt.Errorf("%w: %w", storage.ErrNotCommitted, storage.ErrTakeBack)),
		"put back in part":   pagefiles.NotCommitted(fmt.Errorf("%w: %w", storage.ErrNotCommitted, storage.ErrPutBack)),
	} {
		t.Run(name, func(t *testing.T) {
			cn := undoCommentWiki(t)
			told := 0
			cn.hooks.TaskWritten = func(...TaskWrite) { told++ }
			cn.TaskFiles.Land = func(string, commitwords.Subject, taskfiles.PartWords, taskfiles.Touches, storage.Landing) (storage.Landed, error) {
				return storage.Landed{}, failed
			}
			if _, err := cn.EditComment(access.AsUser("bob"), sameIDWritten, "c2", nil, "@alice"); err == nil {
				t.Fatal("the write went through")
			}
			if told != 0 || mentionedIn(cn, sameIDWritten) != nil {
				t.Errorf("not written, and told %d times, or in the file", told)
			}
		})
	}
}
