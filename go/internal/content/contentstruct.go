// The wiki's pages and tasks (content: the type that works on both): the
// type Content, which embeds the pages (Pages), the tasks (Tasks) and what
// both rest on (Shared), and New, which makes it on a store.

package content

import (
	"zonewiki/internal/embeds"
	"zonewiki/internal/pages"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
)

// Content is a wiki's pages and tasks: the pages (Pages), the tasks
// (Tasks) and what both rest on (Shared), one Shared for both, embedded
// here as well, so that a name of shared, the store or access is found at
// its shallowest and is never ambiguous. Made by New, held by Wiki as its
// field Content, and handed on as a pointer, never copied: its locks are its own.
// Open to search, news and spaces, which hold the wiki's one beside it.
//
//zone:door search news spaces
type Content struct {
	*shared.Shared
	*pages.Pages
	*tasks.Tasks
}

// New: the content of a wiki on st, which keeps nothing yet, telling
// the layers above through hooks, with its access layer on st, whose two
// hooks are the tasks' (CatchUpTasks) and shared's (carryTaskFiles); it panics on a hook
// that is nil, which would tell no one. The tasks' catch-up is bound here:
// access calls it only on a write, which none of the constructors makes,
// so cn.Tasks is set before its first call.
// Only the wiki makes its one: a second would have Pages, Shared and Tasks
// of its own, with their caches and locks, beside the wiki's.
func New(st *store.Store, hooks tasks.Hooks) *Content {
	if hooks.TaskWritten == nil {
		panic("content.New: Hooks.TaskWritten is nil")
	}
	cn := &Content{}
	cn.Shared = shared.New(st, func(paths []string) error { return cn.Tasks.CatchUpTasks(paths) })
	cn.Tasks = tasks.New(cn.Shared, hooks)
	cn.Pages = pages.New(cn.Shared, embeds.Of(cn.Tasks.TaskKinds()...))
	return cn
}

// NewIn: the content of a new store of the empty folder dir (store.NewIn:
// pages as page files, settings as the settings file, the store's hooks
// committed, settingsTaken and homesMade), made as New makes it; content's own tests
// make theirs with it (testContent), as the wiki's make theirs with
// NewWikiIn.
// Open to the tests of search, news and spaces, whose test wikis rest on it.
//
//zone:door search_test news_test spaces_test
func NewIn(dir string, pages map[string]string, settings string, committed func(store.Commit), settingsTaken func(old, s *store.Settings), homesMade func(), hooks tasks.Hooks) (*Content, error) {
	st, err := store.NewIn(dir, pages, settings, committed, settingsTaken, homesMade)
	if err != nil {
		return nil, err
	}
	return New(st, hooks), nil
}
