package access

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// taskMoveStopped: m1's move to dev killed with its intent written, its
// first part then placed in dev and not committed, as a kill before its
// commit leaves it.
func taskMoveStopped(t *testing.T) *Access {
	t.Helper()
	ac := taskMove4g1Access(t)
	var text string
	ac.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepIntent {
			text = *l.Writes[0].Text
			return errors.New("killed")
		}
		return nil
	}
	if err := taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves"); err == nil {
		t.Fatal("the stopped move answers no error")
	}
	ac.Steps = nil
	path := filepath.Join(ac.Cfg.Data, "dev", "_tasks", "tasks.json")
	mustDo(t, os.MkdirAll(filepath.Dir(path), 0o755))
	mustDo(t, os.WriteFile(path, []byte(text), 0o644))
	if taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json") != "m1" {
		t.Fatalf("dev's file %q, want m1 placed", text)
	}
	return ac
}

// taskMoveStoppedReads: the tasks who reads, as "id owner title", sorted.
func taskMoveStoppedReads(ac *Access, who string) []string {
	var out []string
	for _, x := range ac.TaskFiles.Open(AsUser(who)) {
		out = append(out, x.ID+" "+x.Owner.String()+" "+x.Title)
	}
	slices.Sort(out)
	return out
}

// m1 edited by hand in main after such a stop: the start hides no copy.
// Alice reads the edit and dev's text, bob the edit, as before the start,
// and a write of another task of main's file keeps it, the record too.
func TestTaskMoveStoppedKeepsAHandEdit(t *testing.T) {
	ac := taskMoveStopped(t)
	path := filepath.Join(ac.Cfg.Data, "main", "_tasks", "tasks.json")
	b, err := os.ReadFile(path)
	mustDo(t, err)
	mustDo(t, os.WriteFile(path, []byte(strings.Replace(string(b), "Moves", "Edited by hand", 1)), 0o644))
	shared, dev := taskmodel.SharedOwner().String(), taskmodel.SpaceOwner("dev").String()
	check := func(when, s1 string) {
		t.Helper()
		bob := []string{"m1 " + shared + " Edited by hand", "s1 " + shared + " " + s1}
		alice := append([]string{"m1 " + dev + " Moves"}, bob...)
		slices.Sort(alice)
		for who, want := range map[string][]string{"alice": alice, "bob": bob} {
			if got := taskMoveStoppedReads(ac, who); !slices.Equal(got, want) {
				t.Errorf("%s: %s reads %q, want %q", when, who, got, want)
			}
		}
		if es := taskMove4g1Intents(t, ac); len(es) != 1 {
			t.Errorf("%s: intents %v, want the move's", when, es)
		}
	}
	check("before the start", "Stays")
	taskMove4g3Start(t, ac)
	check("after the start", "Stays")
	taskMove4g3Edit(t, ac, "Stays, retitled")
	check("after a write of s1", "Stays, retitled")
}

// dev closed after such a stop: m1 isn't moved into it, alice and bob read
// it in main.
func TestTaskMoveStoppedStaysOutOfAClosedSpace(t *testing.T) {
	ac := taskMoveStopped(t)
	writeSpaceFile(t, ac, "dev", "members = @dev:writes\nended = private\n")
	taskMove4g3Start(t, ac)
	want := "m1 " + taskmodel.SharedOwner().String() + " Moves"
	for _, who := range []string{"alice", "bob"} {
		if got := taskMoveStoppedReads(ac, who); !slices.Contains(got, want) {
			t.Errorf("%s reads %q, want %q among them", who, got, want)
		}
	}
	if es := taskMove4g1Intents(t, ac); len(es) != 1 {
		t.Errorf("intents %v, want the move's", es)
	}
}
