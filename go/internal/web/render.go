// A page's markdown to HTML: Zonewiki's directives
// (wikilinks, [[tasks:]], [[task:…]]) around the renderer
// (go/internal/render), and the HTML after
// it (task chips, task list embeds, the frontmatter block, sources).
// Server.markdown is the one way into the renderer.

package web

import (
	"cmp"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// wikilinker: render.Env.Wikilink for a render, [[Page]], [[Page|Label]],
// [[Page#Section]], [[#Section]] as links; to a missing page with class
// wikilink-missing, to a page hidden in sharing mode as its label only.
// slugs: the wiki's pages (nil: the request's, MayBeThere: a page that
// couldn't be listed is linked as one there, never as missing). f: where the text's links
// resolve from (place.ResolveLink: the written name where it is a page,
// else its slug); a link it names no page by (in a store per space a space
// no one's, a bare link from no space; the zero From) is its label alone.
// markFrom: the page the text is on, for what is marked ("" for none, a
// task's notes, a page's sources): a link to a missing page carries it as
// ?on=, for the editor's Did you mean (RelinkOp); on one of the user's own private pages, or
// a page of a group, a link to a missing page that would be shared is marked
// (wikilink-shared-new) and carries ?from=private or ?from=group:<name>, so
// the editor it opens warns that the new page is shared and names the page
// in that folder; a link to a page not every reader of this one sees (from a
// shared page to the user's private page or a group's, from a group's page
// to another group's) is marked (wikilink-private with a lock for a private
// target, wikilink-group with the people sign for a group's), since the others see it as
// plain text. A section's
// anchor is made from its code as written ([[Page#Run `make` now]]).
func (sv *Server) wikilinker(rq *shared.Req, slugs map[string]bool, f place.From, markFrom string) func(inner string) (open, label, close string) {
	isPage := func(rel string) bool { return slugs[rel] }
	if slugs == nil {
		of := rq
		if of == nil {
			of = &shared.Req{} // listed once for all the text's links
		}
		isPage = func(rel string) bool { return of.MayBeThere(sv.wk.Shared, rel) }
	}
	return func(inner string) (string, string, string) {
		page, section, label := mdtext.SplitWikilink(inner)
		anchor := ""
		if section != "" {
			anchor = "#" + html.EscapeString(render.SectionAnchor(section))
		}
		if page == "" {
			if anchor == "" {
				anchor = "#"
			}
			return `<a href="` + anchor + `" class="wikilink">`, label, `</a>`
		}
		slug, ok := place.ResolveLink(f, page, isPage)
		if !ok {
			return `<span class="wikilink-refused">`, label, `</span>`
		}
		if sv.wk.Pages.HiddenPage(rq, slug) {
			// Sharing mode: the words stay (they are this page's), the link goes.
			return `<span class="wikilink-hidden">`, label, `</span>`
		}
		css, query, title := "wikilink", "", ""
		target, source := sv.wk.Access.PlaceOf(slug), sv.wk.Access.PlaceOf(markFrom)
		if !isPage(slug) {
			css, query, title = sv.missingLink(page, slug, markFrom)
		} else if markFrom != "" && !sv.wk.Access.Within(source, target) {
			// Not every reader of this page sees the target: marked for who does.
			// the lock is what is the reader's alone, the people sign a group's.
			css, title = access.LinkMark(target)
		}
		return `<a href="` + mdtext.PathURL("page", slug) + query + anchor + `" class="` + css + `"` + title + `>`, label, `</a>`
	}
}

// missingLink: the class, query and title of a link (page as written) on
// the page from ("" none) to slug, a page that isn't there (wikilinker).
// It carries from as ?on=, so the new page's editor can offer pages of its
// name elsewhere (RelinkOp) and point this link there; a link from the top ([[/idea]]) carries
// none, the page it names on purpose (mdtext.TopLink). One on a page of a
// space of its own readers (not the main space's, nor the wiki's guide,
// which every user reads) to a shared page is written from the top, as a
// bare one is its own space's: marked, and it says where it was (?from=).
func (sv *Server) missingLink(page, slug, from string) (css, query, title string) {
	const missing = "wikilink wikilink-missing"
	source := sv.wk.Access.PlaceOf(from)
	if from != "" && !source.Shared() && !source.WikiGuide() && sv.wk.Access.PlaceOf(slug).Shared() {
		return missing + " wikilink-shared-new", "?from=" + access.NewFrom(source), ` title="Creates a shared page"`
	}
	if from != "" && !mdtext.TopLink(page) {
		query = "?on=" + url.QueryEscape(from)
	}
	return missing, query, ""
}

// markdown renders src with render.Markdown, for this wiki: a link to an
// upload written with spaces in it encoded first (EncodeUploadLinks; a
// name it can't tell from the text around it where spacedUploadThere, for
// rq's reader; none for no request), an
// image on another site loaded as the external-content setting says at
// that moment (render.Env.LoadsFrom), a problem told in the log
// (render.Env.Logf). env is the caller's, which keeps its own; inline as
// render.Markdown's.
func (sv *Server) markdown(rq *shared.Req, src string, env *render.Env, inline bool) string {
	e := *env
	e.LoadsFrom = func(host string) bool { return sv.wk.Store.Settings().LoadsFrom(host) }
	e.Logf = oplog.Logf
	var there func(string) bool
	if rq != nil {
		there = sv.spacedUploadThere(rq.Who(), env)
	}
	return render.Markdown(pagefiles.EncodeUploadLinks(src, there), &e, inline)
}

// spacedUploadThere: EncodeUploadLinks's exists for user's render with
// env: whether target, an upload's address or a link relative to the page
// (env.Uploads), names a file that is there, of a place user sees, so
// what a view makes a link says nothing of a file the reader can't open.
func (sv *Server) spacedUploadThere(user access.Asker, env *render.Env) func(target string) bool {
	return func(target string) bool {
		addr := target
		if !strings.HasPrefix(target, "/") {
			u, ok := "", env.Uploads != nil
			if ok {
				u, ok = env.Uploads(target)
			}
			if !ok {
				return false
			}
			addr = u
		}
		addr, _, _ = strings.Cut(addr, "?")
		addr, _, _ = strings.Cut(addr, "#")
		if plain, err := url.PathUnescape(addr); err == nil {
			addr = plain
		}
		p, file, ok := sv.wk.Shared.UploadFor(user, addr)
		if !ok || !sv.wk.Access.Sees(p, user) {
			return false
		}
		_, err := sv.wk.Shared.StatUpload(p, file)
		return err == nil
	}
}

// RenderOpts: what a page view adds to a render. EditSlug gives each ## and
// ### heading its ✎, SectionTasks (tasklogic.FindTaskBacklinks) a heading tasks link
// to its ☑ N chip.
type RenderOpts struct {
	Page               string // the page rendered, "" none: an embed's list=<name> is the list of that name as the page has it, its links are marked by where it is (a preview gets it as ?page=)
	HideTags, HideTldr bool
	EditSlug           string
	SectionKeys        []string // a key per section, for its ✎ link (render.SectionKeys)
	SectionTasks       []wiki.TaskLink
	HeadingIDs         render.HeadingIDs  // as data-pid in a preview (render.Env.HeadingIDs)
	TOC                *[]render.TOCEntry // where the ## and ### headings go, for the side column (railToc); nil: not wanted
	Links              *[]string          // where the page's link and image targets go, for its Files (pageFiles); nil: not wanted
	// Rel: the file whose text is rendered, as it was named at that version
	// ("dev/x.md"; a revision's the rel it had then), whose own
	// space's uploads its relative upload links name (uploadLinks); "": no
	// page's text, every relative link left as written. Not derived from
	// Page: a revision's text has a Rel and no Page (its rel then, not the
	// page's now), and the search's preview leaves Page out on purpose (no
	// embed of a list as the page has it) but resolves its links.
	Rel string
	// Frames: an uploaded HTML file is shown in its frame, its scripts
	// running (the page's own view); false: a link to it.
	Frames bool
	// Folder: the folder a text of no page is written into (an import's
	// report: where it imports), whose space its links resolve in where
	// there is neither Rel nor Page; "": no space's.
	Folder string
}

// renderMd renders a page's markdown: each kind's embeds masked by its view
// before markdown and injected after it (maskEmbeds, injectEmbeds); its
// links resolved from where o says (renderFrom).
func (sv *Server) renderMd(rq *shared.Req, text string, o RenderOpts) string {
	return sv.renderMdFrom(rq, text, o, renderFrom(o))
}

// renderMdFrom: renderMd with the text's links resolved from from: its
// wikilinks (wikilinker) and the hrefs refused (hrefRefuser).
func (sv *Server) renderMdFrom(rq *shared.Req, text string, o RenderOpts, from place.From) string {
	meta, text := mdtext.ParseFrontmatter(text)
	fmHTML := renderFrontmatterHTML(meta, !o.HideTags, !o.HideTldr)
	text, stash := mdtext.MaskCode(text)
	text, views := sv.maskEmbeds(rq, text, viewSite{Page: o.Page, Settings: o.EditSlug != "" && o.EditSlug == o.Page}, false)
	text = mdtext.UnmaskCode(render.EscapeWikilinkPipes(text), stash)
	env := &render.Env{EditSlug: o.EditSlug, SectionKeys: o.SectionKeys, SectionChips: sv.sectionTaskChips(rq, o.SectionTasks), Host: requestHost(rq),
		HeadingIDs: o.HeadingIDs, Wikilink: sv.wikilinker(rq, nil, from, o.Page), TOC: o.TOC, Links: o.Links, Reader: readerOf(rq), Uploads: sv.uploadLinks(o.Rel),
		Refuses: hrefRefuser(from)}
	if o.Frames {
		env.FileView = fileViewHref
	}
	if o.Page != "" { // on a page: who reads it is known
		env.Mention = sv.wk.News.MentionChips(rq, o.Page)
	}
	result := sv.injectEmbeds(rq, sv.markdown(rq, text, env, false), views, o.TOC)
	return fmHTML + result + sv.renderSourcesHTML(rq, meta.Sources, result, env, from)
}

// hrefRefuser: render.Env.Refuses for a text whose links resolve from
// from: place.RefusesHref's, asked whatever from is.
func hrefRefuser(from place.From) func(href string) bool {
	return func(href string) bool { return place.RefusesHref(from, href) }
}

// renderFrom: where the links of o's text resolve from:
// the page of its
// file (o.Rel, "dev/x.md"), else of its name (o.Page); else the space of
// o.Folder, at its top; else FromNowhere. The zero From for a page or
// folder no one's, which resolves nothing.
func renderFrom(o RenderOpts) place.From {
	switch {
	case o.Rel != "" || o.Page != "":
		f, _ := place.FromPage(cmp.Or(o.Rel, o.Page))
		return f
	case o.Folder != "":
		key, _, _ := place.StoreOf(path.Join(o.Folder, place.IndexPage))
		return place.FromSpace(key)
	}
	return place.FromNowhere()
}

// uploadLinks: render.Env.Uploads for the text of the page kept at rel:
// a relative link to an upload of the page's own place (ResolveUpload,
// from rel and FilePlaceOf of that very rel) as that upload's /uploads/… URL
// (UploadAddressURL), built from the place, never from the link, so it names
// no other space; the link's query and fragment kept. Whether the reader
// may have the file is the route's to judge, as for any upload. nil for
// no page (rel ""): nothing resolves.
func (sv *Server) uploadLinks(rel string) func(href string) (string, bool) {
	if rel == "" {
		return nil
	}
	p := sv.wk.Access.FilePlaceOf(rel)
	return func(href string) (string, bool) {
		name, ok := pagefiles.ResolveUploadIn(p, rel, href)
		if !ok {
			return "", false
		}
		u := pagefiles.UploadAddressURL(p, name)
		if u == "" { // a place with no upload address: left as written
			return "", false
		}
		if i := strings.IndexAny(href, "?#"); i >= 0 {
			u += href[i:]
		}
		return u, true
	}
}

// tocTaskRefs: a [[task:…]] in a heading as its task's title in the side
// column's label (the article has its chip), text that only looked like
// a reference as it was written.
func (sv *Server) tocTaskRefs(rq *shared.Req, toc []render.TOCEntry, refs []string) {
	for i, e := range toc {
		if !taskRefTokenRE.MatchString(e.Label) {
			continue
		}
		toc[i].Label = taskRefTokenRE.ReplaceAllStringFunc(e.Label, func(m string) string {
			n, err := strconv.Atoi(taskRefTokenRE.FindStringSubmatch(m)[1])
			if err != nil || n >= len(refs) {
				return ""
			}
			ref := refs[n]
			if strings.HasPrefix(ref, "\ue002") {
				return html.EscapeString(ref)
			}
			if t := sv.wk.Tasks.ResolveTaskRefs(rq.Who(), []string{ref})[ref]; t != nil {
				return html.EscapeString(mdtext.PlainTaskTitle(t.Title))
			}
			return "task " + html.EscapeString(ref)
		})
	}
}

// readerOf: the name of who reads a render (render.Env.Reader), "" for
// no one.
func readerOf(rq *shared.Req) string {
	if rq == nil {
		return ""
	}
	return rq.User.Name
}

func requestHost(rq *shared.Req) string {
	if rq == nil || rq.Asked == nil {
		return ""
	}
	return rq.Asked.Host
}

// noteText: a task's note or comment to render (renderNotes), and where
// its links resolve from: its task's owner's space (place.FromOwner), or
// FromNowhere where no task is known for it. Task: what the reader calls that
// task (wiki.TaskNames), "" for none.
type noteText struct {
	Text string
	From place.From
	Task string
}

// renderNotes renders task notes or comments as a page is, without what only a page has (frontmatter, the
// embeds of kinds not read in notes: [[tasks:]], ✎),
// without heading ids, which would clash with the page's own, and with a
// <style> as text (render.Env.NoStyle). With
// lineBreaks (comments) each line of a paragraph is a line, as it was typed.
// Each text's links resolve from its From: its wikilinks (wikilinker) and
// the hrefs refused (hrefRefuser); a relative link to an upload stays as
// written, and the address of a file of a task called by its copy's name
// names that copy (taskUploadLinks).
func (sv *Server) renderNotes(rq *shared.Req, texts []noteText, lineBreaks bool) []string {
	links, chips := map[place.From]func(string) (string, string, string){}, sv.wk.News.MentionChips(rq, "")
	out := make([]string, len(texts))
	for i, nt := range texts {
		from := nt.From
		if links[from] == nil {
			links[from] = sv.wikilinker(rq, nil, from, "")
		}
		text, stash := mdtext.MaskCode(nt.Text)
		text, views := sv.maskEmbeds(rq, text, viewSite{}, true)
		text = mdtext.UnmaskCode(render.EscapeWikilinkPipes(text), stash)
		result := sv.markdown(rq, text, &render.Env{Host: requestHost(rq), HeadingIDs: render.HeadingNoID, Wikilink: links[from], Mention: chips, LineBreaks: lineBreaks, NoStyle: true, Reader: readerOf(rq),
			Refuses: hrefRefuser(from), Uploads: sv.taskUploadLinks(requestHost(rq), nt.Task)}, false)
		out[i] = sv.injectEmbeds(rq, result, views, nil)
	}
	return out
}

// taskUploadLinks: render.Env.Uploads for the text of the task its reader
// calls task: where that is its copy's name (they see two of the id, or may),
// the address of a file of the id alone, which opens the first copy's that has
// it, as the one that names this copy; query and fragment kept. Left as written
// where this copy has no such file, as the other's shows then; not where that
// can't be told. host is the wiki's: a link to another site is none of its
// files. nil for any other task, whose texts name no file but its own.
func (sv *Server) taskUploadLinks(host, task string) func(href string) (string, bool) {
	ref := place.ParseTaskRef(task)
	if !ref.Copy {
		return nil
	}
	p := place.PlaceOfTask(ref.ID, ref.Owner)
	return func(href string) (string, bool) {
		href = strings.TrimSpace(href)
		u, err := url.Parse(href)
		if err != nil || u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" || u.Host != "" && !strings.EqualFold(u.Host, host) {
			return "", false
		}
		at, ok := place.ParseUploadPath(u.Path)
		if !ok || at.Task != ref.ID {
			return "", false
		}
		if _, err := sv.wk.Shared.StatUpload(p, at.File); errors.Is(err, fs.ErrNotExist) {
			return "", false
		}
		addr := pagefiles.UploadAddressURL(p, at.File)
		if i := strings.IndexAny(href, "?#"); i >= 0 {
			addr += href[i:]
		}
		return addr, addr != ""
	}
}

// taskTexts: the notes (comments: the comments) of tasks as renderNotes
// takes them, in the tasks' order, each from its task's owner's space
// (place.FromOwner), the task by its name of names.
func taskTexts(names wiki.TaskNames, tasks []*access.Task, comments bool) []noteText {
	var out []noteText
	for _, t := range tasks {
		from := place.FromOwner(t.Owner)
		if !comments && t.Description != "" {
			out = append(out, noteText{t.Description, from, names.Of(t)})
		}
		for _, c := range t.Comments {
			if comments {
				out = append(out, noteText{c.Text, from, names.Of(t)})
			}
		}
	}
	return out
}

// [[task:<id>]] references: masked with private-use tokens before
// rendering, so markdown never touches a chip, then swapped for it. Text of
// the page's own that looks like a token is masked too and comes back as
// written (a ref starting with ).
// taskRefTokenAlt: a token of maskTaskRefs; Server.taskRefMaskedRE is it
// or a [[task:…]] (the task kind's pattern, viewsOf).
const taskRefTokenAlt = "(\\d+)"

var (
	taskRefTokenRE = regexp.MustCompile(taskRefTokenAlt)
	// A reference alone in a list item is a row of its own.
	taskRefItemRE = regexp.MustCompile(`^(?:` + mdtext.SpaceClass + `|<p>)*` + "\\d+" + `(?:` + mdtext.SpaceClass + `|</p>)*</li>`)
)

func (sv *Server) maskTaskRefs(text string) (string, []string) {
	var refs []string
	text = sv.taskRefMaskedRE.ReplaceAllStringFunc(text, func(m string) string {
		g := sv.taskRefMaskedRE.FindStringSubmatch(m)
		if g[2] == "" {
			refs = append(refs, m)
		} else {
			refs = append(refs, strings.ToLower(g[2]))
		}
		return "" + strconv.Itoa(len(refs)-1) + ""
	})
	return text, refs
}

func (sv *Server) injectTaskRefs(rq *shared.Req, html string, refs []string) string {
	if len(refs) == 0 {
		return html
	}
	var ids []string
	for _, r := range refs {
		if !strings.HasPrefix(r, "") {
			ids = append(ids, r)
		}
	}
	tasks := sv.wk.Tasks.ResolveTaskRefs(rq.Who(), ids)
	day := tasksyntax.IsoDay(sv.wk.Tasks.Today())
	// <li> before a reference alone in its item: <li class="task-ref-item">.
	var b strings.Builder
	for {
		i := strings.Index(html, "<li>")
		if i < 0 {
			b.WriteString(html)
			break
		}
		b.WriteString(html[:i])
		if taskRefItemRE.MatchString(html[i+4:]) {
			b.WriteString(`<li class="task-ref-item">`)
		} else {
			b.WriteString("<li>")
		}
		html = html[i+4:]
	}
	lists, names := sv.wk.Tasks.TaskListsFor(rq), sv.wk.Tasks.TaskNames(rq.Who())
	return taskRefTokenRE.ReplaceAllStringFunc(b.String(), func(m string) string {
		i, err := strconv.Atoi(taskRefTokenRE.FindStringSubmatch(m)[1])
		if err != nil || i >= len(refs) {
			return m
		}
		ref := refs[i]
		if strings.HasPrefix(ref, "") {
			return ref
		}
		return sv.taskRefHTML(ref, tasks[ref], day, lists, names)
	})
}

// shortDate: "Oct 5" (this year) or "Oct 5, 2025", as the task app's cards show
// dates, in a <time class="local-date"> the browser rewrites in the locale
// setting (js/util.js localizeDates); "2025-10-05" with date-format = iso.
func (sv *Server) shortDate(iso, day string) string {
	d, err := time.Parse("2006-01-02", mdtext.RunePrefix(iso, 10))
	if err != nil {
		return html.EscapeString(iso)
	}
	text := d.Format("Jan 2")
	if sv.wk.Store.Settings().DateFormat == "iso" {
		text = d.Format("2006-01-02")
	} else if mdtext.RunePrefix(iso, 4) != mdtext.RunePrefix(day, 4) {
		text += d.Format(", 2006")
	}
	return `<time class="local-date" datetime="` + d.Format("2006-01-02") + `">` + text + `</time>`
}

// taskRefHTML: a task as an inline chip: its checkbox (completes it, js/page.js),
// its title linking to it in the tasks, badges for what its card shows.
// lists: those its reader sees (TaskListsFor); names: what they call their
// tasks (TaskNames), so that the link opens the copy shown.
//
//zone:complex 17
func (sv *Server) taskRefHTML(ref string, t *access.Task, day string, lists map[string]wiki.ListInfo, names wiki.TaskNames) string {
	if t == nil {
		return `<span class="task-ref task-ref-missing" title="No task with id ` + html.EscapeString(ref) + `">task ` + html.EscapeString(ref) + `?</span>`
	}
	title := html.EscapeString(mdtext.PlainTaskTitle(t.Title))
	done, wont := !t.IsOpen(), t.WontDo
	list := tasksyntax.TaskListRef(t, lists) // a link to a task opens it in its list
	href := html.EscapeString(sv.wk.Tasks.TaskLinkNamed(names, t, list))
	cls := "task-ref"
	var badges []string
	if done {
		mark := iconSign("done", "Done")
		if wont {
			cls += " task-ref-wontdo"
			mark = iconSign("wont_do", "") + " won't do"
		} else {
			cls += " task-ref-done"
		}
		badges = append(badges, `<span class="task-ref-badge">`+mark+" "+sv.shortDate(t.ClosedAt, day)+`</span>`)
	} else {
		due, start := t.DueDate, t.StartDate
		if due != "" {
			state, sign, label := "", iconSign("due", "Due"), sv.shortDate(due, day)
			if due < day {
				state, sign = " overdue", iconSign("overdue", "Overdue")
			} else if due == day {
				state, label = " due-today", "Today"
			}
			badges = append(badges, `<span class="task-ref-badge task-ref-due`+state+`" title="Due `+html.EscapeString(due)+`">`+sign+" "+label+`</span>`)
		}
		if start != "" && start >= day {
			label := sv.shortDate(start, day)
			if start == day {
				label = "Today"
			}
			badges = append(badges, `<span class="task-ref-badge task-ref-start" title="Start `+html.EscapeString(start)+`">`+iconSign("start", "Start")+" "+label+`</span>`)
		}
		if t.Recurrence != nil {
			badges = append(badges, `<span class="task-ref-badge" title="Repeats">`+iconSign("repeats", "Repeats")+`</span>`)
		}
		if t.Keep {
			last := ""
			if t.LastDone != "" {
				last = " " + iconSign("done", "Last done") + " " + sv.shortDate(t.LastDone, day)
			}
			badges = append(badges, `<span class="task-ref-badge" title="Keep task: stays after done">`+iconSign("keep", "Comes back when ticked off")+last+`</span>`)
		}
	}
	if list != "" {
		badges = append(badges, `<span class="task-ref-badge task-ref-list">`+html.EscapeString(list)+`</span>`)
	}
	checked, disabled := "", ""
	if done && !wont {
		checked = " checked"
	}
	if wont {
		disabled = " disabled"
	}
	return `<span class="` + cls + `" data-task-id="` + html.EscapeString(t.ID) + `">` +
		`<input type="checkbox" class="task-ref-check" aria-label="Done: ` + title + `"` + checked + disabled + `>` +
		`<a class="task-ref-title" href="` + href + `">` + title + `</a>` + strings.Join(badges, "") + `</span>`
}

// sectionTaskChips: {heading id: its ☑ N chip}: a section that tasks link
// to lists them in a <details> after its heading.
func (sv *Server) sectionTaskChips(rq *shared.Req, tasks []wiki.TaskLink) map[string]string {
	var order []string
	byAnchor := map[string][]wiki.TaskLink{}
	for _, t := range tasks {
		if t.Anchor != "" {
			if _, ok := byAnchor[t.Anchor]; !ok {
				order = append(order, t.Anchor)
			}
			byAnchor[t.Anchor] = append(byAnchor[t.Anchor], t)
		}
	}
	chips := map[string]string{}
	if len(order) == 0 {
		return chips
	}
	lists, names := sv.wk.Tasks.TaskListsFor(rq), sv.wk.Tasks.TaskNames(rq.Who())
	for _, anchor := range order {
		ts := byAnchor[anchor]
		var items strings.Builder
		for _, t := range ts {
			task, here := tasksyntax.TaskLinkObj(t), ""
			if sv.opensTaskHere(rq, t) {
				here = ` data-task="` + html.EscapeString(place.TaskRefText(task.ID, task.Owner)) + `"`
			}
			fmt.Fprintf(&items, `<li><a href="%s"%s>%s</a>%s</li>`,
				html.EscapeString(sv.wk.Tasks.TaskLinkNamed(names, task, tasksyntax.TaskListRef(task, lists))), here,
				html.EscapeString(mdtext.PlainTaskTitle(t.Title)), commentsNote(t.Comments))
		}
		s := ""
		if len(ts) > 1 {
			s = "s"
		}
		chips[anchor] = fmt.Sprintf(`<details class="section-tasks"><summary title="%d linked task%s">%s %d</summary><ul>%s</ul></details>`,
			len(ts), s, iconSign("tasks", "Linked tasks"), len(ts), items.String())
	}
	return chips
}

// renderTagsPillsHTML: tags as pills searching #tag (pages and tasks with
// that tag); a tag with a space in it can't be #tag and stays a word search.
func renderTagsPillsHTML(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	var b strings.Builder
	for _, t := range tags {
		q := "#" + t
		if strings.IndexFunc(t, unicode.IsSpace) >= 0 {
			q = t
		}
		fmt.Fprintf(&b, `<a class="task-tag page-tag" href="/search?%s">%s</a>`,
			url.Values{"q": {q}}.Encode(), html.EscapeString(t))
	}
	return `<div class="page-tags">` + b.String() + `</div>`
}

// renderFrontmatterHTML: tags and tldr as a collapsed block (the page view
// shows both in its meta row instead).
func renderFrontmatterHTML(meta mdtext.Frontmatter, showTags, showTldr bool) string {
	if len(meta.Tags) == 0 && meta.Tldr == "" && len(meta.Sources) == 0 {
		return ""
	}
	var parts []string
	if showTldr && meta.Tldr != "" {
		parts = append(parts, `<p class="page-tldr">`+html.EscapeString(meta.Tldr)+`</p>`)
	}
	if showTags {
		if pills := renderTagsPillsHTML(meta.Tags); pills != "" {
			parts = append(parts, pills)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return `<details class="page-frontmatter"><summary>tldr</summary>` + strings.Join(parts, "") + `</details>`
}

// renderSourcesHTML: frontmatter sources as a list at the article's end,
// each inline markdown, under a ## heading with id "sources" (unless the
// article has one of that id), carried as ids says (data-pid in a preview),
// and in toc after the article's headings: ids, toc and the page's
// relative upload links (Uploads) and refused hrefs (Refuses) as the
// article's env has them. Their links resolve from the page's own f, and
// nothing in them is marked by where the page is (wikilinker's markFrom
// "", as before).
func (sv *Server) renderSourcesHTML(rq *shared.Req, sources []string, article string, of *render.Env, f place.From) string {
	if len(sources) == 0 {
		return ""
	}
	// Its id as the article's headings have theirs (render.Env.HeadingIDs).
	attr := map[render.HeadingIDs]string{render.HeadingAsID: "id", render.HeadingPID: "data-pid"}[of.HeadingIDs]
	hid := "sources"
	for n := 1; attr != "" && strings.Contains(article, attr+`="`+hid+`"`); n++ {
		hid = "sources-" + strconv.Itoa(n)
	}
	env := &render.Env{Host: requestHost(rq), Wikilink: sv.wikilinker(rq, nil, f, ""), Reader: readerOf(rq), Uploads: of.Uploads, Refuses: of.Refuses}
	var items strings.Builder
	for _, s := range sources {
		items.WriteString("<li>" + sv.markdown(rq, s, env, true) + "</li>")
	}
	h2 := "<h2>"
	if attr != "" {
		h2 = `<h2 ` + attr + `="` + hid + `">`
	}
	if of.TOC != nil && of.HeadingIDs == render.HeadingAsID {
		*of.TOC = append(*of.TOC, render.TOCEntry{Level: 2, ID: hid, Label: "Sources"})
	}
	return `<section class="page-sources">` + h2 + `Sources</h2><ul>` + items.String() + `</ul></section>`
}
