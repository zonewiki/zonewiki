// The MCP tools that read (search_wiki, grep_wiki, read_page, list_pages,
// check_links, list_tags, history, zone_help), and the table of all the
// tools with their dispatch (mcpToolTable, callMCPTool). The tools that
// write pages are in mcpwrite.go and mcpreplace.go, the task tools in
// mcptasks.go, read_guides in mcpguides.go, what they share in mcpargs.go;
// the protocol is in mcp.go.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/textsearch"
)

// ── Reading ─────────────────────────────────────────────────────────────────

// mcpPageLinks: for read_page, the pages that link to it and its links that
// lead nowhere, so the model sees where a page sits without reading others.
// Of the pages user may see; a link to one they may not isn't broken.
func (wk *Wiki) mcpPageLinks(slug, content string, user asker) string {
	var linking []string
	for _, b := range wk.findBacklinks(slug) {
		if wk.canSee(user, b.Slug) {
			linking = append(linking, b.Slug)
		}
	}
	shown := strings.Join(linking[:min(len(linking), backlinksShown)], ", ")
	if shown == "" {
		shown = "no other page"
	}
	if len(linking) > backlinksShown {
		shown += fmt.Sprintf(", … and %d more", len(linking)-backlinksShown)
	}
	out := fmt.Sprintf("\n\n---\nLinked from (%d): %s", len(linking), shown)
	if missing := wk.missingLinks(content, wk.slugSet(), slug, user); len(missing) > 0 {
		out += "\nBroken links (no such page): " + strings.Join(sortedKeys(missing), ", ")
	}
	if wk.semantic != nil {
		// As the page view's Related: pages close in meaning that aren't
		// linked either way, the connections not written down yet.
		wk.semantic.poke()
		_, targets := wk.pageMeta(wk.safePath(slug), slug)
		linked := maps.Clone(targets)
		for _, s := range linking {
			linked[s] = true
		}
		if related := wk.semantic.related(slug, wk.visibleSlugs(user), linked, 5); len(related) > 0 {
			out += "\nRelated, not linked (close in meaning): " + joinIDs(related)
		}
	}
	return out
}

func (wk *Wiki) readPage(args jsonObj, base string, user asker) (string, error) {
	raw, ok := jsonobj.As[string](args["slug"])
	if !ok || strings.TrimSpace(raw) == "" {
		return "", toolErr("slug must be a non-empty string")
	}
	slug := wk.mcpPageSlug(raw, user)
	if slug == "" {
		return "", toolErr("No page " + strconv.Quote(raw) + ". Use search_wiki or list_pages to find its slug.")
	}
	content, err := readPageText(wk.safePath(slug))
	if err != nil {
		return "", err
	}
	whole := content
	// The whole page's hash, whatever part is read: write_page's base_hash.
	head := "slug: " + slug + "\n" + wk.pageInfo(slug, base) + "\nhash: " + wk.keepGivenBase(content) + "\n"
	heading, err := strArg(args, "heading", false)
	if err != nil {
		return "", err
	}
	if heading = strings.TrimSpace(heading); heading != "" {
		lines := mdtext.SplitLines(content)
		start, end, ok := wk.sectionLines(lines, heading)
		if !ok {
			return "", toolErr(wk.noHeading(slug, content, heading) + " Leave out heading for the whole page.")
		}
		// Line numbers as grep_wiki gives them, so the two fit together.
		head += fmt.Sprintf("section: lines %d–%d of %d\n", start+1, end, len(lines))
		content = trimNewlines(strings.Join(lines[start:end], "")) + "\n"
	} else {
		head += wk.guideIDLine(slug, content, user)
	}
	return head + "\n" + content + wk.mcpTaskRefs(content, base, user) + wk.mcpLinkedTasks(slug, whole, base, user) + wk.mcpPageLinks(slug, content, user), nil
}

// isOrphan: no other page links to it. The home page and notes are reached
// otherwise (the module switcher), and the guide is read by the assistant,
// so they never are.
func (wk *Wiki) isOrphan(slug string, counts map[string]int) bool {
	return counts[slug] == 0 && !wk.isProtected(slug) && slug != guideSlug && !wk.isQuicknote(slug)
}

func (wk *Wiki) listPages(args jsonObj, base string, user asker) (string, error) {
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
	counts := wk.allBacklinkCounts(&Req{user: user})
	type row struct {
		mtime       int64
		slug, title string
	}
	var rows []row
	for _, p := range wk.visiblePages(user) {
		if !inFolder(p.Slug, under) || orphans && !wk.isOrphan(p.Slug, counts) || onlyQuicknote && !wk.inQuicknote(user, p.Slug) {
			continue
		}
		st, err := os.Stat(p.Path)
		if err != nil {
			continue
		}
		title, _ := wk.pageMeta(p.Path, p.Slug)
		rows = append(rows, row{st.ModTime().UnixNano(), p.Slug, title})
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
	if len(rows) == 0 {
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
			wk.fmtDate(unixNano(r.mtime)), counts[r.slug]))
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
		"slug | title | last edit | pages linking to it:\n" + strings.Join(lines, "\n"), nil
}

func (wk *Wiki) checkLinks(args jsonObj, base string, user asker) (string, error) {
	under, err := underArg(args)
	if err != nil {
		return "", err
	}
	// A link to a page user may not see isn't broken, nor suggested.
	slugs := wk.slugSet()
	var all []string
	byBase := map[string][]string{} // a page's last path part → the pages that have it
	for _, s := range wk.allSlugs() {
		if wk.canSee(user, s) {
			all = append(all, s)
			byBase[path.Base(s)] = append(byBase[path.Base(s)], s)
		}
	}
	var out []string
	total := 0
	for _, p := range wk.sortedPages() {
		if !inFolder(p.Slug, under) || !wk.canSee(user, p.Slug) {
			continue
		}
		content, err := readPageText(p.Path)
		if err != nil {
			continue
		}
		missing := wk.missingLinks(content, slugs, p.Slug, user)
		if len(missing) == 0 {
			continue
		}
		var links []string
		for _, link := range sortedKeys(missing) {
			if guess := linkGuess(mdtext.ToSlug(missing[link]), all, byBase); guess != "" {
				link += " (maybe [[" + guess + "]]?)"
			}
			links = append(links, link)
		}
		total += len(links)
		out = append(out, p.Slug+": "+strings.Join(links, ", "))
	}
	where := underWhere(under)
	if len(out) == 0 {
		return "No broken links" + where + ".", nil
	}
	return fmt.Sprintf("%d links%s point to pages that don't exist, on %d pages "+
		"(fix the link, or create the page):\n", total, where, len(out)) + strings.Join(out, "\n"), nil
}

// linkGuess: the page a broken link to name (a slug) was probably meant
// for, among all, the pages the asker sees (byBase: them by their last
// path part). The one page whose last path part is the link's comes
// first, as for a page moved into a folder ([[foo]] for journal/foo);
// with none or several, the closest slug, if one is close enough.
func linkGuess(name string, all []string, byBase map[string][]string) string {
	if same := byBase[path.Base(name)]; len(same) == 1 {
		return same[0]
	}
	if near := textsearch.CloseMatches(name, all, 1, 0.8); len(near) > 0 {
		return near[0]
	}
	return ""
}

// How much of a long line grep_wiki and replace_in_pages show.
const grepLineChars = 300

func cutLine(line string) string { return cutRunes(strings.TrimSpace(line), grepLineChars, " …") }

func (wk *Wiki) grepWiki(args jsonObj, base string, user asker) (string, error) {
	pattern, ok := jsonobj.As[string](args["pattern"])
	if !ok || strings.TrimSpace(pattern) == "" {
		return "", toolErr("pattern must be a non-empty string")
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
	found, err := wk.grepPages(user, pattern, ignoreCase)
	if rf, ok := refusalOf(err); ok {
		return "", toolErr("grep_wiki: " + rf.text())
	}
	var hits []GrepHit
	pages := map[string]bool{}
	for _, h := range found {
		if inFolder(h.Slug, under) {
			hits = append(hits, h)
			pages[h.Slug] = true
		}
	}
	where := underWhere(under)
	if len(hits) == 0 {
		return "No line" + where + " matches " + strconv.Quote(pattern) + ".", nil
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
	head := fmt.Sprintf("%d matching lines on %d pages%s", len(hits), len(pages), where)
	if len(hits) > limit {
		head += fmt.Sprintf(", the first %d shown (raise limit, or narrow the pattern or folder)", limit)
	}
	if !wk.cfg.GitEnabled {
		head += "; git isn't installed, so the pattern was matched as plain text"
	}
	return head + ":\n" + strings.Join(out, "\n"), nil
}

// fileLabel: a changed file as the model knows it, a page by its slug, the
// task files as tasks.
func fileLabel(fp string) string {
	if isTaskFile(fp) {
		return "tasks"
	}
	return strings.TrimSuffix(fp, ".md")
}

// isTaskFile: a file (relative to the wiki) in a tasks folder, the shared
// one or a user's.
func isTaskFile(fp string) bool {
	return strings.HasPrefix(fp, taskfiles.DirName+"/") || strings.Contains(fp, "/"+taskfiles.DirName+"/")
}

func noGit() error { return toolErr("There is no history: git isn't installed where Zonewiki runs.") }

func (wk *Wiki) history(args jsonObj, base string, user asker) (string, error) {
	if !wk.cfg.GitEnabled {
		return "", noGit()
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
		return "", toolErr("version needs the page's slug too")
	}
	if raw == "" {
		since, err := wk.dateArg(args, "since")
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
		if watched && !wk.mayWatch(user) {
			return "", toolErr(noWatchMsg)
		}
		of := changesOf{Since: since, Under: under, Outside: outside, Watched: watched}
		if via = onOneLine(via, clientNameMost); strings.EqualFold(via, "any") {
			of.Assistant = true
		} else {
			of.Via = via
		}
		return wk.recentChanges(of, limit, user), nil
	}
	slug, err := wk.pageOrSeenSlug(raw, user) // a deleted page has a history too
	if err != nil {
		return "", err
	}
	path := wk.safePath(slug)
	entries := wk.pageLog(user, path)
	if len(entries) == 0 {
		return "", toolErr("No history for " + strconv.Quote(raw) + ". Use list_pages to find its slug.")
	}
	if version != "" {
		return wk.pageChange(slug, path, entries, version)
	}
	var rows []string
	for _, e := range entries[:min(limit, len(entries))] {
		rows = append(rows, fmt.Sprintf("%s | %s | +%d -%d | %s", runePrefix(e.Sha, 7), e.Time, e.Added, e.Deleted,
			commitWhat(e.Msg, e.commitMark)+byAuthor(e.Author, e.commitMark)))
	}
	shown := fmt.Sprintf("all %d", len(entries))
	if len(rows) < len(entries) {
		shown = fmt.Sprintf("%d of %d", len(rows), len(entries))
	}
	state := ""
	if !exists(path) {
		state = " (deleted: restore_page brings back a version)"
	} else if wk.isUncommitted(path) {
		state = " (it has changes not committed yet, newer than the first version listed)"
	}
	return "Versions of " + slug + state + ", newest first (" + shown + "); version | when | lines added and " +
		"removed | what (\"through …\" after it: written by an assistant). history with a version shows " +
		"what it changed:\n" + strings.Join(rows, "\n"), nil
}

// byAuthor: " (by alice)" after a commit's message, " (by alice through
// Claude)" for what an assistant wrote through a connection (" (by alice
// through an assistant)" for one that names none, commitMark.through),
// "; from https://…" added where the write said where its text is from;
// nothing for Zonewiki's own.
func byAuthor(author string, m commitMark) string {
	who := strings.TrimSpace(m.through())
	if author != "" {
		who = "by " + author + m.through()
	}
	if who += fromWhere(m.Source); who == "" {
		return ""
	}
	return " (" + strings.TrimPrefix(who, "; ") + ")"
}

func versionOf(entries []GitEntry, version string) int {
	if !shaRE.MatchString(version) {
		return -1
	}
	return versionIndex(entries, version)
}

// pageChange: what one version changed on the page, as a diff.
func (wk *Wiki) pageChange(slug, path string, entries []GitEntry, version string) (string, error) {
	i := versionOf(entries, version)
	if i < 0 {
		return "", toolErr(strconv.Quote(version) + " is not a version of " + slug + "; history lists them.")
	}
	e := entries[i]
	diff, _ := wk.versionDiff(path, entries, e.Sha)
	if diff == "" {
		diff = "(no changes)"
	}
	return slug + ", version " + runePrefix(e.Sha, 7) + " of " + e.Time + ": " + e.Msg + "\n\n" + diff, nil
}

// recentChanges: the wiki's latest commits of, as user sees them
// (wikiChanges, Changes' filters), after the files with changes not
// committed yet.
func (wk *Wiki) recentChanges(of changesOf, limit int, user asker) string {
	since, under := of.Since, of.Under
	entries := wk.wikiChanges(user, of, limit)
	var out, pending []string
	for _, f := range wk.gitUncommittedFiles() {
		if !wk.canSeePath(user, f.Filepath) {
			continue
		}
		if label := fileLabel(f.Filepath); under == "" || inFolder(label, under) {
			if f.Rel != "" {
				pending = append(pending, label+" ("+f.Rel+")")
			} else {
				pending = append(pending, label+" (deleted)")
			}
		}
	}
	if len(pending) > 0 {
		out = append(out, "Not committed yet (edited in the browser or on disk): "+strings.Join(pending, ", "))
	}
	// The pages that mention the user and that they haven't opened since
	// (mentions.go): what their Updates says, for an assistant asked what
	// is new. Its reading the page is no look of theirs.
	if mentions := wk.mentionsFor(user); len(mentions) > 0 && under == "" {
		var named []string
		for _, m := range mentions {
			named = append(named, m.Slug+" (by "+m.By+", "+m.At.In(wk.zone()).Format("2006-01-02 15:04")+")")
		}
		out = append(out, "Pages that mention the user (@"+user.Name+"), not opened by them since: "+strings.Join(named, ", "))
	}
	where, when := underWhere(under), ""
	switch {
	case of.Via != "":
		where = " through " + of.Via + where
	case of.Assistant:
		where = " by an assistant" + where
	}
	if of.Outside {
		where = " with text from outside" + where
	}
	// What the user watches: of those changes only; and in any list, a
	// change that is news to them says so.
	fresh := wk.freshFor(user, wk.watchNewsFor(user, nil))
	if of.Watched {
		where = " to what the user watches" + where
		// Of what the asker sees (watchedItems), as Changes lists it: a
		// watch of a place it doesn't see is none to it, so the answer
		// doesn't tell a connection given less that there is one.
		if len(wk.watchedItems(user)) == 0 {
			return strings.Join(append(out, "The user watches nothing: watch_page watches a page or a folder for them."), "\n\n")
		}
	}
	if since != "" {
		when = " since " + since
	}
	if len(entries) == 0 {
		return strings.Join(append(out, "No changes"+where+when+"."), "\n\n")
	}
	var rows []string
	anyNews := false
	ct := wk.tasksOfChanges(user, entries, false)
	for _, e := range entries {
		var labels []string
		for _, item := range wk.changeItems(e, ct) {
			switch {
			case item.Task != "":
				labels = append(labels, strconv.Quote(item.Label)+" (task "+shortID(item.Task)+")")
			case item.Href == "/tasks":
				labels = append(labels, strings.ToLower(item.Label))
			default:
				labels = append(labels, item.Label)
			}
		}
		news := ""
		if fresh != nil && fresh(e) {
			news, anyNews = " | new", true
		}
		rows = append(rows, e.Time+" | "+runePrefix(e.Sha, 7)+" | "+commitWhat(e.Msg, e.commitMark)+byAuthor(e.Author, e.commitMark)+" | "+
			strings.Join(labels, ", ")+news)
	}
	newSays := ""
	if anyNews {
		newSays = " | new: a page the user watches, changed since they last looked at it"
	}
	theLimit := ""
	if len(rows) == limit {
		theLimit = ", the limit"
	}
	out = append(out, fmt.Sprintf("Changes%s%s, newest first (%d%s); when | version | what (\"through …\" after it: written by "+
		"an assistant) | pages and tasks%s:\n", where, when, len(rows), theLimit, newSays)+strings.Join(rows, "\n"))
	return strings.Join(out, "\n\n")
}

func (wk *Wiki) listTags(args jsonObj, base string, user asker) (string, error) {
	counts := map[string]*[3]int{} // tag → pages, open tasks, done tasks
	count := func(tag string, column int) {
		if counts[tag] == nil {
			counts[tag] = &[3]int{}
		}
		counts[tag][column]++
	}
	for _, p := range wk.visiblePages(user) {
		content, err := readPageText(p.Path)
		if err != nil {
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
	for _, t := range wk.taskFiles.All(user) {
		column := 2
		if taskStatus(t) == "open" {
			column = 1
		}
		for tag := range taskTagsLower(t) {
			count(tag, column)
		}
	}
	if len(counts) == 0 {
		return "No tags yet: neither pages (frontmatter tags:) nor tasks have any.", nil
	}
	tags := sortedKeys(counts)
	sum := func(t string) int { c := counts[t]; return c[0] + c[1] + c[2] }
	sort.SliceStable(tags, func(i, j int) bool { return sum(tags[i]) > sum(tags[j]) })
	var lines []string
	for _, t := range tags {
		c := counts[t]
		lines = append(lines, fmt.Sprintf("%s | %d | %d | %d", t, c[0], c[1], c[2]))
	}
	return "Tags in use, most used first; reuse these rather than inventing near-duplicates. " +
		"tag | pages | open tasks | done tasks:\n" + strings.Join(lines, "\n") + wk.mcpListsText(user), nil
}

// mcpListsText: the task lists user sees, for list_tags: a list is where a
// task is (create_task's and update_task's list), not a tag.
func (wk *Wiki) mcpListsText(user asker) string {
	lists := wk.taskLists(user)
	if len(lists) == 0 {
		return ""
	}
	open := map[string]int{}
	for _, t := range wk.taskFiles.Open(user) {
		open[taskList(t, lists)]++
	}
	var lines []string
	for _, ref := range sortedKeys(lists) {
		facts := []string{fmt.Sprintf("%d open", open[ref])}
		if lists[ref].Private() {
			facts = append(facts, "private: only the user sees it and its tasks")
		}
		if lists[ref].LeftOut() && (lists[ref].Private() || !wk.mineAssigns(user)) {
			facts = append(facts, "left out of My tasks")
		}
		lines = append(lines, "- "+ref+" ("+strings.Join(facts, "; ")+")")
	}
	inbox := "a new task without a list is in the Inbox"
	if !wk.inboxOwner(user).Shared() {
		inbox = "a new task without a list is in the user's Inbox, which only they see; a shared list's tasks everyone sees"
	}
	return "\n\nTask lists (a task is in one list, its list, not a tag; " + inbox + "):\n" + strings.Join(lines, "\n")
}

// zoneHelp: Zonewiki's documentation (manual.go), passages for a query, a doc
// or one of its sections, or the list of docs with their headings.
func (wk *Wiki) zoneHelp(args jsonObj, base string, user asker) (string, error) {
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
	docs := manualTopics()
	if len(docs) == 0 {
		return "", toolErr("Zonewiki's documentation isn't installed with this server.")
	}
	var names []string
	paths := map[string]string{}
	for _, d := range docs {
		names = append(names, d.name)
		paths[d.name] = d.path
	}
	if topic != "" {
		path, ok := paths[topic]
		if !ok {
			return "", toolErr("No topic " + strconv.Quote(topic) + ". Topics: " + strings.Join(names, ", ") + ".")
		}
		text, err := readDoc(path)
		if err != nil {
			return "", err
		}
		if heading == "" {
			return "topic: " + topic + "\n\n" + text, nil
		}
		lines := mdtext.SplitLines(text)
		start, end, ok := wk.sectionLines(lines, heading)
		if !ok {
			return "", toolErr(wk.noHeading(topic, text, heading) + " Leave out heading for the whole doc.")
		}
		return "topic: " + topic + "\n\n" + trimNewlines(strings.Join(lines[start:end], "")) + "\n", nil
	}
	if heading != "" {
		return "", toolErr("heading needs a topic.")
	}
	if query != "" {
		limit, err := mcpInt(args, "limit", 5, 20)
		if err != nil {
			return "", err
		}
		hits := wk.manualFind(query, limit)
		if len(hits) == 0 {
			return "Nothing in Zonewiki's documentation matches. Try other words, or leave out query for the list of topics.", nil
		}
		var out []string
		for i, d := range hits {
			if d.heading != "" {
				out = append(out, fmt.Sprintf("[%d] %s › %s\ntopic: %s\nheading: %s\n\n%s", i+1, d.title, d.heading, d.topic, d.heading, d.text))
			} else {
				out = append(out, fmt.Sprintf("[%d] %s\ntopic: %s\n\n%s", i+1, d.title, d.topic, d.text))
			}
		}
		return strings.Join(out, "\n\n---\n\n") + "\n\nThe whole section: zone_help with its topic and heading.", nil
	}
	out := []string{"Zonewiki's documentation: the README (what Zonewiki is, its features, setup) and the spec, " +
		"one doc per area. Read one with topic, a section with topic and heading."}
	for _, d := range docs {
		text, _ := readDoc(d.path)
		found := wk.manualHeadings(text)
		title := d.name
		if len(found) > 0 {
			title = found[0].text
		}
		out = append(out, "\n"+d.name+": "+title)
		for _, h := range found[min(1, len(found)):] {
			if h.level <= 3 {
				out = append(out, "  "+strings.Repeat("  ", max(0, h.level-2))+h.text)
			}
		}
	}
	return strings.Join(out, "\n"), nil
}

func (wk *Wiki) searchWiki(args jsonObj, base string, user asker) (string, error) {
	query, err := queryArg(args, true)
	if err != nil {
		return "", err
	}
	under, err := underArg(args)
	if err != nil {
		return "", err
	}
	if under != "" && !wk.anyPageIn(under, user) {
		return "", toolErr("No pages under " + strconv.Quote(under) + ". list_pages shows the slugs, " +
			"whose folders are the part before the last '/'.")
	}
	limit, err := mcpInt(args, "limit", 8, 20)
	if err != nil {
		return "", err
	}
	quicknote, err := boolArg(args, "notes")
	if err != nil {
		return "", err
	}
	rq := &Req{user: user}
	wk.lastCommitsSoon(rq) // who changed the pages last, while the search ranks (whoChanged)
	hits := wk.retrieve(rq, query, limit, under, quicknote)
	wk.logQuery(query, under, hits)
	if len(hits) == 0 {
		return "No matching sections or tasks. Try other words, or list_pages to browse.", nil
	}
	var by func(string, time.Time) string
	if slices.ContainsFunc(hits, func(d *SearchDoc) bool { return !d.isTask() }) {
		by = wk.whoChanged(rq)
	}
	var out []string
	for i, d := range hits {
		if d.isTask() {
			out = append(out, fmt.Sprintf("[%d] ", i+1)+wk.mcpTaskText(d.wholeTask(), base, user))
			continue
		}
		body, ok := d.body(wk)
		if !ok {
			continue // the page is gone
		}
		where := d.Title
		if path := d.path(wk); path != "" {
			where += " › " + path
		}
		out = append(out, fmt.Sprintf("[%d] %s\nslug: %s\nedited: %s\nurl: %s%s%s\nfile: %s\n\n%s", i+1, where, d.Slug,
			wk.lastEdit(d, by), base, pathURL("page", d.Slug), d.anchor(wk), wk.hostFile(d.Slug), body))
	}
	return strings.Join(out, "\n\n---\n\n"), nil
}

func (wk *Wiki) anyPageIn(folder string, user asker) bool {
	for _, p := range wk.visiblePages(user) {
		if inFolder(p.Slug, folder) {
			return true
		}
	}
	return false
}

// ── Dispatch ────────────────────────────────────────────────────────────────

// toolWrites: what a tool changes. A tool whose definition isn't
// readOnlyHint says which (TestMCPToolDefinitions), so a new writing tool
// can't be forgotten here.
type toolWrites int

const (
	toolWritesNothing toolWrites = iota
	toolWritesTasks              // tasks only: no pages, so not under pagesMu
	toolWritesPages              // pages (and maybe tasks): run under pagesMu, as the routes that do are (writesPages)
	toolWritesOwn                // what is the user's alone beside the wiki (what they watch): no page, no task, no lock
)

// mcpTool: a tool's function and what it writes. A tool that writes is none
// for a viewer, who isn't offered it either (toolList).
type mcpTool struct {
	run    func(wk *Wiki, args jsonObj, base string, user asker) (string, error)
	writes toolWrites
	// In place of run, for a tool whose answer isn't text alone (read_file: an image).
	content func(wk *Wiki, args jsonObj, base string, user asker) ([]toolContent, error)
}

// mcpToolTable: every tool mcp_tools.json defines, by name.
var mcpToolTable = map[string]mcpTool{
	"search_wiki":      {run: (*Wiki).searchWiki},
	"search_tasks":     {run: (*Wiki).searchTasks},
	"grep_wiki":        {run: (*Wiki).grepWiki},
	"read_page":        {run: (*Wiki).readPage},
	"list_pages":       {run: (*Wiki).listPages},
	"check_links":      {run: (*Wiki).checkLinks},
	"history":          {run: (*Wiki).history},
	"list_tags":        {run: (*Wiki).listTags},
	"zone_help":        {run: (*Wiki).zoneHelp},
	"read_guides":      {run: (*Wiki).readGuides},
	"read_file":        {content: (*Wiki).readFileTool},
	"write_page":       {run: (*Wiki).writePage, writes: toolWritesPages},
	"edit_page":        {run: (*Wiki).editPageTool, writes: toolWritesPages},
	"replace_in_pages": {run: (*Wiki).replaceInPages, writes: toolWritesPages},
	"append_to_page":   {run: (*Wiki).appendToPage, writes: toolWritesPages},
	"file_note":        {run: (*Wiki).fileNote, writes: toolWritesPages},
	"upload_file":      {run: (*Wiki).uploadFileTool, writes: toolWritesPages}, // a file and its commit, as a page's
	"rename_page":      {run: (*Wiki).renamePageTool, writes: toolWritesPages},
	"delete_page":      {run: (*Wiki).deletePageTool, writes: toolWritesPages},
	"restore_page":     {run: (*Wiki).restorePage, writes: toolWritesPages},
	"undo_changes":     {run: (*Wiki).undoChangesTool, writes: toolWritesPages},
	"rename_task_tag":  {run: (*Wiki).renameTaskTag, writes: toolWritesPages}, // the tag in tasks, and in the pages' embeds
	"create_task_list": {run: (*Wiki).createTaskListTool, writes: toolWritesTasks},
	"rename_task_list": {run: (*Wiki).renameTaskListTool, writes: toolWritesPages}, // the list on its tasks, and in the pages' embeds
	"create_task":      {run: (*Wiki).createTaskTool, writes: toolWritesTasks},
	"update_task":      {run: (*Wiki).updateTaskTool, writes: toolWritesTasks},
	"watch_page":       {run: (*Wiki).watchPageTool, writes: toolWritesOwn},
	"tell":             {run: (*Wiki).tellTool, writes: toolWritesOwn}, // what others are told: their watch files, no page
}

// writeTool: the tool changes the wiki (pages, notes, tasks).
func writeTool(name string) bool { return mcpToolTable[name].writes != toolWritesNothing }

// callMCPTool runs a tool for the request r, as its token's user: links in
// its answer use base-url (the settings file), else the address the client reached Zonewiki at,
// https behind a proxy that says so (siteURL, as every other address Zonewiki hands out).
func (wk *Wiki) callMCPTool(r *http.Request, name string, args jsonObj) ([]toolContent, error) {
	base := siteURL(wk.settings().BaseURL, r, "")
	tool, ok := mcpToolTable[name]
	if !ok {
		return nil, toolErr("Unknown tool: " + name)
	}
	if tool.writes == toolWritesPages {
		wk.pagesMu.Lock()
		defer wk.pagesMu.Unlock()
	}
	// Asked here first, for an answer that says why before the tool looks
	// at anything; the operations refuse the same on their own (canWrite,
	// mayWriteTasks).
	if tool.writes != toolWritesNothing && wk.changesNothing(userOf(r)) {
		return nil, toolErr(wk.noChangeMsg(userOf(r)).String())
	}
	// Which connection the call came through goes with the arguments, for
	// the commit's message (mcpMark); whatever a client sent under that
	// name is replaced.
	delete(args, viaArg)
	if via := viaOf(r); via != "" {
		args[viaArg], _ = json.Marshal(via)
	}
	var out []toolContent
	var err error
	if tool.content != nil {
		out, err = tool.content(wk, args, base, userOf(r))
	} else {
		var text string
		text, err = tool.run(wk, args, base, userOf(r))
		out = textContent(text)
	}
	// What an operation refused (a bad date, a page that isn't there, a
	// viewer's change to something shared), from wherever in the tool, is
	// the tool's error, which the model can correct.
	if rf, ok := refusalOf(err); ok {
		err = toolErr(rf.text())
	} else if errors.Is(err, taskfiles.ErrCorrupt) {
		err = toolErr("The tasks' storage can't be read right now; try again")
	}
	return out, err
}

func joinIDs(hits []idScore) string {
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.ID
	}
	return strings.Join(ids, ", ")
}
