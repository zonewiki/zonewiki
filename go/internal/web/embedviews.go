// The web's half of the embeds (design: Render is the web's half): a view
// per kind of the wiki's registry (embeds.Kinds), which renderMd and
// renderNotes run around markdown. A view masks its embeds with tokens
// markdown leaves alone and injects their HTML after it; the embeds of a
// page are worked out together, so a view takes the whole text, not one
// embed at a time. The kinds' patterns are the registry's: the web keeps no
// copy of the syntax of an embed.

package web

import (
	"regexp"
	"zonewiki/internal/embeds"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
)

// viewSite: the page rendered ("" none) and whether its embeds get the
// settings dialog (the text is that page's as its file has it).
type viewSite struct {
	Page     string
	Settings bool
}

// embedView: the web's view of one kind of embed.
type embedView interface {
	// Kind: the name of the kind it shows (embeds.Kind.Name).
	Kind() string
	// Mask: text (code masked) with each embed swapped for a token markdown
	// leaves alone, and what Inject needs.
	Mask(rq *shared.Req, text string, at viewSite) (masked string, state any)
	// Tokens: Mask's text, token by token the same (so a heading has the
	// id the page gives it), for who renders nothing: no embed is worked
	// out. without: words of that text with the tokens taken out.
	Tokens(rq *shared.Req, text string) (masked string, without func(words string) string)
	// Inject: the rendered HTML with the tokens swapped for the embeds' HTML.
	Inject(rq *shared.Req, html string, state any) string
	// TOC: the side column's headings, where an embed stands in one.
	TOC(rq *shared.Req, toc []render.TOCEntry, state any)
}

// kindView: a view and whether its kind is read in a task's notes and
// comments too (embeds.Kind.Inline).
type kindView struct {
	embedView
	inline bool
}

// viewsOf: the views of the kinds of ks, in their order: [[tasks: …]]'s
// (tasksView), [[task:…]]'s (taskView). It panics on a kind with no view,
// so that no kind is half there: its embeds would be read by search and
// moved with a page, and shown as text.
func (sv *Server) viewsOf(ks *embeds.Kinds) []kindView {
	var out []kindView
	for _, k := range ks.All() {
		var v embedView
		switch k.Name() {
		case "tasks":
			sv.tasksRE = k.Pattern()
			v = tasksView{sv}
		case "task":
			sv.taskRefMaskedRE = regexp.MustCompile(taskRefTokenAlt + "|" + k.Pattern().String())
			v = taskView{sv}
		default:
			panic("web: no view of the kind of embed " + k.Name())
		}
		out = append(out, kindView{v, k.Inline()})
	}
	return out
}

// viewState: what one view's Mask left for its Inject.
type viewState struct {
	view  embedView
	state any
}

// maskEmbeds: text (code masked) through each view's Mask, in the kinds'
// order; inline: only the views of kinds read in a task's notes.
func (sv *Server) maskEmbeds(rq *shared.Req, text string, at viewSite, inline bool) (string, []viewState) {
	var states []viewState
	for _, v := range sv.views {
		if inline && !v.inline {
			continue
		}
		var state any
		text, state = v.Mask(rq, text, at)
		states = append(states, viewState{v.embedView, state})
	}
	return text, states
}

// embedTokens: maskEmbeds' text for a page, by each view's Tokens, and
// what takes all their tokens out of its words again.
func (sv *Server) embedTokens(rq *shared.Req, text string) (masked string, without func(words string) string) {
	without = func(words string) string { return words }
	for _, v := range sv.views {
		before := without
		masked, own := v.Tokens(rq, text)
		text, without = masked, func(words string) string { return before(own(words)) }
	}
	return text, without
}

// injectEmbeds: the rendered HTML through each view's Inject, the last
// kind's first, and its TOC where toc is wanted: a later Inject scans what
// an earlier one put in (the order is renderMd's of old, so a page renders
// byte for byte as it did).
func (sv *Server) injectEmbeds(rq *shared.Req, html string, states []viewState, toc *[]render.TOCEntry) string {
	for i := len(states) - 1; i >= 0; i-- {
		s := states[i]
		html = s.view.Inject(rq, html, s.state)
		if toc != nil {
			s.view.TOC(rq, *toc, s.state)
		}
	}
	return html
}

// tasksView: [[tasks: …]], a list's view (processTasksEmbeds,
// injectTasksEmbeds); it stands in no heading.
type tasksView struct{ sv *Server }

// Kind: "tasks".
func (tasksView) Kind() string { return "tasks" }

// Mask: each [[tasks: …]] as a placeholder (processTasksEmbeds), and the
// embeds' HTML; a visitor's text without them.
func (v tasksView) Mask(rq *shared.Req, text string, at viewSite) (string, any) {
	return v.sv.processTasksEmbeds(rq, text, at.Page, at.Settings)
}

// Tokens: the placeholders (maskTasksEmbeds), the last taken out first
// (injectTasksEmbeds).
func (v tasksView) Tokens(rq *shared.Req, text string) (string, func(string) string) {
	masked, written := v.sv.maskTasksEmbeds(rq, text)
	none := make([]tasksEmbed, len(written))
	for i := range none {
		none[i].placeholder = tasksPlaceholderOf(i)
	}
	return masked, func(words string) string { return injectTasksEmbeds(words, none) }
}

// Inject: the placeholders as the embeds' HTML (injectTasksEmbeds).
func (tasksView) Inject(_ *shared.Req, html string, state any) string {
	if embeds, _ := state.([]tasksEmbed); len(embeds) > 0 {
		return injectTasksEmbeds(html, embeds)
	}
	return html
}

// TOC: nothing: a list stands in no heading.
func (tasksView) TOC(*shared.Req, []render.TOCEntry, any) {}

// taskView: [[task:…]], one task as a chip (maskTaskRefs, injectTaskRefs),
// its title in a heading's label (tocTaskRefs).
type taskView struct{ sv *Server }

// Kind: "task".
func (taskView) Kind() string { return "task" }

// Mask: each [[task:…]] as a token (maskTaskRefs), and the references.
func (v taskView) Mask(_ *shared.Req, text string, _ viewSite) (string, any) {
	return v.sv.maskTaskRefs(text)
}

// Tokens: the tokens (maskTaskRefs), all taken out, one the text itself
// has too.
func (v taskView) Tokens(_ *shared.Req, text string) (string, func(string) string) {
	masked, _ := v.sv.maskTaskRefs(text)
	return masked, func(words string) string { return taskRefTokenRE.ReplaceAllString(words, "") }
}

// Inject: the tokens as the tasks' chips (injectTaskRefs).
func (v taskView) Inject(rq *shared.Req, html string, state any) string {
	refs, _ := state.([]string)
	return v.sv.injectTaskRefs(rq, html, refs)
}

// TOC: a heading's [[task:…]] as its task's title (tocTaskRefs).
func (v taskView) TOC(rq *shared.Req, toc []render.TOCEntry, state any) {
	refs, _ := state.([]string)
	v.sv.tocTaskRefs(rq, toc, refs)
}
