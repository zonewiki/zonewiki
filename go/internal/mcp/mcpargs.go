// What the MCP tools share: reading their arguments, naming pages, link
// warnings, commit messages, a page's sections.

package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
	"zonewiki/internal/wiki"
)

// ── Arguments ───────────────────────────────────────────────────────────────

// earlierArgs: arguments an earlier tool list had, by tool, and what its
// answer says to a client that still sends one (unknownArgs).
var earlierArgs = map[string]map[string]string{
	"create_task": earlierTaskArgs,
	"update_task": earlierTaskArgs,
	"create_task_list": {
		"private": createListTakesSpace,
		"group":   createListTakesSpace,
	},
}

// earlierTaskArgs: earlierArgs of the tools that write a task.
var earlierTaskArgs = map[string]string{
	"notes":   "A task's text is its description: give it as description, not notes",
	"private": "A task is private by its list: give list (the name of one of the user's private lists; list_tags shows them), not private",
	"share":   "A move to another space is asked first: call without share, and with confirm once the answer gives one and the user said yes",
}

const createListTakesSpace = "create_task_list takes space (main, private, private/<name> or a space's name), not private or group"

// unknownArgs: a tool that writes refuses, before it runs, an argument its
// definition (mcp_tools.json) doesn't have: dropped without a word, what it
// was to say (whose task a file is for) would be lost and the write made
// elsewhere. The first such by name, or the words for one an earlier tool
// list had (earlierArgs). Nil for a tool that only reads, and for an
// argument that is null (as not given) or a client's own, which begins with
// "_" (_meta), or one of askedOfEveryWrite; ViaArg is no client's.
func unknownArgs(tool string, args jsonobj.Obj) error {
	if ToolTable[tool].Writes == ToolWritesNothing {
		return nil
	}
	has := toolArgs(tool)
	for _, k := range otherArgs(args, has...) {
		switch words := earlierArgs[tool][k]; {
		case args.Null(k) || strings.HasPrefix(k, "_") || slices.Contains(askedOfEveryWrite, k):
			continue
		case words != "":
			return ToolErr(words)
		}
		return ToolErr(tool + " has no argument " + tasksyntax.CutRunes(k, 60, "…") + ", so nothing was done. It takes: " + strings.Join(has, ", "))
	}
	return nil
}

// askedOfEveryWrite: the arguments the server's own instructions
// (mcp.go) ask for with every write. A tool that has none of the name
// passes over it: refused, a client that does as it is told would have
// to call again, and nothing of the write itself is lost with it. source
// with them: the message of every write that makes a commit records it
// (mcpMark), though the definitions name it only where a tool writes
// text.
var askedOfEveryWrite = []string{"guides", "summary", "source"}

// toolArgs: the arguments of tool as its definition has them, A–Z.
func toolArgs(tool string) []string {
	for _, def := range mcpTools {
		if def["name"] == tool {
			schema, _ := def["inputSchema"].(map[string]any)
			args, _ := schema["properties"].(map[string]any)
			return slices.Sorted(maps.Keys(args))
		}
	}
	return nil
}

func underArg(args jsonobj.Obj) (string, error) {
	s, err := strArg(args, "under", false)
	return pagefiles.CleanFolder(s), err
}

// underWhere: " under <folder>/" for an answer's text, "" for the whole wiki.
func underWhere(under string) string {
	if under == "" {
		return ""
	}
	return " under " + under + "/"
}

// givenArgs: args without those that are null: a client that fills in every
// argument sends null for one it doesn't give, never to clear a field.
func givenArgs(args jsonobj.Obj) jsonobj.Obj {
	given := maps.Clone(args)
	maps.DeleteFunc(given, func(k string, _ json.RawMessage) bool { return args.Null(k) })
	return given
}

var digitsRE = regexp.MustCompile(`^\d+$`)

// mcpInt: a whole-number argument (a string of digits too), clamped to 1…top.
func mcpInt(args jsonobj.Obj, name string, def, top int) (int, error) {
	if !args.Has(name) {
		return def, nil
	}
	n, ok := jsonobj.WholeNumber(args[name])
	if s, isStr := jsonobj.As[string](args[name]); isStr && digitsRE.MatchString(strings.TrimSpace(s)) {
		i, err := strconv.Atoi(strings.TrimSpace(s))
		n, ok = i, err == nil
	}
	if !ok {
		return 0, ToolErr(name + " must be a whole number")
	}
	return max(1, min(n, top)), nil
}

// strArg: a string argument with CRLF line ends as LF; a required one
// non-empty. Missing or null is "".
func strArg(args jsonobj.Obj, name string, required bool) (string, error) {
	s, ok := jsonobj.As[string](args[name])
	if !ok && !args.Null(name) {
		return "", ToolErr(name + " must be a string")
	}
	s = pagefiles.Newlines(s)
	if required && strings.TrimSpace(s) == "" {
		return "", ToolErr(name + " must be a non-empty string")
	}
	return s, nil
}

// queryArg: a search's query, at most textsearch.MaxQueryChars long (a
// search is a few words; textsearch says what a longer one costs).
func queryArg(args jsonobj.Obj, required bool) (string, error) {
	q, err := strArg(args, "query", required)
	if err == nil && textsearch.RuneLen(q) > textsearch.MaxQueryChars {
		err = ToolErr("query must be at most " + strconv.Itoa(textsearch.MaxQueryChars) + " characters: search with a few words")
	}
	return q, err
}

// boolArg: true or false; missing or null is false.
func boolArg(args jsonobj.Obj, name string) (bool, error) {
	b, ok := jsonobj.As[bool](args[name])
	if !ok && !args.Null(name) {
		return false, ToolErr(name + " must be true or false")
	}
	return b, nil
}

// listArg: a list of strings, or one string split by split; missing or
// null is none.
func listArg(args jsonobj.Obj, name, msg string, split func(string) []string) ([]string, error) {
	if args.Null(name) {
		return nil, nil
	}
	if s, ok := jsonobj.As[string](args[name]); ok {
		return split(s), nil
	}
	l, ok := jsonobj.As[[]json.RawMessage](args[name])
	out := make([]string, len(l))
	for i, x := range l {
		if out[i], ok = jsonobj.As[string](x); !ok {
			break
		}
	}
	if !ok {
		return nil, ToolErr(msg)
	}
	return out, nil
}

// idsArg: a list of ids (guide ids), a comma- or space-separated string too.
func idsArg(args jsonobj.Obj, name, msg string) (map[string]bool, error) {
	l, err := listArg(args, name, msg, func(s string) []string { return strings.Fields(strings.ReplaceAll(s, ",", " ")) })
	set := map[string]bool{}
	for _, s := range l {
		set[strings.TrimSpace(s)] = true
	}
	return set, err
}

// ── Pages ───────────────────────────────────────────────────────────────────

// mcpPageSlug: the existing page a slug-ish string names (a slug,
// "/page/<slug>", a full URL, "<slug>.md", or the page's name, "Git
// Remote"); "" when none, or when user may not see it. An error where
// whether a page user sees is there couldn't be told (Pages.Stat): neither
// "there" nor "not there", which a write would go on from. The slug is
// returned cleaned (path.Clean, as PageNamed judged it): "ops/../dev/a"
// is dev/a to every tool after, its links and its commit too.
func (tl *Tools) mcpPageSlug(raw string, user asker.Asker) (string, error) {
	raw = typedSlug(raw)
	for _, slug := range []string{raw, place.Slug(raw)} {
		if slug == "" {
			continue
		}
		switch tl.wk.Access.NameFor(user, slug) {
		case access.NameKept:
		case access.NameUnjudged:
			return "", tl.nameUnread(slug, user)
		default:
			continue
		}
		there, err := tl.wk.Pages.PageThere(nil, slug)
		if err != nil {
			return "", fmt.Errorf("whether %s is there couldn't be told: %w", slug, err)
		}
		if there {
			return path.Clean(slug), nil
		}
	}
	return "", nil
}

// namedPage: the existing page raw names (mcpPageSlug), refused where
// there is none user sees.
func (tl *Tools) namedPage(raw string, user asker.Asker) (string, error) {
	slug, err := tl.mcpPageSlug(raw, user)
	if err == nil && slug == "" {
		err = ToolErr("No page " + strconv.Quote(raw) + ". Use search_wiki or list_pages to find its slug.")
	}
	return slug, err
}

// slugInput: a page argument without what may come with a slug: the
// address up to /page/ and an #anchor.
func slugInput(raw string) string {
	raw = strings.TrimSpace(raw)
	if _, after, found := strings.Cut(raw, "/page/"); found {
		raw = after
	}
	raw, _, _ = strings.Cut(raw, "#")
	return raw
}

// typedSlug: slugInput's name without slashes around it and ".md" after it.
func typedSlug(raw string) string {
	return strings.TrimSuffix(strings.Trim(slugInput(raw), "/"), ".md")
}

// mcpNoFile: hostFile's answer where the wiki's store keeps no page as a
// file (storage.ErrNoFile: the SQLite store's), rather than a path that
// names nothing.
const mcpNoFile = "none (this wiki keeps its pages in its database, not as files)"

// hostFile: a page's file as the host sees it, so a client on the host can
// open or edit it: the host's wiki folder (ZONE_HOST_DATA) plus the slug,
// which is the file's path relative to the wiki (unset: SafePath's file,
// in the wiki's folder with its links followed); mcpNoFile where the
// store keeps no file for a page's name, whatever the host's folder is.
func (tl *Tools) hostFile(slug string) string {
	p := tl.wk.Access.SafePath(slug)
	switch {
	case p == "" && tl.wk.Access.PageNamed(slug):
		return mcpNoFile // a page's name, but no file: the store keeps none (storage.ErrNoFile)
	case tl.wk.Store.Cfg.HostData != "":
		return tl.wk.Store.Cfg.HostData + "/" + slug + ".md" // the host's path, as it was given
	case p != "":
		return p
	}
	return filepath.Join(tl.wk.Store.Cfg.Data, filepath.FromSlash(slug+".md")) // a name the store can't judge
}

func (tl *Tools) pageInfo(slug, base string, user asker.Asker) string {
	return "url: " + base + mdtext.PathURL("page", slug) + "\nfile: " + tl.hostFile(slug) + tl.wk.Access.PageSeenBy(slug, user)
}

// pageText: the text of the page slug, read through the store, undecodable
// bytes as U+FFFD; wiki.IsNoPage where it isn't there.
func (tl *Tools) pageText(slug string) (string, error) {
	text, err := tl.wk.Pages.PageText(nil, slug)
	return strings.ToValidUTF8(text, "�"), err
}

func (tl *Tools) existingPage(args jsonobj.Obj, name string, user asker.Asker) (string, error) {
	raw, err := strArg(args, name, true)
	if err != nil {
		return "", err
	}
	return tl.namedPage(raw, user)
}

// pageSlug: the slug a page of a name or slug has ("Tickets/BUG 1234" →
// "tickets/bug-1234"), as typed: "" where it names none.
func (tl *Tools) pageSlug(raw string) string {
	slug := place.Slug(typedSlug(raw))
	if slices.Contains(strings.Split(slug, "/"), "") {
		return ""
	}
	return slug
}

// usableSlug: pageSlug's slug, refused where raw names none.
func (tl *Tools) usableSlug(raw string) (string, error) {
	if slug := tl.pageSlug(raw); slug != "" {
		return slug, nil
	}
	return "", ToolErr(strconv.Quote(typedSlug(raw)) + " is not a usable page name")
}

// pageName: the slug a page of a name or slug has (pageSlug), whether or
// not it is there, as the name gate (access.NameFor) judges it for user:
// one in a place they don't see is refused as NotYours refuses it, saying
// nothing of whether the place is there, before the store is asked of
// it; others the name rules or the store refuse as unkeptName says.
func (tl *Tools) pageName(raw string, user asker.Asker) (string, error) {
	slug, err := tl.usableSlug(raw)
	if err != nil {
		return "", err
	}
	switch tl.wk.Access.NameFor(user, slug) {
	case access.NameKept:
		return slug, nil
	case access.NameUnseen:
		return "", ToolErr(tl.NotYours(slug, user))
	case access.NameUnjudged:
		return "", tl.nameUnread(slug, user)
	}
	return "", tl.unkeptName(slug, user)
}

// nameUnread: what a tool answers user, who sees slug's place, where the
// store couldn't be asked of it (access.NameUnjudged): what is wrong with
// the name where that is why (a link in its file's place), else
// pagesUnlisted, never "No page"; why in the log.
func (tl *Tools) nameUnread(slug string, user asker.Asker) error {
	err := tl.wk.Pages.NameUnread(user, slug, slug)
	if _, ok := refusal.RefusalOf(err); ok {
		return ToolErr(err.Error())
	}
	oplog.Logf("a page a tool names couldn't be looked up: %v", err)
	return ToolErr(pagesUnlisted)
}

// unkeptName: the refusal of a name outside the wiki or in a folder
// Zonewiki skips (_assets, _tasks, .git …), and where a file is on its
// way, which user is told if they may write there (content's
// UnsafeRefusal): asked only of a name the gate didn't call unseen.
func (tl *Tools) unkeptName(slug string, user asker.Asker) error {
	err := tl.wk.Pages.UnsafeRefusal(user, slug, slug, true)
	if _, ok := refusal.RefusalOf(err); ok {
		return ToolErr(err.Error())
	}
	return err
}

// newSlug: the slug a new page gets from a name or slug (pageName), also
// refused where user may not write: in spaces/ outside their own folder,
// a guide for anyone but an admin, anything for a viewer.
func (tl *Tools) newSlug(raw string, user asker.Asker) (string, error) {
	slug, err := tl.pageName(raw, user)
	if err != nil {
		return "", err
	}
	return tl.writableSlug(slug, user)
}

// writableSlug: slug, a name the gate keeps for user, refused where they
// may not write.
func (tl *Tools) writableSlug(slug string, user asker.Asker) (string, error) {
	if tl.wk.Access.ReadOnly(user, slug) {
		return "", ToolErr(tl.wk.Access.ReadOnlyWhy(user, slug).String())
	}
	if !tl.wk.Access.CanWrite(user, slug) {
		return "", ToolErr(tl.NotYours(slug, user))
	}
	return slug, nil
}

// linkPages: the pages a tool judges a link by, and asked for user:
// files, every page listed, slugs theirs, and the folders of the
// places user sees whose pages couldn't all be listed
// (Access.ListedAround): a link there is no dead one, as its page may be
// there, which the answer says (note).
type linkPages struct {
	files    []wiki.PageFile
	slugs    map[string]bool
	unlisted []string
}

func (tl *Tools) linkPages(user asker.Asker) linkPages {
	files, unlisted := tl.wk.Access.ListedAround(user)
	slugs := make(map[string]bool, len(files))
	for _, p := range files {
		slugs[p.Slug] = true
	}
	return linkPages{files, slugs, unlisted}
}

// linkStats: linkPages for what also asks every page for its links
// (FindBacklinks): the pages with their stamps (Shared.StatsAround), and
// what a link is judged by, its files left empty.
func (tl *Tools) linkStats(user asker.Asker) ([]pagefiles.PageStat, linkPages) {
	stats, unlisted := tl.wk.Shared.StatsAround(user)
	slugs := make(map[string]bool, len(stats))
	for _, p := range stats {
		slugs[p.Slug] = true
	}
	return stats, linkPages{slugs: slugs, unlisted: unlisted}
}

// dead: the links of missing (missingLinks) that lead to no page, A–Z;
// unsure where one of them leads into a folder that couldn't be listed.
func (lp linkPages) dead(missing map[string]string) (links []string, unsure bool) {
	for _, link := range tasksyntax.SortedKeys(missing) {
		if rel := missing[link]; rel != "" && lp.unlistedAt(rel) {
			unsure = true
		} else {
			links = append(links, link)
		}
	}
	return links, unsure
}

// unlistedAt: rel (a page or a folder, "" the whole wiki) lies in a folder
// that couldn't be listed.
func (lp linkPages) unlistedAt(rel string) bool {
	return slices.ContainsFunc(lp.unlisted, func(folder string) bool { return shared.InFolder(rel, folder) })
}

// note: partUnread where a part user sees couldn't be listed.
func (lp linkPages) note() string {
	if len(lp.unlisted) == 0 {
		return ""
	}
	return partUnread
}

// linksNote: note, also where a page user finds couldn't be read for its
// links (unread, FindBacklinks').
func (lp linkPages) linksNote(unread error) string {
	return cmp.Or(lp.note(), unlistedNote(unread))
}

// newNote: a write's note on the links it added that lead nowhere (added,
// newMissing's), so the model can fix a typo or create the page, and on
// one of them that couldn't be told.
func (lp linkPages) newNote(added map[string]string) string {
	out := ""
	dead, unsure := lp.dead(added)
	if len(dead) > 0 {
		out = "\nNote: these new links point to pages that don't exist (yet): " + strings.Join(dead, ", ")
	}
	if unsure {
		out += partUnread
	}
	return out
}

// errPartUnlisted: why a tool answers nothing, for the log; which part is
// logged where it was listed.
var errPartUnlisted = errors.New("the part asked for couldn't be listed")

// missingLinks: the links in content, a page at slug, that lead to no
// page of listed (linkMisses, from the page's From): each link as written
// → the rel it resolves to, to suggest a near match; "" for a link that
// resolves to none. Of the pages user finds (CanFind) alone: the wiki's
// guide, which who is outside the main space reads and finds in no list,
// may be there and not listed to them.
func (tl *Tools) missingLinks(content string, listed linkPages, slug string, user asker.Asker) map[string]string {
	masked, _ := mdtext.MaskCode(content)
	masked = tl.wk.Pages.Kinds.Strip(masked, nil) // an embed is no wikilink: [[tasks: …]], [[task:…]]
	sees := func(rel string) bool { return tl.wk.Access.CanFind(user, rel) }
	isPage := func(rel string) bool { return listed.slugs[rel] }
	return linkMisses(masked, content, tl.wk.Pages.LinksFrom(slug), sees, isPage)
}

// linkMisses: the [[wikilinks]] of masked (its code and embeds masked)
// and the markdown links of content (pages.MdLinkMisses), a text read
// from f, that lead to no page: each link as written → its rel. A
// wikilink's rel is its last candidate (place.LinkCandidates: the slug,
// else the name as written), asked of sees before anything else: a link
// to a page the reader may not see is never reported, whether or not the
// page is there, as "no such page" would tell which ones exist. It is
// missing where no candidate is a page, isPage asked only of a candidate
// sees. A link with no candidate (one that names no space) is reported
// by its text, → "", nothing asked.
func linkMisses(masked, content string, f place.From, sees, isPage func(rel string) bool) map[string]string {
	missing := map[string]string{}
	for _, m := range mdtext.WikilinkRE.FindAllStringSubmatch(masked, -1) {
		name, _, _ := mdtext.SplitWikilink(m[1])
		if name == "" {
			continue
		}
		cands := place.LinkCandidates(f, name)
		if len(cands) == 0 {
			missing["[["+name+"]]"] = ""
			continue
		}
		rel := cands[len(cands)-1]
		if !sees(rel) || slices.ContainsFunc(cands, func(c string) bool { return sees(c) && isPage(c) }) {
			continue
		}
		missing["[["+name+"]]"] = rel
	}
	maps.Copy(missing, pages.MdLinkMisses(content, f, sees, isPage))
	return missing
}

// newMissing: the links of missingLinks in new that old didn't have.
func (tl *Tools) newMissing(slug, old, new string, user asker.Asker, listed linkPages) map[string]string {
	added := tl.missingLinks(new, listed, slug, user)
	for link := range tl.missingLinks(old, listed, slug, user) {
		delete(added, link)
	}
	return added
}

// linkWarning: newNote on the links the write of new over old added.
func (tl *Tools) linkWarning(slug, old, new string, user asker.Asker) string {
	listed := tl.linkPages(user)
	return listed.newNote(tl.newMissing(slug, old, new, user, listed))
}

var notTitleRE = regexp.MustCompile(`[^a-z0-9]+`)

func normTitle(text string) string {
	return strings.TrimSpace(notTitleRE.ReplaceAllString(strings.ToLower(text), " "))
}

func lastPart(slug string) string { return slug[strings.LastIndex(slug, "/")+1:] }

// deletedSlug: the page raw names as written where it is gone and has
// versions user sees, its name not one a new page would get ("README",
// "Git Remote"): asked before the slugged name, which may be another
// page's; "" for any other, for a typed climb (place.Slug) and for the
// old name of the page under the slugged name (becameSlugged). Only
// a name the gate keeps for user is looked up, and only the versions they
// see count, so the answer tells of no page they may not see. An error
// where git couldn't give the versions: never taken for none.
func (tl *Tools) deletedSlug(raw string, user asker.Asker) (string, error) {
	typed := typedSlug(raw)
	slug, slugged := path.Clean(typed), place.Slug(typed)
	if slugged == "" || slug == slugged || !tl.wk.Store.Cfg.Caps.History || tl.wk.Access.NameFor(user, typed) != access.NameKept {
		return "", nil
	}
	if there, err := tl.wk.Pages.PageThere(nil, slug); there || err != nil {
		return "", err
	}
	entries, err := tl.wk.Pages.PageLog(user, false, tl.wk.Access.PagePathKey(slug))
	switch {
	case err != nil:
		return "", historyErr(err)
	case len(entries) == 0:
		return "", nil
	}
	if became, err := tl.becameSlugged(entries, slugged, user); became || err != nil {
		return "", err
	}
	return slug, nil
}

// becameSlugged: whether the page whose versions at its old name are old
// was renamed to slugged, by way of other names too, and is the page there,
// or was the last one there: the log of slugged goes on from old's newest
// version, the rename, and none since took the page away with another there
// after it. An error where slugged's place can't be looked into or its log
// not read: never taken for "not renamed".
func (tl *Tools) becameSlugged(old []history.GitEntry, slugged string, user asker.Asker) (bool, error) {
	switch tl.wk.Access.NameFor(user, slugged) {
	case access.NameUnjudged:
		return false, tl.nameUnread(slugged, user)
	case access.NameUnkept:
		if _, err := tl.wk.Access.PageStore().Stat(context.Background(), slugged); errors.Is(err, syscall.ENOTDIR) {
			return false, nil // a file where its folder would be: no page is there
		}
		return false, tl.unkeptName(slugged, user) // a link: the page may be behind it
	}
	log, err := tl.wk.Pages.PageLog(user, false, tl.wk.Access.PagePathKey(slugged))
	if err != nil {
		return false, historyErr(err)
	}
	i := slices.IndexFunc(log, func(e history.GitEntry) bool { return e.Sha == old[0].Sha })
	if i < 0 || i+1 == len(log) || log[i+1].Path != old[0].Path {
		return false, nil
	}
	since, gone := log[:i], func(e history.GitEntry) bool { return e.Gone }
	switch {
	case !slices.ContainsFunc(since, gone):
		return true, nil
	case slices.ContainsFunc(since[1:], gone):
		return false, nil
	}
	// Taken away by the newest version: a page there is one no version has yet.
	there, err := tl.wk.Pages.PageThere(nil, slugged)
	return !there && err == nil, err
}

// pageOrNewSlug: the page raw names as written, there or deleted
// (deletedSlug), else the page there under its slugged name, else the slug
// a new page of that name would get, for a tool that writes it.
func (tl *Tools) pageOrNewSlug(raw string, user asker.Asker) (string, error) {
	if slug, err := tl.deletedSlug(raw, user); err != nil {
		return "", err
	} else if slug != "" {
		return tl.writableSlug(slug, user)
	}
	if slug, err := tl.mcpPageSlug(raw, user); slug != "" || err != nil {
		return slug, err
	}
	return tl.newSlug(raw, user)
}

// pageOrSeenSlug: pageOrNewSlug for a tool that only reads (a deleted
// page's history, the guides for a page not yet written): a slug user may
// see, not one they may write, so a viewer or a connection that only reads
// asks too. One they may not see is refused as newSlug refuses it, saying
// nothing of whether it is there.
func (tl *Tools) pageOrSeenSlug(raw string, user asker.Asker) (string, error) {
	if slug, err := tl.mcpPageSlug(raw, user); slug != "" || err != nil {
		return slug, err
	}
	slug, err := tl.pageName(raw, user)
	if err == nil && !tl.wk.Access.CanSee(user, slug) {
		return "", ToolErr(tl.NotYours(slug, user))
	}
	return slug, err
}

// NotYours: the refusal of a page in a space's or a user's folder that
// isn't in user's own folder, or in a made space's folder of a space they
// aren't in, or of one in the main space where it isn't theirs (a
// connection not given it, a user not in it): each names the spaces that
// are theirs, and says nothing of whether the page exists; one in user's
// home says that it is going, where it is (HomeGoing); or of what no
// one may write whoever asks (wiki.NoOnesFolder: the name of spaces/
// itself, and every rel no store keeps: Dev/x, main/a/../x). Its folders
// are named as the layout keeps them (notYoursWords); slug is read as
// spelled, as the stores read names.
func (tl *Tools) NotYours(slug string, user asker.Asker) string {
	if why, ok := tl.wk.Pages.NoOnesFolder(slug); ok {
		return strconv.Quote(slug) + ": " + why.String()
	}
	w := notYoursWordsOf()
	q := strconv.Quote(slug)
	if place.MainHolds(slug) && !tl.wk.Access.Sees(place.Everyone(), user) {
		if yours := tl.yourSpaces(user, true); len(yours) > 0 {
			those := "those are "
			if !allWrite(yours) {
				those = "of those "
			}
			return q + ": " + w.main + " is the main space, which isn't among the spaces reached here; " + those + foldersSaid(yours)
		}
		return q + ": " + w.main + " is the main space, which isn't reached here, nor is any other space: only the wiki's guide is read"
	}
	if place.InSpaceFolder(slug) {
		if in := tl.yourSpaces(user, false); len(in) > 0 {
			return q + ": of " + w.spaces + ", only the folders of the spaces you are in are yours to read or write (" +
				foldersSaid(in) + ")"
		}
		return q + ": " + w.spaces + " holds the spaces' folders, which only a space's members see, and you are in no space"
	}
	going := tl.wk.Access.HomeGoing(user)
	if home := tl.wk.Access.PrivateFolder(user) + "/"; going && strings.HasPrefix(slug, home) {
		return q + ": " + home + " is your personal space, which is being deleted for good; your other private spaces aren't part of it"
	}
	if !going && tl.wk.Access.LacksPrivate(user) {
		return q + ": " + w.users + " holds the users' private folders, and this connection wasn't given yours"
	}
	if mine := tl.yourPrivate(user); len(mine) > 0 {
		return q + ": of " + w.users + ", only your own " + ownFoldersSaid(mine)
	}
	return q + ": " + w.users + " holds the users' private folders, which only their users see"
}

// notYoursWords: how NotYours names where the main
// space's pages are (main), the folder the made spaces' folders are in
// (spaces) and the one the users' are in (users).
type notYoursWords struct {
	main, spaces, users string
}

// notYoursWordsOf: NotYours' words: the main space's folder, the
// made spaces' at the wiki's top and the users' in ~/.
func notYoursWordsOf() notYoursWords {
	users, _, _ := strings.Cut(place.UserFolder(""), "/") // the first name of every user's folder
	return notYoursWords{main: place.MainFolder() + "/", spaces: "the wiki's top", users: users + "/"}
}

// yourPrivate: user's Private where it is there for them, as a refusal or
// the instructions name it, by its folders (PrivatePlaces: their own
// folder, then their other private spaces, but those kept inside it,
// which its name says): theirs alone, whose owner goes without saying.
func (tl *Tools) yourPrivate(user asker.Asker) []reached {
	var out []reached
	home := tl.wk.Access.PrivateFolder(user) + "/"
	for _, p := range tl.wk.Access.PrivatePlaces(user) {
		if name := p.LinkedFolder() + "/"; name == home || !strings.HasPrefix(name, home) {
			out = append(out, reached{name: name, in: liesIn(name), writes: tl.wk.Access.Writes(p, user), private: true})
		}
	}
	return out
}

// ownFoldersSaid: the folders of mine (yourPrivate, not empty) as NotYours
// says they are the asker's: "folder ~/alice/home/ is yours to read or
// write", "folders ~/alice/home/, ~/alice/journal/ are yours to read" to
// one who doesn't write there (a connection that only reads, a viewer).
func ownFoldersSaid(mine []reached) string {
	said := "folder " + namesSaid(mine) + " is yours to read"
	if len(mine) > 1 {
		said = "folders " + namesSaid(mine) + " are yours to read"
	}
	if allWrite(mine) {
		said += " or write"
	}
	return said
}

// yourSpaces: the spaces user reaches outside the main space, as a
// refusal or the instructions name them, by their folders: with own their
// Private (yourPrivate), then the made spaces they are in, A–Z, each with
// what they may do there (reachedAs).
func (tl *Tools) yourSpaces(user asker.Asker, own bool) []reached {
	var out []reached
	if own {
		out = tl.yourPrivate(user)
	}
	for _, p := range tl.wk.Access.SpacePlaces(user) {
		r := tl.reachedAs(user, p, p.LinkedFolder()+"/")
		r.in = liesIn(r.name)
		out = append(out, r)
	}
	return out
}

// reached: a space an asker reaches, by the name an assistant is told
// (its folder, "the main space"), where that folder lies, in words
// (liesIn; "" for the main space), whether they write there and own it,
// and whether it is of their Private, which they alone see.
type reached struct {
	name, in              string
	writes, owns, private bool
}

// reachedAs: the place p, which user reaches, named name, with what they
// may do there as this connection is given (Writes: not a reader, a
// viewer or a connection that only reads; OwnedBy, said only of who
// writes).
func (tl *Tools) reachedAs(user asker.Asker, p wiki.Place, name string) reached {
	writes := tl.wk.Access.Writes(p, user)
	return reached{name: name, writes: writes, owns: writes && tl.wk.Access.OwnedBy(p, user)}
}

// rolesSaid: what the asker does in each of rs, in words: "writes in
// dev/ (which they own) and only reads ops/", by the verbs
// of who is spoken of ("the user" or "you": writes or write, reads or
// read, they or you); owners only where own.
func rolesSaid(rs []reached, you, own bool) string {
	write, read, they := "writes in ", "only reads ", "they"
	if you {
		write, read, they = "write in ", "only read ", "you"
	}
	var writes, reads []reached
	for _, r := range rs {
		if !r.writes {
			reads = append(reads, r)
			continue
		}
		if r.owns && own {
			r.name += " (which " + they + " own)"
		}
		writes = append(writes, r)
	}
	var said []string
	if len(writes) > 0 {
		said = append(said, write+namesSaid(writes))
	}
	if len(reads) > 0 {
		said = append(said, read+namesSaid(reads))
	}
	return strings.Join(said, ", and ")
}

// allWrite: the asker writes in each of rs.
func allWrite(rs []reached) bool {
	return !slices.ContainsFunc(rs, func(r reached) bool { return !r.writes })
}

// namedAtMost: how many folders that lie in one a list of them names.
const namedAtMost = 10

// namesSaid: the names of rs, in their order, as every text that lists
// folders reached says them: of those that lie in one folder, which stand
// together, the first namedAtMost, then how many more and where ("and 290
// more under ~/carol/"). The main space, which lies in none, is always
// named.
func namesSaid(rs []reached) string {
	var said []string
	n := 0 // how many of the folder r lies in came so far, r too
	for i, r := range rs {
		if n++; i == 0 || r.in != rs[i-1].in {
			n = 1
		}
		last := i == len(rs)-1 || rs[i+1].in != r.in
		switch {
		case n <= namedAtMost:
			said = append(said, r.name)
		case last:
			said = append(said, fmt.Sprintf("and %d more %s", n-namedAtMost, r.in))
		}
	}
	return strings.Join(said, ", ")
}

// liesIn: where the folder name ("~/alice/journal/", "dev/") lies, in
// words: "under ~/alice/", "at the wiki's top".
func liesIn(name string) string {
	if in := path.Dir(strings.TrimSuffix(name, "/")); in != "." {
		return "under " + in + "/"
	}
	return "at the wiki's top"
}

// foldersSaid: the spaces rs as a refusal names them: "dev/, ops/" where the asker writes in each, else what they do in each
// ("you write in dev/, and only read ops/").
func foldersSaid(rs []reached) string {
	if allWrite(rs) {
		return namesSaid(rs)
	}
	return "you " + rolesSaid(rs, true, false)
}

// similarPages: existing pages whose title or file name is close to a new
// page's, so the model notices it may be extending a page rather than
// starting one. Who may find one (CanFind) is asked last, of those close
// alone: their titles are as listed (ListedTitle).
func (tl *Tools) similarPages(slug, title string, user asker.Asker) []wiki.PageRef {
	norm := func(names ...string) []string {
		var out []string
		for _, n := range names {
			if n = normTitle(n); n != "" {
				out = append(out, n)
			}
		}
		return out
	}
	want := norm(title, lastPart(slug))
	var found []wiki.PageRef
	stats, _ := tl.wk.Shared.StatsAround(user)
	rq := &shared.Req{User: user}
	for _, p := range stats {
		if p.Slug == slug {
			continue
		}
		otherTitle := tl.wk.Pages.ListedTitle(rq, p)
		close := false
		for _, b := range norm(otherTitle, lastPart(p.Slug)) {
			similar := textsearch.SimilarTo(b)
			for _, a := range want {
				close = close || similar(a) >= 0.8
			}
		}
		if close {
			found = append(found, wiki.PageRef{Slug: p.Slug, Title: otherTitle})
		}
	}
	found = slices.DeleteFunc(found, func(p wiki.PageRef) bool { return !tl.wk.Access.CanFind(user, p.Slug) })
	sort.Slice(found, func(i, j int) bool {
		if found[i].Slug != found[j].Slug {
			return found[i].Slug < found[j].Slug
		}
		return found[i].Title < found[j].Title
	})
	return found[:min(5, len(found))]
}

// ── Committing ──────────────────────────────────────────────────────────────
// Every write is its own git commit, its message's first line ending in
// "(MCP)" for who reads git log. The model's summary, when given, says what
// changed. After that line, a trailer names the connection the write came
// through ("Assistant: Claude", "Assistant: MCP token": CommitTrailers),
// which is what tells the history the model's changes from the user's
// (history.CommitMarkOf).

// ViaArg: the argument callMCPTool sets to the name of the connection a
// call came through ("" none: an MCP token). No client sets it: what one
// sends there is dropped.
const ViaArg = "\x00via"

// mcpMark: what ends the message of a commit a tool makes: " (MCP)", and
// the trailers naming its connection (or the token) and, when the call
// says, where its text is from (source); an error where that is no string,
// which the commit would lack without a word.
func mcpMark(args jsonobj.Obj) (commitwords.Subject, error) {
	via, _ := jsonobj.As[string](args[ViaArg])
	source, err := strArg(args, "source", false)
	return history.AssistantSuffix(via, source), err
}

func msgSuffix(args jsonobj.Obj) (commitwords.Subject, error) {
	s, err := strArg(args, "summary", false)
	if err != nil {
		return "", err
	}
	mark, err := mcpMark(args)
	if err != nil {
		return "", err
	}
	if s = tasksyntax.CutRunes(strings.Join(strings.Fields(s), " "), history.SourceMax, ""); s != "" {
		return commitwords.Subject(": "+s) + mark, nil
	}
	return mark, nil
}

func commitMsg(action commitwords.Subject, args jsonobj.Obj) (commitwords.Subject, error) {
	s, err := msgSuffix(args)
	return action + s, err
}

// ── Sections ────────────────────────────────────────────────────────────────

// sectionLines: the lines of the section under heading (any level; its
// text compared without markup and case), from the heading to before the
// next heading of the same or a higher level, subsections included. The
// lines are a whole text, split with their line breaks (mdtext.SplitLines).
func (tl *Tools) sectionLines(lines []string, heading string) (int, int, bool) {
	want := strings.ToLower(mdtext.PlainHeading(strings.TrimSpace(strings.TrimLeft(heading, "#"))))
	lineAt := func(offset int) int {
		for i, l := range lines {
			if offset -= len(l); offset < 0 {
				return i
			}
		}
		return len(lines)
	}
	headings := render.PageHeadings(strings.Join(lines, ""))
	for i, h := range headings {
		if strings.ToLower(mdtext.PlainHeading(h.Text)) != want {
			continue
		}
		for _, next := range headings[i+1:] {
			if next.Level <= h.Level {
				return lineAt(h.Start), lineAt(next.Start), true
			}
		}
		return lineAt(h.Start), len(lines), true
	}
	return -1, len(lines), false
}

// noHeading: the error for a heading the page doesn't have, naming those
// it has.
func (tl *Tools) noHeading(slug, content, heading string) string {
	var names []string
	for _, h := range render.PageHeadings(content) {
		names = append(names, strconv.Quote(h.Text))
	}
	list := strings.Join(names, ", ")
	if list == "" {
		list = "none"
	}
	return slug + " has no heading " + strconv.Quote(heading) + ". Its headings: " + list + "."
}
