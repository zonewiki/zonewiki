// The pages that embed a list (ListPages): read of the pages' meta and of
// the task lists alike.

package content

import (
	"slices"
	"zonewiki/internal/embeds"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
)

// ListPages: the pages with an embed of the list the request's user names
// ref that the request may show, A–Z by title (the Backlinks of
// /tasks?list=); unread and err as ShownWith has them.
func (cn *Content) ListPages(rq *shared.Req, ref string) (out []pagefiles.PageRef, unread, err error) {
	lists := cn.TaskListsFor(rq)
	list, ok := tasksyntax.ResolveList(ref, lists)
	if !ok {
		return nil, nil, nil
	}
	return cn.ShownWith(rq, "", func(slug string, e pagefiles.PageMetaEntry) bool {
		return slices.ContainsFunc(e.Refs, func(r embeds.Ref) bool {
			name := tasksyntax.CleanList(r.Name)
			if r.Kind != "tasks" || name == "" {
				return false
			}
			shown, ok := cn.ListOnPage(name, slug, lists)
			return ok && shown.Ref == list.Ref
		})
	})
}
