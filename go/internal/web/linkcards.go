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

// noCard starts the answer of a request for a card, the refusals too: kept
// by no browser or proxy, as it differs by who asks. true: answered, with
// the 404 of what isn't there: in sharing mode nothing has a card, asked
// before anything of the page or task is.
func noCard(w http.ResponseWriter, r *http.Request, rq *shared.Req) bool {
	w.Header().Set("Cache-Control", "no-store")
	if rq.Sharing {
		http.NotFound(w, r)
	}
	return rq.Sharing
}

// pageCard: the card of the page slug, whose text content the asker of rq
// was let read (apiPagePreview): {title, where, sign, text, section,
// changed}, those left out that it has none of. sign: its space's, the first
// of where's (PlaceSign). text: the page's tldr, else its first
// paragraph; where a heading has the id section, that section's first
// paragraph alone, and its heading's words as section.
func (sv *Server) pageCard(rq *shared.Req, slug, content, section string) M {
	title, where, crumbs := mdtext.PageTitle(content, slug), []string{}, sv.folderCrumbs(rq, path.Dir(slug))
	for _, c := range crumbs {
		where = append(where, c.Label)
	}
	card := M{"title": title, "where": where}
	if len(crumbs) > 0 && crumbs[0].Sign != "" {
		card["sign"] = crumbs[0].Sign
	}
	heading, text, found := sv.openingOf(rq, content, section)
	if meta, _ := mdtext.ParseFrontmatter(content); section == "" || !found {
		if strings.TrimSpace(meta.Tldr) != "" {
			text = meta.Tldr
		} else if !found {
			_, text, _ = sv.openingOf(rq, content, "")
		}
	}
	if heading != "" {
		card["section"] = heading
	}
	if text = cutText(text); text != "" {
		card["text"] = text
	}
	if changed, _, _ := sv.lastChanged(slug, sv.wk.Access.PagePathKey(slug), title); changed != nil {
		card["changed"] = changed.Rel
	}
	return card
}

// apiTaskCard: the card of the task with exactly the id in the path: {title,
// state (open, done, wontdo), list (as its chip names it), text (its notes'
// first paragraph), due, start, closed, today (days, "" for none), comments
// (how many)}. One 404 for a task that isn't there, one the asker doesn't
// see, one whose file can't be read and, in sharing mode, any (noCard).
func (sv *Server) apiTaskCard(w http.ResponseWriter, r *http.Request) error {
	rq := sv.newReq(r)
	if noCard(w, r, rq) {
		return nil
	}
	t := sv.wk.Tasks.WholeTaskByID(rq.Who(), r.PathValue("id"))
	if t == nil {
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
	_, text, _ := sv.openingOf(rq, t.Description, "")
	writeJSON(w, http.StatusOK, M{"title": mdtext.PlainTaskTitle(t.Title), "state": state, "list": tasksyntax.TaskListRef(t, sv.wk.Tasks.TaskLists(rq.Who())),
		"text": cutText(text), "due": t.DueDate, "start": t.StartDate, "closed": mdtext.RunePrefix(t.ClosedAt, 10),
		"today": tasksyntax.IsoDay(sv.wk.Tasks.Today()), "comments": len(t.Comments)})
	return nil
}

// openingOf: render.Opening of a text as it is kept, a page's or a task's
// notes: read as renderMd reads a page, without its frontmatter and its
// title line and with its embeds as their tokens (embedTokens), so a heading
// has the id it has there; the tokens are then left out, since an embed's
// ids and lists' names are no words of its reader's.
func (sv *Server) openingOf(rq *shared.Req, text, anchor string) (heading, words string, found bool) {
	_, body := mdtext.ParseFrontmatter(mdtext.StripH1(text))
	masked, stash := mdtext.MaskCode(body)
	masked, without := sv.embedTokens(rq, masked)
	return render.Opening(mdtext.UnmaskCode(render.EscapeWikilinkPipes(masked), stash), anchor, without)
}

// cutText: text on one line, whole up to cardTextMax characters; a longer
// one cut to that with its "…": at the last space where that keeps half of
// it or more, else in the middle of a word (a text written without spaces,
// a long address).
func cutText(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	r := []rune(text)
	if len(r) <= cardTextMax {
		return text
	}
	cut := cardTextMax - 1
	for i := cut; i >= cardTextMax/2; i-- {
		if r[i] == ' ' {
			cut = i
			break
		}
	}
	return string(r[:cut]) + "…"
}
