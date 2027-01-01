// The page /guide-proposals (docs/spec/users.md, Confirming it in the
// browser): the changes of guides that assistants proposed, each with whose
// assistant, when, what it said of it and the whole change as lines of
// source, and Confirm and Dismiss, for who writes the guide; and the line
// on a guide's own page that one waits (guideWaits). Which wait for whom,
// and every check of the two, is the operations' (pages/guideproposals.go).

package web

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/textmerge"
)

func (sv *Server) guideProposalsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /guide-proposals", sv.guideProposalsRoute)
	mux.HandleFunc("POST /guide-proposals/confirm", sv.confirmGuideRoute)
	mux.HandleFunc("POST /guide-proposals/dismiss", sv.dismissGuideRoute)
}

// guideProposalsView: the page (guide_proposals.html).
type guideProposalsView struct {
	view
	Done, DonePage string // what the change before did, and to which guide; "" for none
	Error          string // why it was refused, in the operation's words
	Waiting        []guideProposalRow
	Unread         []pages.UnreadGuideProposal
	BreadcrumbHTML template.HTML
}

// guideProposalRow: a proposal as the page shows it. Whatever an assistant
// chose is in ShownParts, so what doesn't show is seen there too.
type guideProposalRow struct {
	ID, Page, Who string
	New           bool   // there was no page: it makes one
	By            string // who may confirm it, in words
	Changes       []guideChangeRow
	Older         int    // how many changes before those are no longer kept
	Undrawn       bool   // the change isn't drawn, as Why says: the page reads so, or is too large
	Why           string // why it can't be confirmed, "" where it can
	Lines         []proposedLine
}

// guideChangeRow: one change a proposal is made of.
type guideChangeRow struct {
	Summary, Source, Via []mdtext.ShownPart
	When                 string
}

// proposedLine: a line of the change: its class, its sign ("+", "-" or a
// blank), its text, and whether no line break ends it.
type proposedLine struct {
	Class, Sign string
	Parts       []mdtext.ShownPart
	Unended     bool
}

// proposedLines: every line of both texts, the ones kept too
// (textmerge.DiffLines): who confirms agrees to the whole page.
func proposedLines(now, text string) []proposedLine {
	classes := map[textmerge.Change]string{textmerge.Kept: "diff-ctx", textmerge.Removed: "diff-del", textmerge.Added: "diff-add"}
	var out []proposedLine
	for _, l := range textmerge.DiffLines(now, text) {
		out = append(out, proposedLine{classes[l.Change], string(rune(l.Change)), mdtext.ShownParts(l.Text), l.Unended})
	}
	return out
}

// guideProposalRowOf: w as rq's user is shown it: what its assistant said of
// it without the names of places they don't see, as in the history.
func (sv *Server) guideProposalRowOf(rq *shared.Req, w pages.WaitingGuide) guideProposalRow {
	row := guideProposalRow{ID: w.ID, Page: w.Page, Who: w.Who, New: w.New, Older: w.Older, By: sv.wk.Access.GuideConfirmedBy(w.Page)}
	for _, c := range w.Changes {
		c = sv.wk.Pages.GuideChangeTold(rq.User, w.Page, c)
		row.Changes = append(row.Changes, guideChangeRow{
			Summary: mdtext.ShownParts(c.Summary),
			Source:  mdtext.ShownParts(c.Source),
			Via:     mdtext.ShownParts(c.Via),
			When:    c.At.In(sv.wk.Store.Zone()).Format("2006-01-02 15:04"),
		})
	}
	if rf, ok := refusal.RefusalOf(w.Refused); ok {
		row.Why, row.Undrawn = rf.Text(), rf.Kind == refusal.RefusedUnchanged || rf.Kind == refusal.RefusedTooLarge
	} else if w.Refused != nil {
		row.Why = sv.withoutDataPath(w.Refused)
	}
	if !row.Undrawn {
		row.Lines = proposedLines(w.Now, w.Text)
	}
	return row
}

// guideProposalsDone: what the change before did to the guide slug, from a
// fixed set, and only to who writes that guide (a link can't make the page
// say anything else).
func (sv *Server) guideProposalsDone(user access.Asker, did, slug string) string {
	if sv.wk.Access.GuideConfirmedBy(slug) == "" || !sv.wk.Access.CanWrite(user, slug) {
		return ""
	}
	return map[string]string{
		"confirmed": "Confirmed: the change is in the guide now.",
		"already":   "The guide read so already: nothing was written, and the change no longer waits.",
		"dismissed": "Dismissed: the change no longer waits, and the guide stays as it is.",
	}[did]
}

func (sv *Server) guideProposalsRoute(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sv.showGuideProposals(w, r, http.StatusOK, &guideProposalsView{Done: sv.guideProposalsDone(userOf(r), q.Get("done"), q.Get("page")), DonePage: q.Get("page")})
}

// showGuideProposals answers with the page, v saying what was done or
// refused: 404 to who confirms no change of any guide (ConfirmsGuides), and
// in sharing mode, whose screen others watch. What can't be looked for is
// an error, never "none waits".
func (sv *Server) showGuideProposals(w http.ResponseWriter, r *http.Request, status int, v *guideProposalsView) {
	rq := sv.newReq(r)
	waiting, unread, err := sv.wk.Pages.WaitingGuides(rq.User)
	if rq.Sharing || len(waiting)+len(unread) == 0 && !sv.wk.Access.ConfirmsGuides(rq.User) {
		if err != nil {
			oplog.Logf("%s %s: answered as where none waits: %v", r.Method, r.URL.Path, err)
		}
		http.NotFound(w, r)
		return
	}
	if err != nil {
		partUnread(w, r, err, strings.TrimSpace(v.Error+" Whether changes of guides wait can't be told."))
		return
	}
	for _, p := range waiting {
		v.Waiting = append(v.Waiting, sv.guideProposalRowOf(rq, p))
	}
	v.Unread = unread
	v.BreadcrumbHTML = sv.builtInBreadcrumb(rq, "/guide-proposals", "Proposed changes", "/guide-proposals", "")
	sv.page(w, rq, status, "guide_proposals.html", "Proposed changes of guides", shell{}, v)
}

// confirmGuideRoute: POST /guide-proposals/confirm: the proposal of the
// form's id written to its guide.
func (sv *Server) confirmGuideRoute(w http.ResponseWriter, r *http.Request) {
	sv.answerGuideProposal(w, r, func(ph shared.PagesHeld) (did, slug string, err error) {
		slug, already, err := sv.wk.Pages.ConfirmGuideOp(ph, userOf(r), r.PostFormValue("id"))
		if already {
			return "already", slug, err
		}
		return "confirmed", slug, err
	})
}

// dismissGuideRoute: POST /guide-proposals/dismiss: the proposal of the
// form's id taken away, or, without one, the one of who for page that
// can't be read.
func (sv *Server) dismissGuideRoute(w http.ResponseWriter, r *http.Request) {
	sv.answerGuideProposal(w, r, func(ph shared.PagesHeld) (did, slug string, err error) {
		who, slug, id := r.PostFormValue("who"), r.PostFormValue("page"), r.PostFormValue("id")
		if id != "" {
			p, err := sv.wk.Pages.WaitingGuideByID(userOf(r), id)
			if err != nil {
				return "", "", err
			}
			who, slug = p.Who, p.Page
		}
		return "dismissed", slug, sv.wk.Pages.DismissGuideOp(ph, userOf(r), who, slug, id)
	})
}

// answerGuideProposal: op, Confirm or Dismiss of a change of the guide slug,
// under the page lock, the form read before it, and then the page again,
// saying what it did, or what refused it, with what still waits: drawn with
// the lock let go, as the changes may take seconds to draw.
func (sv *Server) answerGuideProposal(w http.ResponseWriter, r *http.Request, op func(ph shared.PagesHeld) (did, slug string, err error)) {
	if sharingOn(r) {
		http.NotFound(w, r)
		return
	}
	if !formRead(w, r) {
		return
	}
	var did, slug string
	var err error
	sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { did, slug, err = op(ph) })
	if rf, ok := refusal.RefusalOf(err); ok {
		sv.showGuideProposals(w, r, refusalStatus(rf.Kind), &guideProposalsView{Error: rf.Text()})
		return
	} else if err != nil {
		if !sv.wk.Access.ConfirmsGuides(userOf(r)) { // as where none waits
			oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
			http.NotFound(w, r)
			return
		}
		writeFailed(w, r, err)
		return
	}
	http.Redirect(w, r, "/guide-proposals?"+url.Values{"done": {did}, "page": {slug}}.Encode(), http.StatusSeeOther)
}

// guideWaits: what the page slug says of changes proposed to it, there or
// not (guide_waits), to who may confirm them: Waits, or Unread where that
// can't be told. Both false for everyone else, for a page that is no such
// guide, and in sharing mode.
func (sv *Server) guideWaits(rq *shared.Req, slug string) (g guideWaitsView) {
	if rq.Sharing || sv.wk.Access.GuideConfirmedBy(slug) == "" || !sv.wk.Access.CanWrite(rq.User, slug) {
		return g
	}
	waiting, unread, err := sv.wk.Pages.WaitingGuides(rq.User)
	if err != nil {
		oplog.Logf("page %s: whether a change of it waits can't be told: %v", slug, err)
		return guideWaitsView{Unread: true}
	}
	for _, p := range waiting {
		g.Waits = g.Waits || strings.EqualFold(p.Page, slug)
	}
	for _, p := range unread {
		g.Waits = g.Waits || strings.EqualFold(p.Page, slug)
	}
	return g
}

// guideWaitsView: guideWaits' answer.
type guideWaitsView struct{ Waits, Unread bool }
