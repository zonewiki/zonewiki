// The MCP tool replace_in_pages: a replacement over pages, of a text
// or a regex.

package mcp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/clientregex"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// ── replace_in_pages ────────────────────────────────────────────────────────
// A regex is Go's (RE2): no lookarounds or backreferences, but it can't
// backtrack for hours, and clientregex.Regex limits its size and stops it, so
// it runs in the server. The replacement names groups as \1 and
// \g<name> (goTemplate).

// changedLine is a line replace changed: its number, before and after,
// and how many matches.
type changedLine struct {
	number   int
	old, new string
	matches  int
}

// replaceLines: content with re replaced line by line, code (fenced
// blocks, inline spans) left alone unless includeCode, and the lines that
// changed; ctx's error once it has ended.
func replaceLines(ctx context.Context, content string, re *clientregex.Regex, repl func(body string, m []int) (string, error),
	includeCode bool) (string, []changedLine, error) {
	var out strings.Builder
	var changed []changedLine
	for i, l := range mdtext.FencedLines(mdtext.SplitLines(content)) {
		body := strings.TrimRight(l.Line, "\r\n")
		if l.InFence && !includeCode {
			out.WriteString(l.Line)
			continue
		}
		var code [][2]int
		if !includeCode {
			code = mdtext.InlineCodeSpans(body)
		}
		var b strings.Builder
		last, n := 0, 0
		err := re.Each(ctx, body, func(m []int) error {
			// A match touching inline code (an empty one: starting in it) stays.
			for _, c := range code {
				if c[0] < max(m[1], m[0]+1) && m[0] < c[1] {
					return nil
				}
			}
			r, err := repl(body, m)
			if err != nil {
				return err
			}
			b.WriteString(body[last:m[0]] + r)
			last = m[1]
			n++
			return nil
		})
		if err != nil {
			return "", nil, err
		}
		b.WriteString(body[last:])
		if n > 0 && b.String() != body {
			changed = append(changed, changedLine{i + 1, body, b.String(), n})
		}
		out.WriteString(b.String() + l.Line[len(body):])
	}
	return out.String(), changed, nil
}

// templateEscape: a backslash in a replacement and what it escapes.
var templateEscape = regexp.MustCompile(`(?s)\\(?:g<[^>]*>|[1-7][0-7]{2}|[1-9][0-9]?|.|$)`)

// badEscape: what no backslash in a replacement may escape, of what goTemplate
// gives no meaning: nothing, \0, three octal digits and ASCII letters.
var badEscape = regexp.MustCompile(`^(?:|0|[0-7]{3}|[a-zA-Z])$`)

// goTemplate: a replacement as Regexp.Expand takes it: \1, \g<1> and
// \g<name> are re's groups, \n, \r, \t and \\ what they are everywhere, and
// a $ is itself. Another escape of a letter, a \0, three octal digits (a
// character elsewhere, not a group and a digit) and a group re doesn't have
// (Expand would drop it without a word) are errors; a backslash before
// anything else stays as written.
func goTemplate(t string, re *regexp.Regexp) (string, error) {
	var bad error
	group := func(name string) string {
		n, err := strconv.Atoi(name)
		if err != nil {
			n = re.SubexpIndex(name)
		}
		if n < 0 || n > re.NumSubexp() {
			bad = fmt.Errorf("find has no group %s", strconv.Quote(strings.ReplaceAll(name, "$$", "$")))
		}
		return fmt.Sprintf("${%d}", n)
	}
	out := templateEscape.ReplaceAllStringFunc(strings.ReplaceAll(t, "$", "$$"), func(esc string) string {
		c := esc[1:]
		switch {
		case c == "n":
			return "\n"
		case c == "r":
			return "\r"
		case c == "t":
			return "\t"
		case c == `\`:
			return `\`
		case strings.HasPrefix(c, "g<"):
			return group(c[2 : len(c)-1])
		case badEscape.MatchString(c):
			bad = errors.New("bad escape " + esc)
		case c[0] >= '1' && c[0] <= '9':
			return group(c)
		}
		return esc
	})
	return out, bad
}

// goPattern: a regex with \Z, the end in other regex syntaxes, as RE2's \z.
func goPattern(p string) string {
	return strings.NewReplacer(`\\`, `\\`, `\Z`, `\z`).Replace(p)
}

type replaceHit struct {
	pages.PageNewText // the page, its new text and the stamp of the read it was made from
	old               string
	changed           []changedLine
}

// replaceSpec: replace_in_pages' arguments, read.
type replaceSpec struct {
	find, replace        string
	isRegex, includeCode bool
	dryRun               bool // the default: nothing written
	under                string
	maxPages, limit      int
	put                  int // the bytes a search put in place of matches so far
	re                   *clientregex.Regex
	template             string // replace as goTemplate gives it, for a regex
	badTemplate          error  // what goTemplate refuses in it
	literal              int    // the bytes of template that are its own
	groups               []int  // how often it names each group
}

// replaceArgs reads replace_in_pages' arguments, or says what is wrong
// with them.
//
//zone:complex 20
func (tl *Tools) replaceArgs(args jsonobj.Obj, user asker.Asker) (*replaceSpec, error) {
	spec := &replaceSpec{dryRun: true}
	var err error
	if spec.find, err = strArg(args, "find", true); err != nil {
		return nil, err
	}
	if args.Null("replace") {
		return nil, ToolErr("replace is missing, so nothing was done: give the text to put there, or an empty one to delete what find matches")
	}
	if spec.replace, err = strArg(args, "replace", false); err != nil {
		return nil, err
	}
	if strings.Contains(spec.find, "\n") {
		return nil, ToolErr("find is matched within a line, so it can't contain a line break. " +
			"For a passage spanning lines, use edit_page on each page.")
	}
	if spec.isRegex, err = boolArg(args, "regex"); err != nil {
		return nil, err
	}
	if spec.includeCode, err = boolArg(args, "include_code"); err != nil {
		return nil, err
	}
	if args.Has("dry_run") {
		var ok bool
		if spec.dryRun, ok = jsonobj.As[bool](args["dry_run"]); !ok {
			return nil, ToolErr("dry_run must be true or false")
		}
	}
	ignoreCase, err := boolArg(args, "ignore_case")
	if err != nil {
		return nil, err
	}
	if spec.isRegex {
		spec.re, err = clientregex.Compile(goPattern(spec.find), ignoreCase)
	} else {
		spec.re, err = clientregex.Literal(spec.find, ignoreCase)
	}
	if errors.Is(err, clientregex.ErrTooLarge) {
		return nil, ToolErr("find can't be searched for, so nothing was done: " + err.Error())
	} else if err != nil {
		msg := "find is not a valid regex: " + strings.TrimPrefix(err.Error(), "error parsing regexp: ")
		var perr *syntax.Error
		if errors.As(err, &perr) && (perr.Code == syntax.ErrInvalidPerlOp || perr.Code == syntax.ErrInvalidEscape) {
			msg += " (no lookarounds or backreferences here: match more and keep it with a group, \\1)"
		}
		return nil, ToolErr(msg)
	}
	spec.readTemplate()
	if spec.under, err = underArg(args); err != nil {
		return nil, err
	}
	if err := tl.underSeen(spec.under, user); err != nil {
		return nil, err
	}
	if spec.maxPages, err = mcpInt(args, "max_pages", 50, 1000); err != nil {
		return nil, err
	}
	if spec.limit, err = mcpInt(args, "limit", 50, 500); err != nil {
		return nil, err
	}
	return spec, nil
}

// readTemplate: replace read as a regex's replacement (goTemplate).
func (spec *replaceSpec) readTemplate() {
	template, bad := goTemplate(spec.replace, spec.re.Std())
	if bad != nil {
		bad = ToolErr("replace: " + bad.Error() + ` (groups are \1 or \g<name>, the whole match \g<0>; a literal backslash is \\)`)
	}
	spec.template, spec.badTemplate = template, bad
	// Its "$$" are a "$" each, its "${n}" the groups (goTemplate).
	rest := strings.ReplaceAll(template, "$$", "")
	spec.literal, spec.groups = len(rest)+(len(template)-len(rest))/2, make([]int, spec.re.Std().NumSubexp()+1)
	for more := true; more; {
		var name string
		if _, rest, more = strings.Cut(rest, "${"); more {
			name, rest, _ = strings.Cut(rest, "}")
			spec.literal -= len("${}") + len(name)
			if group, err := strconv.Atoi(name); err == nil && group >= 0 && group < len(spec.groups) {
				spec.groups[group]++
			}
		}
	}
}

// search: the pages under spec.under that user may write and the
// replacement changes, each with its new text; none and an error where
// clientregex.Timeout or ctx ended first. It holds no lock, so that nobody's
// save waits for it: what is written is looked at again under the lock
// (searchAgain).
func (spec *replaceSpec) search(ctx context.Context, wk *wiki.Wiki, user asker.Asker) ([]replaceHit, error) {
	spec.put = 0
	ctx, cancel := context.WithTimeout(ctx, clientregex.Timeout)
	defer cancel()
	listed, err := listedWhole(wk.Access.WritablePagesStrict(user, spec.under))
	if err != nil {
		return nil, err
	}
	listed = slices.DeleteFunc(listed, func(p pagefiles.PageFile) bool {
		return !shared.InFolder(p.Slug, spec.under) || !wk.Access.CanWrite(user, p.Slug)
	})
	var hits []replaceHit
	gone := false
	for _, p := range pagefiles.SortPages(listed) {
		if !wk.Access.CanWrite(user, p.Slug) { // not any more, since the listing
			gone = true
			continue
		}
		h, err := spec.hit(ctx, wk, p.Slug, nil)
		if err != nil {
			return nil, err
		}
		gone = gone || h.Slug == ""
		if len(h.changed) > 0 {
			hits = append(hits, h)
		}
	}
	if gone {
		if err := spec.stillListed(wk, user); err != nil {
			return nil, err
		}
	}
	return spec.stillWritable(wk, user, hits)
}

// searchAgain: hits, which search found, as the pages are now, asked under
// the page lock: without those user may no longer write and those gone or
// moved away, and each changed since matched anew, so that its change
// stays. A page that came, or began to match, after search read it isn't
// among them, as one that did after the write isn't.
func (spec *replaceSpec) searchAgain(ctx context.Context, wk *wiki.Wiki, user asker.Asker, hits []replaceHit) ([]replaceHit, error) {
	spec.put = 0
	ctx, cancel := context.WithTimeout(ctx, clientregex.Timeout)
	defer cancel()
	hits, err := spec.stillWritable(wk, user, hits)
	if err != nil {
		return nil, err
	}
	var now []replaceHit
	gone := false
	for _, before := range hits {
		h, err := spec.hit(ctx, wk, before.Slug, &before)
		if err != nil {
			return nil, err
		}
		gone = gone || h.Slug == ""
		if len(h.changed) > 0 {
			now = append(now, h)
		}
	}
	if gone {
		if err := spec.stillListed(wk, user); err != nil {
			return nil, err
		}
	}
	return now, nil
}

// stillListed: the error where the pages can't all be listed any more, asked
// once one is to be passed over: a page is gone, or not user's to write, too
// where its space's folder or a guide can't be read by now (a mount that
// went), which is no answer about the page.
func (spec *replaceSpec) stillListed(wk *wiki.Wiki, user asker.Asker) error {
	_, err := listedWhole(wk.Access.WritablePagesStrict(user, spec.under))
	return err
}

// stillWritable: those of hits that user may write now, their rights asked
// once the pages were read; where one isn't any more, stillListed's error.
func (spec *replaceSpec) stillWritable(wk *wiki.Wiki, user asker.Asker, hits []replaceHit) ([]replaceHit, error) {
	var writable []replaceHit
	for _, h := range hits {
		if wk.Access.CanWrite(user, h.Slug) {
			writable = append(writable, h)
		}
	}
	if len(writable) < len(hits) {
		if err := spec.stillListed(wk, user); err != nil {
			return nil, err
		}
	}
	return writable, nil
}

// hit: the page slug as it is now with the replacement made, the zero hit
// (no Slug) where it is gone; before's replacement, not matched again, where
// the page still holds the text that was made from (nil: none was).
func (spec *replaceSpec) hit(ctx context.Context, wk *wiki.Wiki, slug string, before *replaceHit) (replaceHit, error) {
	content, at, err := wk.Access.PageStore().Read(ctx, slug)
	h := replaceHit{PageNewText: pages.PageNewText{Slug: slug, At: at}, old: content}
	switch {
	case err != nil:
	case before != nil && before.old == content:
		h.Text, h.changed = before.Text, before.changed
	default:
		h.Text, h.changed, err = replaceLines(ctx, content, spec.re, spec.replacement, spec.includeCode)
	}
	if ctx.Err() != nil {
		return replaceHit{}, ToolErr(fmt.Sprintf("Nothing was replaced: the search took longer than %ds, or the call was given up. "+
			"Try a simpler find, or narrow under.", int(clientregex.Timeout.Seconds())))
	}
	if pages.IsNoPage(err) {
		return replaceHit{}, nil
	}
	if err == nil && len(h.Text) > max(pagefiles.TextMax, len(content)) {
		return replaceHit{}, ToolErr("Nothing was replaced: " + slug + " would be longer than a page may be (" + store.FormatSize(pagefiles.TextMax) + ").")
	}
	return h, err
}

// replacement: what is put in place of the match m of body; the error of
// what goTemplate refuses, so only once something matches, and of a search
// that puts in more than a page may hold, before it is made.
func (spec *replaceSpec) replacement(body string, m []int) (string, error) {
	if spec.put += spec.replacedLen(m); spec.put > pagefiles.TextMax {
		return "", ToolErr("Nothing was replaced: the text put in place of what find matches comes to more than " +
			store.FormatSize(pagefiles.TextMax) + ". Shorten replace, or narrow find or under.")
	}
	if !spec.isRegex {
		return spec.replace, nil
	}
	return string(spec.re.Std().ExpandString(nil, spec.template, body, m)), spec.badTemplate
}

// replacedLen: how long the text put in place of the match m is.
func (spec *replaceSpec) replacedLen(m []int) int {
	if !spec.isRegex {
		return len(spec.replace)
	}
	n := spec.literal
	for group, times := range spec.groups {
		n += times * (m[2*group+1] - m[2*group]) // 0 for one that took no part: -1 both
	}
	return n
}

// inPagesYouMayChange: " in pages you may change" where user reads a page
// under the folder that they can't change, which hits passes over; ""
// where they may change all they read there, and where the pages can't be
// listed: nothing was to be written there.
func (tl *Tools) inPagesYouMayChange(user asker.Asker, under string) string {
	seen, err := listedWhole(tl.wk.Access.SeenPagesStrict(user, under))
	if err == nil && slices.ContainsFunc(seen, func(p pagefiles.PageFile) bool {
		return shared.InFolder(p.Slug, under) && !tl.wk.Access.CanWrite(user, p.Slug)
	}) {
		return " in pages you may change"
	}
	return ""
}

// replaceWrites: the pages of hits as ReplacePagesOp writes them, each
// with its new text and the stamp of the read it was made from.
func replaceWrites(hits []replaceHit) []pages.PageNewText {
	pages := make([]pages.PageNewText, len(hits))
	for i, h := range hits {
		pages[i] = h.PageNewText
	}
	return pages
}

// dryRunReport: what a dry run answers: the changed lines, at most
// spec.limit of them. what: "<counted><where><code>", as the write says it.
func (spec *replaceSpec) dryRunReport(hits []replaceHit, what string) string {
	var out []string
	shown, lines := 0, 0
	for _, h := range hits {
		lines += len(h.changed)
	}
	for _, h := range hits {
		if shown >= spec.limit {
			break
		}
		out = append(out, "", h.Slug)
		for _, c := range h.changed[:min(len(h.changed), spec.limit-shown)] {
			out = append(out, fmt.Sprintf("  %d: - %s", c.number, cutLine(c.old)), fmt.Sprintf("  %d: + %s", c.number, cutLine(c.new)))
			shown++
		}
	}
	head := "Dry run, nothing written: would replace " + what
	if shown < lines {
		head += fmt.Sprintf("; the first %d of %d changed lines shown (raise limit to see more)", shown, lines)
	}
	head += ". Call again with dry_run=false to write them, in one commit per space."
	if len(hits) > spec.maxPages {
		head += fmt.Sprintf(" That is more pages than max_pages (%d): raise it, or narrow find or under.", spec.maxPages)
	}
	return head + "\n" + strings.Join(out, "\n")
}

// counted: what hits come to as every answer says it: "<n> occurrences on
// <n> pages<where><code>".
func (spec *replaceSpec) counted(hits []replaceHit) string {
	total := 0
	for _, h := range hits {
		for _, c := range h.changed {
			total += c.matches
		}
	}
	return fmt.Sprintf("%d %s on %d %s", total, history.Plural(total, "occurrence"), len(hits), history.Plural(len(hits), "page")) +
		underWhere(spec.under) + spec.outsideCode()
}

// outsideCode: " outside code" where code is left alone.
func (spec *replaceSpec) outsideCode() string {
	if spec.includeCode {
		return ""
	}
	return " outside code"
}

// nothingMatches: the answer where no page is to be changed.
func (tl *Tools) nothingMatches(spec *replaceSpec, user asker.Asker) string {
	return "Nothing" + underWhere(spec.under) + " matches " + strconv.Quote(spec.find) + spec.outsideCode() +
		tl.inPagesYouMayChange(user, spec.under) + "."
}

// replaceInPages is replace_in_pages' Look: it searches without the page
// lock, which a dry run never takes, and hands on what writes the pages
// found, as they are under the lock (searchAgain).
func (tl *Tools) replaceInPages(args jsonobj.Obj, base string, user asker.Asker) (string, func(ph shared.PagesHeld, user asker.Asker) (string, error), error) {
	spec, err := tl.replaceArgs(args, user)
	if err != nil {
		return "", nil, err
	}
	free, err := tl.searchSlot(user, "Nothing was replaced")
	if err != nil {
		return "", nil, err
	}
	defer free()
	hits, err := spec.search(tl.Ctx, tl.wk, user)
	if err != nil {
		return "", nil, err
	}
	if len(hits) == 0 {
		return tl.nothingMatches(spec, user), nil, nil
	}
	if spec.dryRun {
		return spec.dryRunReport(hits, spec.counted(hits)), nil, nil
	}
	if len(hits) > spec.maxPages {
		return "", nil, ToolErr(fmt.Sprintf("%s would change %d pages, more than max_pages (%d); nothing was "+
			"written. Check with dry_run, then raise max_pages, or narrow find or under.", strconv.Quote(spec.find), len(hits), spec.maxPages))
	}
	return "", func(ph shared.PagesHeld, user asker.Asker) (string, error) {
		hits, err := spec.searchAgain(tl.Ctx, tl.wk, user, hits)
		if err != nil {
			return "", err
		}
		if len(hits) == 0 {
			return tl.nothingMatches(spec, user), nil
		}
		return tl.replaceHits(ph, spec, hits, args, user)
	}, nil
}

// replaceHits writes hits, looked at under ph's lock, and says what it did.
func (tl *Tools) replaceHits(ph shared.PagesHeld, spec *replaceSpec, hits []replaceHit, args jsonobj.Obj, user asker.Asker) (string, error) {
	var slugs []string
	for _, h := range hits {
		slugs = append(slugs, h.Slug)
	}
	if err := tl.checkGuides(args, slugs, user); err != nil {
		return "", err
	}
	// The commits name no page and no count: whoever reads the history sees
	// the pages of them they may see, and how many there were in all would
	// tell of the others.
	find := strconv.Quote(tasksyntax.CutRunes(spec.find, 60, "…"))
	msg, err := commitMsg(commitwords.PagesReplaced.Say(find), args)
	if err != nil {
		return "", err
	}
	what := "pages before replacing " + find
	replaced, err := tl.wk.Pages.ReplacePagesOp(ph, user, replaceWrites(hits), msg, what)
	if err != nil {
		return "", err
	}
	pending := pages.PendingPagesNote(replaced.Kept, what)
	listed, added := tl.linkPages(user), map[string]string{}
	for _, h := range hits {
		maps.Copy(added, tl.newMissing(h.Slug, h.old, h.Text, user, listed))
	}
	unversioned := tl.unversionedPages(ph, slugs...)
	commits := ", in one commit"
	if replaced.Stores > 1 {
		commits = fmt.Sprintf(", in %d commits, one per space", replaced.Stores)
	}
	out := "Replaced " + spec.counted(hits) + unversioned.commits(commits) + ": " + strings.Join(slugs, ", ")
	return out + pending + unversioned.note() + listed.newNote(added), nil
}

// closeInContent: for a new page (semantic search only), the existing pages
// closest to it in meaning, which a similar name doesn't catch (a crash
// analysis written up anew when the ticket's page already covers it).
// Pages it links to, or already named for a similar name, are left out.
func (tl *Tools) closeInContent(slug, content string, named map[string]bool, user asker.Asker) string {
	if tl.wk.Search.Semantic == nil {
		return ""
	}
	known := tl.wk.Access.VisibleSlugs(user)
	delete(known, slug)
	exclude := maps.Clone(named)
	for s := range pagefiles.PageLinkTargets(content, tl.wk.Pages.LinksFrom(slug), tl.wk.Pages.Kinds) {
		exclude[s] = true
	}
	close := tl.wk.Search.Semantic.RelatedToText(slug, content, known, exclude, 3)
	if len(close) == 0 {
		return ""
	}
	return "\nNote: the pages closest to it in content: " + joinIDs(close) +
		". If one already covers this topic, merge this page there (edit_page) and " +
		"delete_page this one; else consider linking them."
}
