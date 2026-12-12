package wiki

import (
	"reflect"
	"testing"
)

// A wiki's hook is start's taskWritten, which hands the write to news's
// handler (News.TaskWritten), from NewWiki on: a hook that tells no one
// would pass every test above, since they replace it.
// It compares the methods, not their receivers: Go shares one wrapper per
// method, so a hook bound to another Wiki would pass too.
func TestAWikisTaskHookIsNewsHandler(t *testing.T) {
	t.Parallel()
	wk, _ := configWiki(t, "")
	if wk.Hooks.TaskWritten == nil || reflect.ValueOf(wk.Hooks.TaskWritten).Pointer() != reflect.ValueOf(wk.taskWritten).Pointer() {
		t.Fatal("NewWiki's TaskWritten is not start's taskWritten, which hands it to news: a task write would tell no one")
	}
}
