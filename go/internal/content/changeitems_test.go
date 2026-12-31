package content

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// The row's link to the other side of a page's move across stores: none
// where there is none, the new page where it moved away, the old name's
// history where it came here.
func TestChangeItemsAcrossItem(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	for _, c := range []struct {
		a    history.MovedAcross
		want history.ChangeItem
	}{
		{history.MovedAcross{}, history.ChangeItem{}},
		{history.MovedAcross{Away: true}, history.ChangeItem{}},
		{history.MovedAcross{Slug: "dev/garden", Away: true}, history.ChangeItem{Label: "dev/garden", Href: mdtext.PathURL("page", "dev/garden")}},
		{history.MovedAcross{Slug: "garden"}, history.ChangeItem{Label: "garden", Href: mdtext.PathURL("history", "garden")}},
	} {
		if got := cn.AcrossItem(c.a); got != c.want {
			t.Errorf("%+v: %+v, want %+v", c.a, got, c.want)
		}
	}
}

// changeItemsLabels: the items' labels, a task's with its id after "#".
func changeItemsLabels(items []history.ChangeItem) []string {
	var out []string
	for _, it := range items {
		if it.Task != "" {
			out = append(out, it.Label+"#"+it.Task)
		} else {
			out = append(out, it.Label)
		}
	}
	return out
}

// What a commit changed, each once: a page by its slug with its diff's
// link, an upload by its path with none, the other side of a move across
// stores; of its task files, the tasks named that the reader sees, by
// title, and "Tasks" where it names none the reader sees, "other tasks"
// beside them where it changed more than it names or one is gone for
// good; a task the reader doesn't see adds nothing.
func TestChangeItemsOfACommit(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	sha := storage.VersionAt{ID: "c1"}
	tasks := layouttest.TasksFile(layouttest.Main)
	up := layouttest.Uploads(layouttest.Main, "u.png")
	ct := history.ChangedTasks{Items: map[string]history.ChangeItem{"t1": {Label: "Sow beans", Href: "/tasks?task=t1&view=open", Task: "t1"}}, Gone: map[string]bool{"t9": true}}
	entry := func(files []string, named []string, more int) history.LogEntry {
		e := history.LogEntry{Sha: sha, Files: files}
		e.Tasks, e.MoreTasks = named, more
		return e
	}
	items := cn.ChangeItems(history.LogEntry{Sha: sha, Files: []string{"main/garden.md", up, "main/garden.md"}, Across: history.MovedAcross{Slug: "dev/garden", Away: true}}, ct)
	want := []history.ChangeItem{
		{Label: "main/garden", Href: mdtext.PathURL("diff", "main/garden") + "/c1"},
		{Label: up},
		{Label: "dev/garden", Href: mdtext.PathURL("page", "dev/garden")},
	}
	if !slices.Equal(items, want) {
		t.Errorf("pages and files: %+v, want %+v", items, want)
	}
	for _, c := range []struct {
		what  string
		named []string
		more  int
		want  []string
	}{
		{"none named", nil, 0, []string{"Tasks"}},
		{"one seen", []string{"t1"}, 0, []string{"Sow beans#t1"}},
		{"one seen, more changed", []string{"t1"}, 2, []string{"Sow beans#t1", "other tasks"}},
		{"one seen, one gone", []string{"t1", "t9"}, 0, []string{"Sow beans#t1", "other tasks"}},
		{"one unseen alone", []string{"t5"}, 0, []string{"Tasks"}},
		{"one seen, one unseen", []string{"t5", "t1"}, 0, []string{"Sow beans#t1"}},
	} {
		items := cn.ChangeItems(entry([]string{tasks}, c.named, c.more), ct)
		if got := changeItemsLabels(items); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
		for _, it := range items {
			if it.Task != "" && !strings.Contains(it.Href, "task="+it.Task) || it.Task == "" && it.Href != "/tasks" {
				t.Errorf("%s: %+v, want the task's link, or /tasks", c.what, it)
			}
		}
	}
}

// Of two spaces' tasks of one id a commit's row links the copy it names, by its
// space; to who sees one alone by the bare id, saying nothing of the other.
func TestChangeItemsLinkTheCopyTheyName(t *testing.T) {
	t.Parallel()
	const id = "0a1b2c3d-0000-4000-8000-0000000000f1"
	cn := testContent(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
	for owner, title := range map[access.Owner]string{taskmodel.SharedOwner(): "Main's", taskmodel.UserOwner("alice"): "Alice's"} {
		rel, err := filepath.Rel(cn.Cfg.Data, cn.TaskFiles.OpenPath(owner))
		if err != nil {
			t.Fatal(err)
		}
		accesstest.PutFile(t, cn.Access, filepath.ToSlash(rel), []byte(`[{"id":"`+id+`","title":"`+title+`","created_by":"alice","created_at":"2026-01-01T00:00:00Z"}]`))
	}
	entry := history.LogEntry{Files: []string{layouttest.TasksFile(layouttest.Main)}, Tasks: []string{id}}
	for who, named := range map[string]map[string]string{"alice": {"Main's": id + "@main", "Alice's": id + "@~/alice/home"}, "bob": {"Main's": id}} {
		items := cn.ChangeItems(entry, cn.TasksOfChanges(access.AsUser(who), []history.LogEntry{entry}, false))
		if len(items) != 1 || named[items[0].Label] == "" || !strings.Contains(items[0].Href, "task="+url.QueryEscape(named[items[0].Label])+"&") ||
			items[0].Task != id[:8]+strings.TrimPrefix(named[items[0].Label], id) {
			t.Errorf("%s: %+v, want the link and the short name of the copy of %v", who, items, named)
		}
	}
}

// Of the files a reader is shown, the watched list sees the pages they
// watch (by name, or under a watched folder) alone, and of those what
// the reader is shown: not another file, not a page watched nowhere.
func TestChangeItemsWatchedSee(t *testing.T) {
	t.Parallel()
	hidden := map[string]bool{"notes/secret.md": true}
	shown := func(sha, path string) bool { return sha == "c1" && !hidden[path] }
	see := watchedSee(shared.Watched{Watch: map[string]int64{"garden": 1, "notes/": 2}}, shown)
	for _, c := range []struct {
		sha, path string
		want      bool
	}{
		{"c1", "garden.md", true},
		{"c1", "notes/plan.md", true},
		{"c1", "notes/secret.md", false},
		{"c2", "garden.md", false},
		{"c1", "shed.md", false},
		{"c1", "garden", false},
		{"c1", "notes/u.png", false},
	} {
		if got := see(c.sha, c.path); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.sha, c.path, got, c.want)
		}
	}
}

// UserNames: the wiki's users sorted by name; none without users.
func TestChangeItemsUserNames(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	accesstest.Users(t, cn.Access)
	if names := cn.UserNames(); names != nil {
		t.Errorf("%q, want none", names)
	}
	accesstest.Users(t, cn.Access, "carol", "alice", "bob")
	if names := cn.UserNames(); !slices.Equal(names, []string{"alice", "bob", "carol"}) {
		t.Errorf("%q, want alice, bob, carol", names)
	}
}

// A task file that changed between a write's reads is said as the
// conflict "tasks changed meanwhile", wrapped or not; any other error is
// kept as it is.
func TestChangeItemsTasksChangedMeanwhile(t *testing.T) {
	t.Parallel()
	for _, err := range []error{taskfiles.ErrChanged, fmt.Errorf("plan: %w", taskfiles.ErrChanged)} {
		if got := tasksChangedMeanwhile(err); got != errTasksChangedMeanwhile {
			t.Errorf("%v: %v, want the conflict", err, got)
		}
	}
	other := errors.New("disk full")
	if got := tasksChangedMeanwhile(other); got != other {
		t.Errorf("%v, want the error as it is", got)
	}
	if got := tasksChangedMeanwhile(nil); got != nil {
		t.Errorf("%v, want none", got)
	}
}
