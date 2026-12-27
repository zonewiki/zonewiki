package tasks

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
)

// Task files edited by hand while Zonewiki was down: a shared task in no
// list, one in another folder than its list's, two of one id, another
// format, and one that can't be parsed. A start, and one after it, leave
// each byte for byte, as they do the mark Zonewiki 0.10.0 wrote; who sees
// them has every task, and no one else a private one. The next write files
// what it reads and loses none.
func TestHandEditedTaskFilesWaitForTheNextWriteOnEveryStore(t *testing.T) {
	onEachStore(t, func(t *testing.T) {
		tk := importOpContent(t)
		ph := sharedtest.HoldPages(t, tk)
		mustList(t, ph, tk, "alice", "shop", false)
		shared, hers := taskmodel.SharedOwner(), taskmodel.UserOwner("alice")
		files := map[string]string{
			tk.TaskFiles.OpenPath(shared):                     `[{"title":"Stray","id":"stray"},{"list":"shop","title":"Milk","id":"milk"}]`,
			tk.TaskFiles.PathIn(shared, "shop", "tasks.json"): `[{"id":"two","title":"One","list":"shop"},{"id":"two","title":"Other","list":"shop"}]`,
			tk.TaskFiles.PathIn(hers, "broken", "tasks.json"): `[{"id":"half"`,
			tk.TaskFiles.OpenPath(hers):                       `[{"title":"Diary","id":"diary"}]`,
		}
		for path, text := range files {
			accesstest.ByHandAt(t, tk.Access, path, text)
		}
		mark := tk.StatePath("tasks-checked")
		const left = "2 users=true head=0123456789abcdef0123456789abcdef01234567@main\n"
		if err := os.WriteFile(mark, []byte(left), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, start := range []string{"a start", "the next one"} {
			tk.TaskFiles.ForgetParsed()
			tk.CommitLeftTaskFiles()
			tk.FileEndedMonths()
			for path, text := range files {
				if got := accesstest.File(t, tk.Access, path); got != text {
					t.Errorf("%s wrote %s: %s", start, accesstest.Rel(tk.Access, path), got)
				}
			}
			if b, err := os.ReadFile(mark); err != nil || string(b) != left {
				t.Errorf("%s: 0.10.0's mark: %q, %v", start, b, err)
			}
			alice, bob := openByID(tk, "alice"), openByID(tk, "bob")
			for _, id := range []string{"stray", "milk", "two"} {
				if alice[id] == nil || bob[id] == nil {
					t.Errorf("%s: %s: alice has %v, bob %v", start, id, alice[id], bob[id])
				}
			}
			if alice["diary"] == nil || bob["diary"] != nil {
				t.Errorf("%s: alice's own task: she has %v, bob %v", start, alice["diary"], bob["diary"])
			}
		}
		found := taskRecordsByID(tk) // what search goes by
		for _, id := range []string{"stray", "milk", "two", "diary"} {
			if found[id] == nil {
				t.Errorf("search has no %s", id)
			}
		}
		set := jsonobj.Obj{}
		set.Set("list", "shop")
		if _, err := tk.UpdateTask(access.AsUser("alice"), "stray", set, ""); err == nil {
			t.Error("alice's write beside her file that can't be parsed goes on")
		}
		if _, err := tk.UpdateTask(access.AsUser("bob"), "stray", set, ""); err != nil {
			t.Fatal(err)
		}
		shop := accesstest.File(t, tk.Access, tk.TaskFiles.PathIn(shared, "shop", "tasks.json"))
		for _, id := range []string{"stray", "milk", "two"} {
			if strings.Count(shop, `"id": "`+id+`"`) != 1 {
				t.Errorf("%s isn't once in shop's file after a write:\n%s", id, shop)
			}
		}
		for _, path := range []string{tk.TaskFiles.OpenPath(hers), tk.TaskFiles.PathIn(hers, "broken", "tasks.json")} {
			if got := accesstest.File(t, tk.Access, path); got != files[path] {
				t.Errorf("bob's write changed %s: %s", accesstest.Rel(tk.Access, path), got)
			}
		}
	})
}
