// The pages that embed a list (ListPages): read of the pages' meta and of
// the task lists alike.

package content

import (
	"sort"
	"strings"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
)

// ListPages: the pages with an embed of the list the request's user names
// ref that the request may show, A–Z by title (the Backlinks of
// /tasks?list=).
func (cn *Content) ListPages(rq *shared.Req, ref string) []pagefiles.PageRef {
	lists := cn.TaskListsFor(rq)
	list, ok := tasksyntax.ResolveList(ref, lists)
	var out []pagefiles.PageRef
	for _, p := range cn.MetaPages(rq) {
		if !ok || cn.HiddenPage(rq, p.Slug) {
			continue
		}
		e := cn.MetaAt(rq.Context(), p.Slug, p.At)
		for _, r := range e.Refs {
			name := tasksyntax.CleanList(r.Name)
			if r.Kind != "tasks" || name == "" {
				continue
			}
			if shown, ok := cn.ListOnPage(name, p.Slug, lists); ok && shown.Ref == list.Ref {
				out = append(out, pagefiles.PageRef{Slug: p.Slug, Title: e.Title})
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}
