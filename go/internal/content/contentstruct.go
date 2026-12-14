// The wiki's pages and tasks (content: the type that works on both): the
// type Content, which embeds the pages (Pages), the tasks (Tasks) and what
// both rest on (Shared), and New, which makes it on a store.

package content

import (
	"zonewiki/internal/access"
	"zonewiki/internal/embeds"
	"zonewiki/internal/store"
)

// Content is a wiki's pages and tasks: the pages (Pages), the tasks
// (Tasks) and what both rest on (Shared), one Shared for both, embedded
// here as well, so that a name of shared, the store or access is found at
// its shallowest and is never ambiguous. Made by New, embedded in Wiki,
// and handed on as a pointer, never copied: its locks are its own.
type Content struct {
	*Shared
	*Pages
	*Tasks
}

// New: the content of a wiki on st, which keeps nothing yet, telling
// the layers above through hooks, with its access layer on st, whose two
// hooks are content's (catchUpTasks, carryTaskFiles); it panics on a hook
// that is nil, which would tell no one. The tasks' catch-up is bound here:
// access calls it only on a write, which none of the constructors makes,
// so cn.Tasks is set before its first call.
func New(st *store.Store, hooks Hooks) *Content {
	if hooks.TaskWritten == nil {
		panic("content.New: Hooks.TaskWritten is nil")
	}
	cn := &Content{}
	cn.Shared = newShared(st)
	cn.Tasks = newTasks(cn.Shared, hooks)
	cn.Pages = newPages(cn.Shared, embeds.Of(cn.taskKinds()...))
	cn.Access = access.NewAccess(st, func(paths []string) error { return cn.catchUpTasks(paths) }, cn.carryTaskFiles)
	return cn
}

// NewIn: the content of a new store of the empty folder dir (store.NewIn:
// pages as page files, settings as the settings file, the store's hooks
// committed, settingsSwapped and settingsTaken), made as New makes it; content's own tests
// make theirs with it (testContent), as the wiki's make theirs with
// NewWikiIn.
func NewIn(dir string, pages map[string]string, settings string, committed func(store.Commit), settingsSwapped func(), settingsTaken func(old, s *store.Settings), hooks Hooks) (*Content, error) {
	st, err := store.NewIn(dir, pages, settings, committed, settingsSwapped, settingsTaken)
	if err != nil {
		return nil, err
	}
	return New(st, hooks), nil
}
