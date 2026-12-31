package taskfiles

import (
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// A task as new in the files of two lists, as a list's rename killed
// beside lists.json leaves it, is read on the list lists.json has,
// whichever of the two comes first in the folder: by a reader, open and
// closed, and by a write, which drops the other file. Where lists.json has
// neither or can't be read, the first by name. A copy whose history goes on
// from the other's is the later state whatever the times say (the clock set
// back before a list's delete, killed before the old list's file was written).
func TestATaskInTwoFilesIsOnTheListThatIsThere(t *testing.T) {
	const made, came = `{"at":"2026-06-01T09:30","event":"created","by":"alice"}`, `{"at":"2026-06-01T08:30","event":"listed","by":"alice"}`
	for name, c := range map[string]struct{ lists, ahead, board, want string }{
		"the first is there":                        {`{"lists":[{"name":"ahead"}]}`, made, made, "ahead"},
		"the second is there":                       {`{"lists":[{"name":"board"}]}`, made, made, "board"},
		"neither is there":                          {`{"lists":[{"name":"other"}]}`, made, made, "ahead"},
		"lists.json unread":                         {`{"lists":`, made, made, "ahead"},
		"it came to the second, the clock set back": {`{"lists":[{"name":"board"}]}`, made, made + "," + came, "board"},
		"it came to the first, the clock set back":  {`{"lists":[{"name":"ahead"}]}`, made + "," + came, made, "ahead"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStore(t)
			f.put(t, "main/_tasks/lists.json", c.lists)
			now := f.Now().UTC().Format("2006-01-02T15:04:05Z")
			for list, history := range map[string]string{"ahead": c.ahead, "board": c.board} {
				f.put(t, "main/_tasks/lists/"+list+"/tasks.json", `[{"id":"o1","title":"Open","list":"`+list+`","history":[`+history+`]}]`)
				f.put(t, "main/_tasks/lists/"+list+"/closed.json", `[{"id":"c1","title":"Closed","list":"`+list+`","completed":true,"completed_at":"`+now+`","history":[`+history+`]}]`)
			}
			f.ForgetParsed()
			user := asker.User("")
			open, closed, err := f.ReadAllStrict(user)
			if err != nil {
				t.Fatal(err)
			}
			for door, tasks := range map[string][]*Task{"Open": f.Open(user), "strict open": open, "strict closed": closed,
				"RecentClosed": tasksRead(f.RecentClosed(user, func(*Task) bool { return true }))} {
				if len(tasks) != 1 || tasks[0].List != c.want {
					t.Errorf("%s: %v, want one task on %s", door, tasks, c.want)
				}
			}
			strict, all, err := f.readOwnerStrict(taskmodel.SharedOwner())
			if err != nil || len(strict) != 1 || len(all) != 1 || strict[0].List != c.want || all[0].List != c.want {
				t.Errorf("for a write: %v, %v, %v; want each once on %s", strict, all, err, c.want)
			}
		})
	}
}
