package tasks

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// A delete of a task its user didn't make and whose space they don't own is
// refused, alone or among several, and nothing of it is deleted.
func TestADeleteOfAnothersTaskDeletesNone(t *testing.T) {
	const own = "0a1b2c3d-0000-4000-8000-0000000000b7"
	garden, bob := taskmodel.SpaceOwner("garden"), access.AsUser("bob")
	cn := sameIDWiki(t, nil)
	storeTasksByHand(t, cn, cn.TaskFiles.PathIn(garden, "beds", "tasks.json"),
		&access.Task{ID: own, Title: "Bob's", List: "beds", Owner: garden, CreatedBy: "bob"},
		&access.Task{ID: sameIDWritten, Title: "Alice's", List: "beds", Owner: garden, CreatedBy: "alice"})
	held := func() string {
		open, _, err := cn.TaskFiles.OwnerTasksStrict(garden)
		if err != nil {
			t.Fatal(err)
		}
		var titles []string
		for _, x := range open {
			titles = append(titles, x.Title)
		}
		return strings.Join(titles, ", ")
	}
	several := func(ids ...string) error {
		cn.TaskFiles.Lock()
		defer cn.TaskFiles.Unlock()
		return cn.DeleteTasksLocked(bob, tasklogic.IDSet(ids), "Delete tasks")
	}
	if err := cn.DeleteTask(bob, sameIDWritten, "Delete a task"); !errors.Is(err, tasklogic.ErrNotYours) {
		t.Errorf("one: answered %v", err)
	}
	if err := several(own, sameIDWritten); !errors.Is(err, tasklogic.ErrNotYours) {
		t.Errorf("several: answered %v", err)
	}
	if got := held(); got != "Bob's, Alice's" {
		t.Errorf("garden holds %q", got)
	}
	if err := several(own); err != nil || held() != "Alice's" {
		t.Errorf("bob's own: answered %v, garden holds %q", err, held())
	}
}
