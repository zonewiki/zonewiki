package tasks

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
)

// underLockWrite: alice's write of the task id with the fields in raw.
func underLockWrite(cn *Tasks, id, raw string) (*access.Task, error) {
	data, _ := jsonobj.As[jsonobj.Obj](json.RawMessage(raw))
	return cn.UpdateTask(access.AsUser("alice"), id, data, "")
}

// A write's add_tags and remove_tags change the tags the task has as the
// write reads it, on each store: several at once, with TagTasks among
// them, lose none.
func TestTaskWritesAtOnceKeepEveryTagOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		alice := access.AsUser("alice")
		data, _ := jsonobj.As[jsonobj.Obj](json.RawMessage(`{"title": "Report", "tags": ["Old", "gone"]}`))
		task, err := cn.CreateTask(alice, data, "Add")
		if err != nil {
			t.Fatal(err)
		}
		var writes sync.WaitGroup
		for i := range 4 {
			writes.Go(func() {
				if _, err := underLockWrite(cn, task.ID, fmt.Sprintf(`{"add_tags": ["#a%d", "old"], "remove_tags": ["GONE"]}`, i)); err != nil {
					t.Error(err)
				}
			})
			writes.Go(func() {
				if _, _, err := cn.TagTasks(alice, []string{task.ID}, []string{fmt.Sprint("b", i)}, nil, "Tag", nil); err != nil {
					t.Error(err)
				}
			})
		}
		writes.Wait()
		_, _, now, err := cn.findForWriteLocked(alice, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		has := " " + strings.Join(now.Tags, " ") + " "
		for _, tag := range strings.Fields("Old a0 a1 a2 a3 b0 b1 b2 b3") {
			if !strings.Contains(has, " "+tag+" ") {
				t.Errorf("%s is lost: %v", tag, now.Tags)
			}
		}
		if len(now.Tags) != 9 {
			t.Errorf("tags %v", now.Tags)
		}
		for _, k := range []string{"add_tags", "remove_tags"} {
			if _, err := underLockWrite(cn, task.ID, `{"title": "Other", "`+k+`": 5}`); err == nil || !strings.Contains(err.Error(), k) {
				t.Errorf("%s no list: %v", k, err)
			}
		}
		if _, _, now, _ = cn.findForWriteLocked(alice, task.ID); now.Title != "Report" {
			t.Errorf("a refused write wrote the title %q", now.Title)
		}
	})
}
