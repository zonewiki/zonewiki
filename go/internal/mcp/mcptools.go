// The MCP tools that read (search_wiki, grep_wiki, read_page, list_pages,
// check_links, list_tags, history, zone_help), and the table of all the
// tools (ToolTable), which callMCPTool (mcpweb.go) runs them by. The
// tools that write pages are in mcpwrite.go and mcpreplace.go, the task
// tools in mcptask*.go, read_guides in mcpguides.go, what they share in
// mcpargs.go; the protocol is in mcp.go.

package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/search"
	"zonewiki/internal/semantic"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
	"zonewiki/internal/wiki"
)

// ── Reading ─────────────────────────────────────────────────────────────────

// mcpPageLinks: for read_page, the pages that link to it and its links that
// lead nowhere, so the model sees where a page sits without reading others.
// Of the pages user finds (FindBacklinks); a link to one they don't isn't broken.
// Where a part they see couldn't be listed or read it says so (linksNote).
func (tl *Tools) mcpPageLinks(slug, content string, user asker.Asker) string {
	stats, listed := tl.linkStats(user)
	rq := &shared.Req{User: user}
	linking, unread := tl.wk.Pages.FindBacklinks(rq, slug, stats)
	shown := joinSlugs(linking[:min(len(linking), backlinksShown)])
	if shown == "" {
		shown = "no other page"
	}
	if len(linking) > backlinksShown {
		shown += fmt.Sprintf(", … and %d more", len(linking)-backlinksShown)
	}
	out := fmt.Sprintf("\n\n---\nLinked from (%d): %s", len(linking), shown)
	if dead, _ := listed.dead(tl.missingLinks(content, listed, slug, user)); len(dead) > 0 {
		out += "\nBroken links (no such page): " + strings.Join(dead, ", ")
	}
	if related := tl.wk.Search.RelatedPages(rq, slug, listed.slugs, linking); len(related) > 0 {
		out += "\nRelated, not linked (close in meaning): " + joinIDs(related)
	}
	return out + listed.linksNote(unread)
}

// joinSlugs: the pages' slugs, as an answer names them.
func joinSlugs(refs []wiki.PageRef) string {
	slugs := make([]string, len(refs))
	for i, r := range refs {
		slugs[i] = r.Slug
	}
	return strings.Join(slugs, ", ")
}

func (tl *Tools) readPage(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	raw, ok := jsonobj.As[string](args["slug"])
	if !ok || strings.TrimSpace(raw) == "" {
		return "", ToolErr("slug must be a non-empty string")
	}
	slug, err := tl.namedPage(raw, user)
	if err != nil {
		return "", err
	}
	content, err := tl.pageText(slug)
	if err != nil {
		return "", err
	}
	whole := content
	// The whole page's hash, whatever part is read: write_page's base_hash.
	head := "slug: " + slug + "\n" + tl.pageInfo(slug, base, user) + "\nhash: " + tl.wk.Pages.KeepGivenBase(content) + "\n"
	heading, err := strArg(args, "heading", false)
	if err != nil {
		return "", err
	}
	if heading = strings.TrimSpace(heading); heading != "" {
		lines := mdtext.SplitLines(content)
		start, end, ok := tl.sectionLines(lines, heading)
		if !ok {
			return "", ToolErr(tl.noHeading(slug, content, heading) + " Leave out heading for the whole page.")
		}
		// Line numbers as grep_wiki gives them, so the two fit together.
		head += fmt.Sprintf("section: lines %d–%d of %d\n", start+1, end, len(lines))
		content = store.TrimNewlines(strings.Join(lines[start:end], "")) + "\n"
	} else {
		head += tl.guideIDLine(slug, content, user)
	}
	return head + "\n" + content + tl.mcpTaskRefs(content, base, user) + tl.mcpLinkedTasks(slug, whole, base, user) + tl.mcpPageLinks(slug, content, user), nil
}

// isOrphan: no other page links to it. The home page and notes are reached
// otherwise (the sidebar), and the guide is read by the assistant,
// so they never are.
func (tl *Tools) isOrphan(slug string, counts map[string]int) bool {
	return counts[slug] == 0 && !tl.wk.Pages.IsProtected(slug) && !strings.EqualFold(slug, access.WikiGuideSlug()) && !tl.wk.Access.IsQuicknote(slug)
}

// listsPage: list_pages lists the page slug to user: one they may find,
// under the folder asked (under), and an orphan or a note where only
// those are asked for.
func (tl *Tools) listsPage(user asker.Asker, slug, under string, orphans, notes bool, counts map[string]int) bool {
	return tl.wk.Access.CanFind(user, slug) && shared.InFolder(slug, under) && (!orphans || tl.isOrphan(slug, counts)) &&
		(!notes || tl.wk.Access.InQuicknote(user, slug))
}

//zone:complex 22
func (tl *Tools) listPages(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	limit, err := mcpInt(args, "limit", 100, 1000)
	if err != nil {
		return "", err
	}
	under, err := underArg(args)
	if err != nil {
		return "", err
	}
	orphans, err := boolArg(args, "orphans")
	if err != nil {
		return "", err
	}
	onlyQuicknote, err := boolArg(args, "notes")
	if err != nil {
		return "", err
	}
	// The pages as the store lists them with their times: a listing that
	// failed is an error, never a wiki without pages.
	rq := &shared.Req{User: user}
	listed, _, err := rq.ShownStats(tl.wk.Shared)
	if err != nil {
		_, err = listedWhole(nil, err) // in the tool's words
		return "", err
	}
	counts, uncounted := tl.wk.Pages.AllBacklinkCounts(rq)
	type row struct {
		mtime       int64
		slug, title string
	}
	var rows []row
	for _, p := range listed {
		if !tl.listsPage(user, p.Slug, under, orphans, onlyQuicknote, counts) {
			continue
		}
		rows = append(rows, row{p.Mtime.UnixNano(), p.Slug, tl.wk.Pages.ListedTitle(rq, p)})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.mtime != b.mtime {
			return a.mtime > b.mtime
		}
		if a.slug != b.slug {
			return a.slug > b.slug
		}
		return a.title > b.title
	})
	where := underWhere(under)
	_, unlisted := listedWhole(tl.wk.Access.SeenPagesStrict(user, under))
	if len(rows) == 0 {
		if unlisted != nil {
			return "", unlisted // none is said only of a listing with nothing unread in it
		}
		switch {
		case onlyQuicknote:
			return "No notes" + where + ".", nil
		case orphans:
			return "Every page" + where + " is linked from another page.", nil
		case under != "":
			return "No pages under " + strconv.Quote(under) + ".", nil
		}
		return "The wiki has no pages.", nil
	}
	var lines []string
	for _, r := range rows[:min(limit, len(rows))] {
		lines = append(lines, fmt.Sprintf("%s | %s | edited %s | %d", r.slug, r.title,
			tl.wk.Pages.FmtDate(unixNano(r.mtime)), counts[r.slug]))
	}
	shown := fmt.Sprintf("all %d", len(rows))
	if len(lines) < len(rows) {
		shown = fmt.Sprintf("%d of %d", len(lines), len(rows))
	}
	what := "Pages"
	if onlyQuicknote {
		what = "Notes"
	} else if orphans {
		what = "Pages no other page links to (the home page, the Tasks home and notes aside)"
	}
	return what + where + ", most recently edited first (" + shown + "); " +
		"slug | title | last edit | pages linking to it:\n" + strings.Join(lines, "\n") + unlistedNote(cmp.Or(unlisted, uncounted)), nil
}

func (tl *Tools) checkLinks(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	under, err := underArg(args)
	if err != nil {
		return "", err
	}
	// Of the pages user finds: a link to one they may not see isn't broken,
	// nor suggested. Where a part of what they see couldn't be listed, a
	// link to a page there isn't either (linkPages.dead), which is said.
	listed := tl.linkPages(user)
	var all []string
	byBase := map[string][]string{} // a page's last path part → the pages that have it
	for _, p := range pagefiles.SortPages(listed.files) {
		if s := p.Slug; tl.wk.Access.CanFind(user, s) {
			all = append(all, s)
			byBase[path.Base(s)] = append(byBase[path.Base(s)], s)
		}
	}
	var out []string
	total, unread := 0, listed.note()
	for _, slug := range all {
		if !shared.InFolder(slug, under) {
			continue
		}
		content, err := tl.pageText(slug)
		if err != nil {
			unread = cmp.Or(unread, tl.unreadNote(slug, err))
			continue
		}
		missing := tl.missingLinks(content, listed, slug, user)
		dead, _ := listed.dead(missing)
		if len(dead) == 0 {
			continue
		}
		var links []string
		for _, link := range dead {
			links = append(links, link+linkSuggestion(tl.wk.Pages.LinksFrom(slug), missing[link], all, byBase))
		}
		total += len(links)
		out = append(out, slug+": "+strings.Join(links, ", "))
	}
	where := underWhere(under)
	if len(out) == 0 {
		if listed.unlistedAt(under) { // nor is it known what is asked for
			_, err := listedWhole(nil, errPartUnlisted)
			return "", err
		}
		return "No broken links" + where + "." + unread, nil
	}
	return fmt.Sprintf("%d links%s point to pages that don't exist, on %d pages "+
		"(fix the link, or create the page):\n", total, where, len(out)) + strings.Join(out, "\n") + unread, nil
}

// linkSuggestion: what check_links adds to a broken link to rel ("" for
// one that resolves to none: nothing is guessed from its text) on a page
// read from f: the page it was probably meant for (linkGuess, matched by
// the rel with the part inside its space slugged, as the pages' names
// mostly are, its space's key kept), written as a link in that page's
// text (place.LinkFor: inside its space, "/key/inner" from another); ""
// where none is close.
func linkSuggestion(f place.From, rel string, all []string, byBase map[string][]string) string {
	inner, ok := place.InnerRel(f, rel)
	if rel == "" || !ok {
		return ""
	}
	key := rel[:len(rel)-len(inner)] + mdtext.ToSlug(inner)
	if link := place.LinkFor(f, "", linkGuess(key, all, byBase)); link != "" {
		return " (maybe [[" + link + "]]?)"
	}
	return ""
}

// linkGuess: the page a broken link to name (a slug) was probably meant
// for, among all, the pages the asker sees (byBase: them by their last
// path part). The one page whose last path part is the link's comes
// first, as for a page moved into a folder ([[foo]] for journal/foo);
// with none or several, the closest slug, if one is close enough, among
// the pages of the link's own space (its store, StoreOf),
// measured by their names inside it (every rel starts with its space's
// key, which alone would bring two names of a space close); a page of
// another space is no close guess.
func linkGuess(name string, all []string, byBase map[string][]string) string {
	if same := byBase[path.Base(name)]; len(same) == 1 {
		return same[0]
	}
	// A name in no store (a key with nothing slugged after it) has key
	// "", no page's in a store per space: no candidate, no guess.
	key, inner, _ := place.StoreOf(name)
	byInner := map[string]string{}
	var inners []string
	for _, p := range all {
		if k, in, ok := place.StoreOf(p); ok && k == key {
			byInner[in] = p
			inners = append(inners, in)
		}
	}
	if near := textsearch.CloseMatches(inner, inners, 1, 0.8); len(near) > 0 {
		return byInner[near[0]]
	}
	return ""
}

// How much of a long line grep_wiki and replace_in_pages show.
const grepLineChars = 300

func cutLine(line string) string {
	return tasksyntax.CutRunes(strings.TrimSpace(line), grepLineChars, " …")
}

// searchSlot: a slot for a search of user's for a pattern (Wiki.RegexSlot) and
// the function that gives it back, or an error, not (what wasn't done) said
// first.
func (tl *Tools) searchSlot(user asker.Asker, not string) (free func(), err error) {
	if free, err = tl.wk.RegexSlot(tl.Ctx, user.Name); err != nil {
		return nil, ToolErr(not + ": too many searches are running, and none ended in time. Try again in a moment.")
	}
	return free, nil
}

// grepPages: GrepPages in a searchSlot, and what the answer ends with
// (grepUnread).
func (tl *Tools) grepPages(user asker.Asker, pattern string, ignoreCase bool) (found []wiki.GrepHit, unread string, err error) {
	free, err := tl.searchSlot(user, "Nothing was searched")
	if err != nil {
		return nil, "", err
	}
	defer free()
	found, err = tl.wk.Pages.GrepPages(tl.Ctx, user, pattern, ignoreCase)
	unread, err = grepUnread(err)
	return found, unread, err
}

func (tl *Tools) grepWiki(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	pattern, ok := jsonobj.As[string](args["pattern"])
	if !ok || strings.TrimSpace(pattern) == "" {
		return "", ToolErr("pattern must be a non-empty string")
	}
	under, err := underArg(args)
	if err != nil {
		return "", err
	}
	limit, err := mcpInt(args, "limit", 50, 500)
	if err != nil {
		return "", err
	}
	ignoreCase, err := boolArg(args, "ignore_case")
	if err != nil {
		return "", err
	}
	found, unread, err := tl.grepPages(user, pattern, ignoreCase)
	if err != nil {
		return "", err
	}
	var hits []wiki.GrepHit
	on := map[string]bool{} // the pages with a hit
	for _, h := range found {
		if shared.InFolder(h.Slug, under) {
			hits = append(hits, h)
			on[h.Slug] = true
		}
	}
	where := underWhere(under)
	if len(hits) == 0 {
		return "No line" + where + " matches " + strconv.Quote(pattern) + "." + unread, nil
	}
	var out []string
	last := ""
	for _, h := range hits[:min(limit, len(hits))] {
		if h.Slug != last {
			if len(out) > 0 {
				out = append(out, "")
			}
			out = append(out, h.Slug)
			last = h.Slug
		}
		out = append(out, fmt.Sprintf("  %d: %s", h.Number, cutLine(h.Line)))
	}
	head := fmt.Sprintf("%d matching lines on %d pages%s", len(hits), len(on), where)
	if len(hits) > limit {
		head += fmt.Sprintf(", the first %d shown (raise limit, or narrow the pattern or folder)", limit)
	}
	if tl.wk.Pages.GrepsWithGo() {
		head += "; the pattern was matched as a Go regexp (RE2)"
	}
	return head + ":\n" + strings.Join(out, "\n") + unread, nil
}

// grepUnread: what grep_wiki's answer ends with where GrepPages answered
// err: "", or partUnread where only a page couldn't be read; the tool's
// error where it is a refusal or anything else.
func grepUnread(err error) (string, error) {
	if errors.Is(err, pages.ErrGrepPartUnread) {
		return partUnread, nil
	} else if rf, ok := refusal.RefusalOf(err); ok {
		return "", ToolErr("grep_wiki: " + rf.Text())
	}
	return "", err
}

// partUnread: what an answer of what could be read ends with where a part
// of what the asker sees couldn't be: no place named.
const partUnread = "\nNote: a part of the wiki couldn't be read, so this may lack something (Zonewiki's log says what)."

// unlistedNote: partUnread where a listing of what the asker sees failed
// (err, listedWhole's), "" where it didn't.
func unlistedNote(err error) string {
	if err == nil {
		return ""
	}
	return partUnread
}

// partNote: partUnread where part, a read of what the asker sees left
// something out, "" where it didn't.
func partNote(part bool) string {
	if part {
		return partUnread
	}
	return ""
}

// unreadNote: partUnread where err is that of the page slug, which couldn't
// be read, and is logged once; "" where it isn't there (any more).
func (tl *Tools) unreadNote(slug string, err error) string {
	if pages.IsNoPage(err) {
		return ""
	}
	tl.wk.Shared.SaidUnread(slug, err)
	return partUnread
}

// fileLabel: a changed file as the model knows it, a page by its slug, the
// task files as tasks.
func fileLabel(fp string) string {
	if tasksyntax.IsTaskFile(fp) {
		return "tasks"
	}
	return strings.TrimSuffix(fp, ".md")
}

// noHistory: the tools' answer where the wiki keeps no history
// (Config.Caps.History), in no store's words.
func noHistory() error {
	return ToolErr("This wiki keeps no history, so there are no versions to show or restore.")
}

// historyErr: a history git couldn't give (err, for Zonewiki's log), as the
// tools say it, without git's words.
func historyErr(err error) error {
	oplog.Logf("history: %v", err)
	return ToolErr("The history can't be read right now (Zonewiki's log says why); try again later.")
}

// history: the MCP tool history: one page's versions or what one of them
// changed (pageHistory), without a slug the wiki's changes (wikiHistory).
func (tl *Tools) history(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	if !tl.wk.Store.Cfg.Caps.History {
		return "", noHistory()
	}
	limit, err := mcpInt(args, "limit", 20, 200)
	if err != nil {
		return "", err
	}
	raw, err := strArg(args, "slug", false)
	if err != nil {
		return "", err
	}
	version, err := strArg(args, "version", false)
	if err != nil {
		return "", err
	}
	raw, version = strings.TrimSpace(raw), strings.ToLower(strings.TrimSpace(version))
	if version != "" && raw == "" {
		return "", ToolErr("version needs the page's slug too")
	}
	if raw == "" {
		return tl.wikiHistory(args, limit, user)
	}
	return tl.pageHistory(raw, version, limit, user)
}

// pageHistory: history of the page raw names: its versions, limit of them
// at most, or what version changed ("": none asked for).
func (tl *Tools) pageHistory(raw, version string, limit int, user asker.Asker) (string, error) {
	slug, path, entries, err := tl.pageLog(raw, user)
	if err != nil {
		return "", err
	}
	if len(entries) == 0 && !tl.wk.Pages.SeesPast(&shared.Req{User: user}, slug) {
		return "", noVersionsOf(raw) // hidden from user, not none: nothing is said of the page
	}
	there, unread := tl.wk.Pages.PageThere(nil, slug)
	if len(entries) == 0 {
		return "", cmp.Or(unread, tl.noVersions(raw, slug, there))
	}
	if version != "" {
		return tl.pageChange(slug, path, entries, version)
	}
	if unread != nil {
		return "", unread
	}
	var rows []string
	for _, e := range entries[:min(limit, len(entries))] {
		rows = append(rows, fmt.Sprintf("%s | %s | +%d -%d | %s", e.Sha.ID.Short(), e.Time, e.Added, e.Deleted,
			history.CommitWhat(e.Msg, e.CommitMark)+byAuthor(e.Author, e.CommitMark)))
	}
	shown := fmt.Sprintf("all %d", len(entries))
	if len(rows) < len(entries) {
		shown = fmt.Sprintf("%d of %d", len(rows), len(entries))
	}
	return "Versions of " + slug + tl.textNowSaid(slug, path, there) + ", newest first (" + shown + "); version | when | lines added and " +
		"removed | what (\"through …\" after it: written by an assistant). history with a version shows " +
		"what it changed:\n" + strings.Join(rows, "\n"), nil
}

// textNowSaid: what pageHistory says of the text the page slug (its path)
// has now beside its versions, "" where the newest has it: that the page
// is deleted (not there), or that its text is in no version, or that git
// couldn't say, a note on the list alone: the list stays.
func (tl *Tools) textNowSaid(slug, path string, there bool) string {
	if !there {
		return " (deleted: restore_page brings back a version)"
	}
	held, ignored, _, ok := tl.wk.Shared.PageChange(slug+".md", path)
	switch {
	case !ok:
		oplog.Logf("history of %s: git couldn't say whether its text is in a version", slug)
		return " (whether its text now is in a version isn't known: git couldn't say)"
	case ignored:
		return " (git ignores it (.gitignore), so its text now is in none of them, and no new ones are kept)"
	case held:
		return " (it has changes not committed yet, newer than the first version listed)"
	}
	return ""
}

// noVersionsOf: history's refusal for raw where there is no page of that
// name, or none whose history the asker sees.
func noVersionsOf(raw string) error {
	return ToolErr("No history for " + strconv.Quote(raw) + ". Use list_pages to find its slug.")
}

// noVersions: history's refusal for raw, whose page slug has no versions:
// of a page that is there, why. For who sees the page's history alone
// (SeesPast): to another an empty log is no sign of an empty history.
func (tl *Tools) noVersions(raw, slug string, there bool) error {
	if !there {
		return noVersionsOf(raw)
	}
	why := "its text is not committed yet."
	if u := unversionedOf(tl.wk.Shared.GitIgnored(slug + ".md")); u.unknown {
		why = "git couldn't say why (see Zonewiki's log)."
	} else if !u.none() {
		why = "git ignores it (.gitignore), so Zonewiki keeps none of it."
	}
	return ToolErr("The page " + slug + " is there but has no versions: " + why)
}

// wikiHistory: history without a slug: the wiki's changes, as its other
// arguments narrow them.
func (tl *Tools) wikiHistory(args jsonobj.Obj, limit int, user asker.Asker) (string, error) {
	since, err := tl.dateArg(args, "since")
	if err != nil {
		return "", err
	}
	under, err := underArg(args)
	if err != nil {
		return "", err
	}
	via, err := strArg(args, "assistant", false)
	if err != nil {
		return "", err
	}
	outside, err := boolArg(args, "outside")
	if err != nil {
		return "", err
	}
	watched, err := boolArg(args, "watched")
	if err != nil {
		return "", err
	}
	if watched && !tl.wk.Shared.MayWatch(user) {
		return "", ToolErr(noWatchMsg)
	}
	of := wiki.ChangesOf{Since: since, Under: under, Outside: outside, Watched: watched}
	if via = history.OnOneLine(via, history.ClientNameMost); strings.EqualFold(via, "any") {
		of.Assistant = true
	} else {
		of.Via = via
	}
	return tl.recentChanges(of, limit, user)
}

// byAuthor: " (by alice)" after a commit's message, " (by alice and bob)"
// for a version bob co-wrote (CommitMark.With, history.WrittenBy), " (by
// alice through Claude)" for what an assistant wrote through a connection
// (" (by alice through an assistant)" for one that names none,
// CommitMark.Through),
// "; from https://…" added where the write said where its text is from;
// nothing for Zonewiki's own.
func byAuthor(author string, m wiki.CommitMark) string {
	by := ""
	if author != "" {
		by = author + m.Through()
	}
	who := ""
	if by = history.WrittenBy(by, author, m.With); by != "" {
		who = "by " + by
	}
	if author == "" {
		who = strings.TrimSpace(strings.TrimSpace(m.Through()) + " " + who)
	}
	if who += history.FromWhere(m.Source); who == "" {
		return ""
	}
	return " (" + strings.TrimPrefix(who, "; ") + ")"
}

// versionOf: the entry of version in the log of the page slug
// (entries), -1 for none and for a version that isn't one of the page's
// store (Shared.PageVersion: asked before it is looked for).
func (tl *Tools) versionOf(slug string, entries []wiki.GitEntry, version string) int {
	id, ok := tl.wk.Shared.PageVersion(slug, version)
	if !ok {
		return -1
	}
	return history.VersionIndex(entries, id)
}

// pageChange: what one version changed on the page, as a diff; a tool error
// where the history couldn't give it.
func (tl *Tools) pageChange(slug, path string, entries []wiki.GitEntry, version string) (string, error) {
	i := tl.versionOf(slug, entries, version)
	if i < 0 {
		return "", ToolErr(strconv.Quote(version) + " is not a version of " + slug + "; history lists them.")
	}
	e := entries[i]
	diff, err := tl.wk.Pages.VersionDiff(context.Background(), path, entries, string(e.Sha.ID))
	if err != nil {
		return "", historyErr(err)
	}
	if diff == "" {
		diff = "(no changes)"
	}
	return slug + ", version " + e.Sha.ID.Short() + " of " + e.Time + ": " + e.Msg + "\n\n" + diff, nil
}

// pageLog: the page raw names (deletedSlug, else pageOrSeenSlug: a deleted
// one has a history too; slug "" where it is refused), its path and its
// versions as user sees them (PageLog), none where it never was; a tool
// error where git couldn't give them.
func (tl *Tools) pageLog(raw string, user asker.Asker) (slug, path string, entries []wiki.GitEntry, err error) {
	if slug, err = tl.deletedSlug(raw, user); slug == "" && err == nil {
		slug, err = tl.pageOrSeenSlug(raw, user)
	}
	if err != nil {
		return "", "", nil, err
	}
	path = tl.wk.Access.PagePathKey(slug)
	if entries, err = tl.wk.Pages.PageLog(user, false, path); err != nil {
		err = historyErr(err)
	}
	return slug, path, entries, err
}

// pendingSaid: recentChanges' line of the files under (a folder, "": all)
// with changes not committed yet, those user sees; none where there are
// none; where git can't say which they are, that it can't, or, beside those
// it could, that there may be more (a folder or file it can't open).
func (tl *Tools) pendingSaid(user asker.Asker, under string) []string {
	files, err := tl.wk.Shared.UncommittedSeen(user, "")
	if err != nil {
		oplog.Logf("which files aren't committed: %v", err) // git's words may name any file
	}
	var pending []string
	for _, f := range files {
		if !tl.wk.Access.CanSeePath(user, f.Filepath) {
			continue
		}
		if label := fileLabel(f.Filepath); under == "" || shared.InFolder(label, under) {
			switch {
			case f.Gone:
				label += " (deleted)"
			case f.Rel != "":
				label += " (" + f.Rel + ")"
			}
			pending = append(pending, label)
		}
	}
	switch {
	case len(pending) == 0 && err == nil:
		return nil
	case len(pending) == 0:
		return []string{"Couldn't tell which files aren't committed yet (see Zonewiki's log)."}
	}
	said := []string{"Not committed yet (edited in the browser or on disk): " + strings.Join(pending, ", ")}
	if err != nil {
		said = append(said, "There may be more: a folder or file couldn't be opened (see Zonewiki's log).")
	}
	return said
}

// mentionsSaid: recentChanges' line of the pages that mention the user and
// that they haven't opened since (news's mentions.go): what their Updates
// says, for an assistant asked what is new. Its reading the page is no look
// of theirs. None where there are none, or where one folder was asked for.
func (tl *Tools) mentionsSaid(user asker.Asker, under string) []string {
	mentions := tl.wk.News.MentionsFor(user)
	if len(mentions) == 0 || under != "" {
		return nil
	}
	var named []string
	for _, m := range mentions {
		by := ""
		if m.By != "" {
			by = "by " + m.By + ", "
		}
		named = append(named, m.Slug+" ("+by+m.At.In(tl.wk.Store.Zone()).Format("2006-01-02 15:04")+")")
	}
	return []string{"Pages that mention the user (@" + user.Name + "), not opened by them since: " + strings.Join(named, ", ")}
}

// changesNarrowed: what of narrows the wiki's changes to, as recentChanges
// says it after the word changes; "" for all of them.
func changesNarrowed(of wiki.ChangesOf) string {
	said := underWhere(of.Under)
	switch {
	case of.Via != "":
		said = " through " + of.Via + said
	case of.Assistant:
		said = " by an assistant" + said
	}
	if of.Outside {
		said = " with text from outside" + said
	}
	if of.Watched {
		said = " to what the user watches" + said
	}
	if of.Since != "" {
		said += " since " + of.Since
	}
	return said
}

// recentChanges: the wiki's latest commits of, as user sees them
// (WikiChanges, Changes' filters), after the files with changes not
// committed yet.
func (tl *Tools) recentChanges(of wiki.ChangesOf, limit int, user asker.Asker) (string, error) {
	entries, err := tl.wk.Content.WikiChanges(user, of, limit)
	if err != nil {
		return "", historyErr(err)
	}
	out := tl.pendingSaid(user, of.Under)
	out = append(out, tl.mentionsSaid(user, of.Under)...)
	// What the user watches: of those changes only; and in any list, a
	// change that is news to them says so.
	fresh := tl.wk.News.FreshFor(user, tl.wk.News.WatchNewsFor(user, nil))
	// Of what the asker sees (WatchedItems), as Changes lists it: a
	// watch of a place it doesn't see is none to it, so the answer
	// doesn't tell a connection given less that there is one.
	if of.Watched && len(tl.wk.News.WatchedItems(user)) == 0 {
		return strings.Join(append(out, "The user watches nothing: watch_page watches a page or a folder for them."), "\n\n"), nil
	}
	if len(entries) == 0 {
		return strings.Join(append(out, "No changes"+changesNarrowed(of)+"."), "\n\n"), nil
	}
	rows, anyNews := tl.changeRows(entries, fresh, user)
	newSays := ""
	if anyNews {
		newSays = " | new: a page the user watches, changed since they last looked at it"
	}
	theLimit := ""
	if len(rows) == limit {
		theLimit = ", the limit"
	}
	out = append(out, fmt.Sprintf("Changes%s, newest first (%d%s); when | version | what (\"through …\" after it: written by "+
		"an assistant) | pages and tasks%s:\n", changesNarrowed(of), len(rows), theLimit, newSays)+strings.Join(rows, "\n"))
	return strings.Join(out, "\n\n"), nil
}

// changeRows: recentChanges' rows of entries, one each, for user; one that
// is news to them (fresh, FreshFor's; nil: none is) says so, and anyNews
// that one does.
func (tl *Tools) changeRows(entries []history.LogEntry, fresh func(history.LogEntry) bool, user asker.Asker) (rows []string, anyNews bool) {
	ct := tl.wk.Content.TasksOfChanges(user, entries, false)
	for _, e := range entries {
		labels := changeLabels(tl.wk.Content.ChangeItems(e, ct))
		news := ""
		if fresh != nil && fresh(e) {
			news, anyNews = " | new", true
		}
		rows = append(rows, e.Time+" | "+e.Sha.Short()+" | "+history.CommitWhat(e.Msg, e.CommitMark)+byAuthor(e.Author, e.CommitMark)+" | "+
			labels+news)
	}
	return rows, anyNews
}

// changeLabels: what one change changed (items), as its row names it: a
// page by its name, a task by its title and what its reader
// calls it, which the task tools take.
func changeLabels(items []history.ChangeItem) string {
	var labels []string
	for _, item := range items {
		switch {
		case item.Task != "":
			labels = append(labels, strconv.Quote(item.Label)+" (task "+item.Task+")")
		case item.Href == "/tasks":
			labels = append(labels, strings.ToLower(item.Label))
		default:
			labels = append(labels, item.Label)
		}
	}
	return strings.Join(labels, ", ")
}

func (tl *Tools) listTags(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	counts := map[string]*[3]int{} // tag → pages, open tasks, done tasks
	count := func(tag string, column int) {
		if counts[tag] == nil {
			counts[tag] = &[3]int{}
		}
		counts[tag][column]++
	}
	listed, unlisted := listedWhole(tl.wk.Access.SeenPagesStrict(user, ""))
	unread := unlistedNote(unlisted)
	if unlisted != nil {
		listed = tl.wk.Access.VisiblePages(user)
	}
	for _, p := range listed {
		if !tl.wk.Access.CanFind(user, p.Slug) {
			continue
		}
		content, err := tl.pageText(p.Slug)
		if err != nil {
			unread = cmp.Or(unread, tl.unreadNote(p.Slug, err))
			continue
		}
		seen := map[string]bool{}
		for _, t := range mdtext.PageTags(content) {
			if !seen[t] {
				seen[t] = true
				count(t, 0)
			}
		}
	}
	all, whole := tl.wk.Access.TaskFiles.All(user)
	for _, t := range all {
		column := 2
		if search.TaskStatus(t) == "open" {
			column = 1
		}
		for tag := range tasksyntax.TaskTagsLower(t) {
			count(tag, column)
		}
	}
	unread = cmp.Or(unread, partNote(!whole))
	if len(counts) == 0 && unread != "" {
		return "No tags in what could be read." + unread, nil
	} else if len(counts) == 0 {
		return "No tags yet: neither pages (frontmatter tags:) nor tasks have any.", nil
	}
	tags := tasksyntax.SortedKeys(counts)
	sum := func(t string) int { c := counts[t]; return c[0] + c[1] + c[2] }
	sort.SliceStable(tags, func(i, j int) bool { return sum(tags[i]) > sum(tags[j]) })
	var lines []string
	for _, t := range tags {
		c := counts[t]
		lines = append(lines, fmt.Sprintf("%s | %d | %d | %d", t, c[0], c[1], c[2]))
	}
	lists, unreadSince := tl.mcpListsText(user)
	return "Tags in use, most used first; reuse these rather than inventing near-duplicates. " +
		"tag | pages | open tasks | done tasks:\n" + strings.Join(lines, "\n") + lists + cmp.Or(unread, unreadSince), nil
}

// mcpListsText: the task lists user sees, for list_tags: a list is where a
// task is (create_task's and update_task's list), not a tag. unread:
// partUnread where some of them or of their open tasks couldn't be read
// (Req.TasksPart), and then no list is said to have 0 open.
func (tl *Tools) mcpListsText(user asker.Asker) (text, unread string) {
	rq := &shared.Req{User: user}
	lists := tl.wk.Tasks.TaskListsFor(rq)
	open := map[string]int{}
	for _, t := range tl.wk.Tasks.OpenTasksFor(rq) {
		open[tasksyntax.TaskListRef(t, lists)]++
	}
	unread = partNote(rq.TasksPart)
	if len(lists) == 0 {
		return "", unread
	}
	var lines []string
	for _, ref := range tasksyntax.SortedKeys(lists) {
		said := tl.wk.Access.ListSpaceSaid(lists[ref].Owner, user)
		if said == "" {
			continue // of a space the user was taken off since the lists were read
		}
		facts := []string{fmt.Sprintf("%d open", open[ref]), said}
		if open[ref] == 0 && unread != "" {
			facts = facts[1:]
		}
		if lists[ref].LeftOut() && lists[ref].Private() && tl.wk.Tasks.HasMine(user) {
			facts = append(facts, "left out of My tasks")
		}
		lines = append(lines, "- "+ref+" ("+strings.Join(facts, "; ")+")")
	}
	inbox := "a new task names its list: only a signed-in user has an Inbox"
	if !tl.wk.Tasks.InboxOwner(user).Shared() {
		inbox = "a new task without a list is in the user's Inbox, which only they see; a list's tasks are seen by who is in its space"
	}
	return "\n\nTask lists (a task is in one list, its list, not a tag; " + inbox + "):\n" + strings.Join(lines, "\n"), unread
}

// zoneHelp: Zonewiki's documentation (manual.go), passages for a query, a doc
// or one of its sections, or the list of docs with their headings.
//
//zone:complex 20
func (tl *Tools) zoneHelp(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	var query, topic, heading string
	for _, a := range []struct {
		name string
		v    *string
	}{{"query", &query}, {"topic", &topic}, {"heading", &heading}} {
		s, err := strArg(args, a.name, false)
		if err != nil {
			return "", err
		}
		*a.v = strings.TrimSpace(s)
	}
	topic = strings.TrimSuffix(strings.ToLower(topic), ".md")
	docs := shared.ManualTopics()
	if len(docs) == 0 {
		return "", ToolErr("Zonewiki's documentation isn't installed with this server.")
	}
	var names []string
	paths := map[string]string{}
	for _, d := range docs {
		names = append(names, d.Name)
		paths[d.Name] = d.Path
	}
	if topic != "" {
		path, ok := paths[topic]
		if !ok {
			return "", ToolErr("No topic " + strconv.Quote(topic) + ". Topics: " + strings.Join(names, ", ") + ".")
		}
		text, err := shared.ReadDoc(path)
		if err != nil {
			return "", err
		}
		if heading == "" {
			return "topic: " + topic + "\n\n" + text, nil
		}
		lines := mdtext.SplitLines(text)
		start, end, ok := tl.sectionLines(lines, heading)
		if !ok {
			return "", ToolErr(tl.noHeading(topic, text, heading) + " Leave out heading for the whole doc.")
		}
		return "topic: " + topic + "\n\n" + store.TrimNewlines(strings.Join(lines[start:end], "")) + "\n", nil
	}
	if heading != "" {
		return "", ToolErr("heading needs a topic.")
	}
	if query != "" {
		limit, err := mcpInt(args, "limit", 5, 20)
		if err != nil {
			return "", err
		}
		hits := tl.wk.Shared.ManualFind(query, limit)
		if len(hits) == 0 {
			return "Nothing in Zonewiki's documentation matches. Try other words, or leave out query for the list of topics.", nil
		}
		var out []string
		for i, d := range hits {
			if d.Heading != "" {
				out = append(out, fmt.Sprintf("[%d] %s › %s\ntopic: %s\nheading: %s\n\n%s", i+1, d.Title, d.Heading, d.Topic, d.Heading, d.Text))
			} else {
				out = append(out, fmt.Sprintf("[%d] %s\ntopic: %s\n\n%s", i+1, d.Title, d.Topic, d.Text))
			}
		}
		return strings.Join(out, "\n\n---\n\n") + "\n\nThe whole section: zone_help with its topic and heading.", nil
	}
	out := []string{"Zonewiki's documentation: the README (what Zonewiki is, its features, setup) and the spec, " +
		"one doc per area. Read one with topic, a section with topic and heading."}
	for _, d := range docs {
		text, _ := shared.ReadDoc(d.Path)
		found := tl.wk.Shared.ManualHeadings(text)
		title := d.Name
		if len(found) > 0 {
			title = found[0].Text
		}
		out = append(out, "\n"+d.Name+": "+title)
		for _, h := range found[min(1, len(found)):] {
			if h.Level <= 3 {
				out = append(out, "  "+strings.Repeat("  ", max(0, h.Level-2))+h.Text)
			}
		}
	}
	return strings.Join(out, "\n"), nil
}

// searchRefused: why a search wasn't made (Search.PagesListed,
// TaskDocsFor): told to an asker who sees the part that couldn't be read,
// no place named; anything else, as the request's end, is the error.
func searchRefused(err error) error {
	if errors.Is(err, search.ErrPartUnread) {
		return ToolErr("Nothing was searched: a part of the wiki you see couldn't be read (Zonewiki's log says why). Try again later.")
	}
	return fmt.Errorf("the pages couldn't be listed, so nothing was searched: %w", err)
}

// retrieved: Search.Retrieve, or why it can't be answered (PagesListed),
// never "no matching sections": asked before it, and after it for a part
// that failed since. Who changed the pages last is read meanwhile
// (WhoChanged).
func (tl *Tools) retrieved(rq *shared.Req, query string, limit int, under string, quicknote bool) ([]*search.SearchDoc, error) {
	if err := tl.wk.Search.PagesListed(rq); err != nil {
		return nil, err
	}
	tl.wk.Pages.LastCommitsSoon(rq)
	hits := tl.wk.Search.Retrieve(rq, query, limit, under, quicknote)
	return hits, tl.wk.Search.PagesListed(rq)
}

func (tl *Tools) searchWiki(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	query, err := queryArg(args, true)
	if err != nil {
		return "", err
	}
	under, err := underArg(args)
	if err != nil {
		return "", err
	}
	if err := tl.underSeen(under, user); err != nil {
		return "", err
	}
	limit, err := mcpInt(args, "limit", 8, 20)
	if err != nil {
		return "", err
	}
	quicknote, err := boolArg(args, "notes")
	if err != nil {
		return "", err
	}
	rq := &shared.Req{User: user}
	hits, err := tl.retrieved(rq, query, limit, under, quicknote)
	if err != nil {
		return "", searchRefused(err)
	}
	tl.wk.Search.LogQuery(query, under, hits)
	out := tl.foundText(rq, hits, base)
	unread := partNote(tl.wk.Search.LeftOut(rq, textsearch.ParseQuery(query), under, quicknote))
	if len(out) == 0 && unread != "" {
		return "No matching sections or tasks in what could be read." + unread, nil
	} else if len(out) == 0 {
		return "No matching sections or tasks. Try other words, or list_pages to browse.", nil
	}
	return strings.Join(out, "\n\n---\n\n") + unread, nil
}

// foundText: search_wiki's hits, each as rq's user reads it; one whose page
// is gone or can't be read left out, which Search.LeftOut tells apart.
func (tl *Tools) foundText(rq *shared.Req, hits []*search.SearchDoc, base string) (out []string) {
	var by func(string, time.Time) string
	if slices.ContainsFunc(hits, func(d *search.SearchDoc) bool { return !d.IsTask() }) {
		by = tl.wk.Pages.WhoChanged(rq)
	}
	var lists map[string]wiki.ListInfo // the lists rq's user sees, read once for the tasks found
	var names wiki.TaskNames           // and what the tasks are called to them
	for i, d := range hits {
		if d.IsTask() {
			if lists == nil {
				lists, names = tl.wk.Tasks.TaskListsFor(rq), tl.wk.Tasks.TaskNames(rq.User)
			}
			out = append(out, fmt.Sprintf("[%d] ", i+1)+tl.mcpTaskText(names, d.WholeTask(), base, rq.User, lists))
			continue
		}
		body, ok := d.Body(tl.wk.Search)
		if !ok {
			continue
		}
		where := d.Title
		if path := d.Path(tl.wk.Search); path != "" {
			where += " › " + path
		}
		out = append(out, fmt.Sprintf("[%d] %s\nslug: %s\nedited: %s\nurl: %s%s%s\nfile: %s\n\n%s", i+1, where, d.Slug,
			tl.wk.Search.LastEdit(d, by), base, mdtext.PathURL("page", d.Slug), d.Anchor(tl.wk.Search), tl.hostFile(d.Slug), body))
	}
	return out
}

// underSeen: nil where user finds a page in the folder an argument under
// names ("" the whole wiki), in any case; else the refusal, or that the
// pages couldn't all be listed (anyPage).
func (tl *Tools) underSeen(under string, user asker.Asker) error {
	if under == "" {
		return nil
	}
	some, err := tl.anyPage(user, under, func(slug string) bool { return shared.InFolder(slug, under) })
	if err == nil && !some {
		err = ToolErr("No pages under " + strconv.Quote(under) + ". list_pages shows the slugs, whose folders are the part before the last '/'.")
	}
	return err
}

// anyPage: whether is holds of the slug of a page user finds in a list,
// one in folder or below it. None is said only of a listing with nothing
// unread there, of what they see alone (a place they don't, which can't be
// listed, cuts none short); of another, unless what was listed has one,
// the error (listedWhole), never "no such page".
func (tl *Tools) anyPage(user asker.Asker, folder string, is func(slug string) bool) (bool, error) {
	found := func(p wiki.PageFile) bool { return is(p.Slug) && tl.wk.Access.CanFind(user, p.Slug) }
	listed, err := listedWhole(tl.wk.Access.SeenPagesStrict(user, folder))
	if err != nil && slices.ContainsFunc(tl.linkPages(user).files, found) {
		return true, nil
	}
	return slices.ContainsFunc(listed, found), err
}

// listedWhole: a strict listing's answer (Access.SeenPagesStrict), its
// error, a part that couldn't be listed, as a refusal that names no place;
// why in the log.
func listedWhole(listed []wiki.PageFile, err error) ([]wiki.PageFile, error) {
	if err != nil {
		oplog.Logf("the pages a tool goes by couldn't all be listed: %v", err)
		return nil, ToolErr(pagesUnlisted)
	}
	return listed, nil
}

// pagesUnlisted: a tool's refusal where the pages it goes by, or the page
// it names, couldn't be asked of the store: no place named.
const pagesUnlisted = "Nothing was done: the wiki's pages couldn't all be listed (Zonewiki's log says why). Try again later."

// ── Dispatch ────────────────────────────────────────────────────────────────

// toolWrites: what a tool changes. A tool whose definition isn't
// readOnlyHint says which (TestMCPToolDefinitions), so a new writing tool
// can't be forgotten here.
type toolWrites int

const (
	// ToolWritesNothing: a tool that only reads, which a viewer and a
	// connection that only reads may call.
	ToolWritesNothing toolWrites = iota
	toolWritesTasks              // tasks only: no pages, so not under the page lock
	ToolWritesPages              // pages (and maybe tasks): run under the page lock (WithPagesLocked), as the routes that do are (writesPages); a Look's search before it
	toolWritesOwn                // what is the user's alone beside the wiki (what they watch): no page, no task, no lock
)

// mcpTool: a tool's function and what it writes. A tool that writes is none
// for a viewer, who isn't offered it either (toolList).
type mcpTool struct {
	Run func(tl *Tools, args jsonobj.Obj, base string, user asker.Asker) (string, error)
	// In place of Run, for a tool whose Writes is ToolWritesPages: run under
	// the page lock, whose value (ph) the door hands it.
	Write func(tl *Tools, ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error)
	// In place of Write, for a tool that searches long before it writes: run
	// without the lock. Its answer where nothing is to be written (write
	// nil), else what the door runs under the lock for the answer, for the
	// user as asked again there, which looks again at whatever it writes:
	// anything may have changed since.
	Look   func(tl *Tools, args jsonobj.Obj, base string, user asker.Asker) (answer string, write func(ph shared.PagesHeld, user asker.Asker) (string, error), err error)
	Writes toolWrites
	// In place of run, for a tool whose answer isn't text alone (read_file: an image).
	Content func(tl *Tools, args jsonobj.Obj, base string, user asker.Asker) ([]ToolContent, error)
}

// ToolTable: every tool mcp_tools.json defines, by name; the answer of each
// that writes pages says where strangers read them (sayingShown).
var ToolTable = sayingShown(map[string]mcpTool{
	"search_wiki":      {Run: (*Tools).searchWiki},
	"search_tasks":     {Run: (*Tools).searchTasks},
	"grep_wiki":        {Run: (*Tools).grepWiki},
	"read_page":        {Run: (*Tools).readPage},
	"list_pages":       {Run: (*Tools).listPages},
	"check_links":      {Run: (*Tools).checkLinks},
	"history":          {Run: (*Tools).history},
	"list_tags":        {Run: (*Tools).listTags},
	"zone_help":        {Run: (*Tools).zoneHelp},
	"read_guides":      {Run: (*Tools).readGuides},
	"read_file":        {Content: (*Tools).readFileTool},
	"write_page":       {Write: (*Tools).writePage, Writes: ToolWritesPages},
	"edit_page":        {Write: (*Tools).editPageTool, Writes: ToolWritesPages},
	"replace_in_pages": {Look: (*Tools).replaceInPages, Writes: ToolWritesPages},
	"append_to_page":   {Write: (*Tools).appendToPage, Writes: ToolWritesPages},
	"file_note":        {Write: (*Tools).fileNote, Writes: ToolWritesPages},
	"upload_file":      {Write: (*Tools).uploadFileTool, Writes: ToolWritesPages}, // a file and its commit, as a page's
	"rename_page":      {Write: (*Tools).renamePageTool, Writes: ToolWritesPages},
	"delete_page":      {Write: (*Tools).deletePageTool, Writes: ToolWritesPages},
	"restore_page":     {Write: (*Tools).restorePage, Writes: ToolWritesPages},
	"undo_changes":     {Write: (*Tools).undoChangesTool, Writes: ToolWritesPages},
	"rename_task_tag":  {Write: (*Tools).renameTaskTag, Writes: ToolWritesPages},      // the tag in tasks, and in the pages' embeds
	"create_task_list": {Write: (*Tools).createTaskListTool, Writes: ToolWritesPages}, // as the routes that make a list: none goes into a space as it ends
	"rename_task_list": {Write: (*Tools).renameTaskListTool, Writes: ToolWritesPages}, // the list on its tasks, and in the pages' embeds
	"create_task":      {Run: (*Tools).createTaskTool, Writes: toolWritesTasks},
	"update_task":      {Run: (*Tools).updateTaskTool, Writes: toolWritesTasks},
	"watch_page":       {Run: (*Tools).watchPageTool, Writes: toolWritesOwn},
	"tell":             {Run: (*Tools).tellTool, Writes: toolWritesOwn}, // what others are told: their watch files, no page
})

// writeTool: the tool changes the wiki (pages, notes, tasks).
func writeTool(name string) bool { return ToolTable[name].Writes != ToolWritesNothing }

func joinIDs(hits []semantic.IDScore) string {
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.ID
	}
	return strings.Join(ids, ", ")
}
