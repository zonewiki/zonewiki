// Helpers of content's tests whose files moved to the packages they
// test (internal/tasks, internal/pages), kept here for the tests that stay.

package content

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// heldBy: a copy of a task in a space's task file, and whose file it is.
type heldBy struct {
	owner access.Owner
	task  *access.Task
}

// membersWiki: a wiki whose users are in groups every way there is: alice
// in two (dev, ops) and, as dev is part of it, in product; bob in design
// and so in product; carol in dev but disabled; dana an admin in none; vera
// a viewer in ops; and the group old, which nobody is in.
func membersWiki(t *testing.T) *Content {
	t.Helper()
	cn := testContent(t, nil)
	withGroups(t, cn, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["vera"].Role = people.RoleViewer
	cn.Settings().Users["carol"].Disabled = true
	return cn
}

// taskDisk: what the wiki's folder holds of tasks: the copies of each
// task in the task files, by id (each run's wiki has its own ids:
// partWikiRun's ids say which is which); whose _tasks/files/<id>/ is there, by
// id.
type taskDisk struct {
	tasks map[string][]heldBy
	files map[string][]access.Owner
}

func (d taskDisk) in(id string, owner access.Owner) bool {
	return slices.ContainsFunc(d.tasks[id], func(h heldBy) bool { return h.owner == owner })
}
