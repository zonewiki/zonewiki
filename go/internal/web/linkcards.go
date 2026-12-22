// The short answers a link's preview card is made of (docs/spec/routes.md):
// a page's, GET /api/page-preview/<slug>?card=1, and a task's, GET
// /api/tasks/{id}/card. Plain text alone, nothing rendered. Who may see the
// page is asked by its route before (apiPagePreview), the task by the tasks
// (WholeTaskByID).

package web

import (
	"net/http"
	"path"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
)

// cardTextMax: how much text a card shows, in characters.
const cardTextMax = 300

// pageCard: the card of the page slug, whose text content the asker of rq
// was let read (apiPagePreview): {title, where, text, section, changed},
// those left out that it has none of. text: the page's tldr, else its first
// paragraph; where a heading has the id section, that section's first
// paragraph alone, and its heading as section.
func (sv *Server) pageCard(rq *shared.Req, slug, content, section string) M {
	title, where := mdtext.PageTitle(content, slug), []string{}
	for _, c := range sv.folderCrumbs(rq, path.Dir(slug)) {
		where = append(where, c.Label)
	}
	card := M{"title": title, "where": where}
	heading, text := "", ""
	if section != "" {
		heading, text = sv.openingOf(content, section)
	}
	if heading != "" {
		card["section"] = heading
	} else if meta, _ := mdtext.ParseFrontmatter(content); strings.TrimSpace(meta.Tldr) != "" {
		text = meta.Tldr
	} else {
		_, text = sv.openingOf(content, "")
	}
	if text = cutText(text); text != "" {
		card["text"] = text
	}
	if changed, _ := sv.lastChanged(slug, sv.wk.Access.PagePathKey(slug), title); changed != nil {
		card["changed"] = changed.Rel
	}
	return card
}

// apiTaskCard: the card of the task with exactly the id in the path: {title,
// state (open, done, wontdo), list (as its chip names it), text (its notes'
// first paragraph), due, start, closed, today (days, "" for none), comments
// (how many)}. One 404 for a task that isn't there, one the asker doesn't
// see, one whose file can't be read and, in sharing mode, one not for
// sharing (tasksyntax.ForSharing).
func (sv *Server) apiTaskCard(w http.ResponseWriter, r *http.Request) error {
	rq := sv.newReq(r)
	t, lists := sv.wk.Tasks.WholeTaskByID(rq.Who(), r.PathValue("id")), sv.wk.Tasks.TaskLists(rq.Who())
	if t == nil || rq.Sharing && !tasksyntax.ForSharing(t, lists) {
		http.NotFound(w, r)
		return nil
	}
	state := "open"
	switch {
	case t.IsOpen():
	case t.WontDo:
		state = "wontdo"
	default:
		state = "done"
	}
	_, text := sv.openingOf(t.Description, "")
	writeJSON(w, http.StatusOK, M{"title": mdtext.PlainTaskTitle(t.Title), "state": state, "list": tasksyntax.TaskListRef(t, lists),
		"text": cutText(text), "due": t.DueDate, "start": t.StartDate, "closed": mdtext.RunePrefix(t.ClosedAt, 10),
		"today": tasksyntax.IsoDay(sv.wk.Tasks.Today()), "comments": len(t.Comments)})
	return nil
}

// openingOf: render.Opening of a text as it is kept, a page's or a task's
// notes: without its frontmatter and its title line, as a page is drawn (so
// a heading has the id it has there), and without its embeds, whose ids and
// lists' names are no words of its reader's.
func (sv *Server) openingOf(text, anchor string) (heading, words string) {
	_, body := mdtext.ParseFrontmatter(mdtext.StripH1(text))
	masked, stash := mdtext.MaskCode(body)
	return render.Opening(mdtext.UnmaskCode(sv.wk.Pages.Kinds.Strip(masked, nil), stash), anchor)
}

// cutText: text on one line, whole up to cardTextMax characters; a longer
// one cut at the last space that leaves room for the "…", in the middle of
// a word where it has none.
func cutText(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	r := []rune(text)
	if len(r) <= cardTextMax {
		return text
	}
	cut := string(r[:cardTextMax]) // its last space is at 299 characters at most
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		return cut[:i] + "…"
	}
	return string(r[:cardTextMax-1]) + "…"
}
