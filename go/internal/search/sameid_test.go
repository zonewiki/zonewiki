package search_test

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
)

// Two owners' tasks of one id are each found by their own words and their
// own meaning, by their own user: neither is ranked by the other's text.
func TestTwoOwnersTasksOfAnIDAreEachFoundByTheirOwnMeaning(t *testing.T) {
	wk := testSearch(t, nil)
	searchWithUsers(t, wk, "alice", "bob")
	hers := searchNewTask(t, wk, "alice", "Fix the car", true)
	his := searchNewTask(t, wk, "bob", "New bed", true)
	r := taskRecordsByID(wk)[his.ID]
	task := r.WholeTask()
	task.ID = hers.ID
	text, err := taskmodel.Encode([]*access.Task{task})
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := wk.WikiRel(r.Path())
	searchByHand(t, wk, rel, &text)
	x, err := wk.SemanticForTest(`{"name":"fake:concepts","model_name":"fake","concepts":{"car":0,"golf":0,"bed":1,"sleep":1},"dim":2,"task_min_score":0.5}`)
	if err != nil {
		t.Fatal(err)
	}
	x.Sync()
	wk.Search.Semantic = x
	for _, c := range []struct{ user, query, want string }{
		{"alice", "car", "[Task] Fix the car"}, {"bob", "bed", "[Task] New bed"},
		{"alice", "golf", "[Task] Fix the car"}, {"bob", "sleep", "[Task] New bed"},
		{"alice", "sleep", ""}, {"bob", "golf", ""},
	} {
		var got []string
		for _, d := range wk.Retrieve(&shared.Req{User: access.AsUser(c.user)}, c.query, 10, "", false) {
			got = append(got, d.Title)
		}
		if titles := strings.Join(got, ", "); titles != c.want {
			t.Errorf("%s searches %q: %q, want %q", c.user, c.query, titles, c.want)
		}
	}
}
