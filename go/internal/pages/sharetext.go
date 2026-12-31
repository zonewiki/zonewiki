// A page's text as a stranger may read it, one with a share link and no
// account: what its author wrote, without the names Zonewiki or a link put
// in it of anything the link doesn't reach. A pure function of the text and
// of what the link reaches; it reads no store and asks no access question.
//
// It is the first of two gates. This one reads the text as mdtext.MaskCode
// tells code from words; the render tells them apart in its own way, so
// the web asks again of what the render made (web/sharerender.go,
// render.ForStrangers), and doesn't trust that a text went through here.

package pages

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"zonewiki/internal/embeds"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
)

// shareView: what a page's text is made fit for strangers with: where its
// links resolve from, the pages the link reaches (by rel, as
// place.ResolveLink gives one), the kinds of embed the wiki has and its own
// addresses (the request's host, base-url's and each of the hosts setting).
type shareView struct {
	from    place.From
	page    string // the page's own rel: its sections are its own (shareText sets it)
	reaches func(rel string) bool
	kinds   *embeds.Kinds
	own     *mdtext.WikiAddresses
}

// sharedWords: a page's words fit for strangers. Text (its frontmatter
// left out) and Sources are markdown, for the share's own render alone: a
// link's target is still in them. Title and Tldr are plain words.
type sharedWords struct {
	Title, Tldr, Text string
	Sources           []string
}

// aTask: the words an embed of any kind is for a stranger.
const aTask = "(a task)"

// of: shareText for the page slug, whose links resolve from there. One that
// is no page's name has the zero From, from which no link leads anywhere.
func (v shareView) of(content, slug string) sharedWords {
	v.from, _ = place.FromPage(slug)
	return v.shareText(content, slug)
}

// titleOf: of's Title alone, for a list of many pages: only the text up to
// the title is cleaned where nothing in it can reach past it.
func (v shareView) titleOf(content, slug string) string {
	v.from, _ = place.FromPage(slug)
	v.page = slug
	_, body := mdtext.ParseFrontmatter(content)
	if head, ok := mdtext.ToTitle(body); ok && endsByItself(head) {
		head = v.markdown(head)
		if _, ok := mdtext.ToTitle(head); ok { // no address before the title took it along
			return v.title(head, slug)
		}
	}
	return v.title(v.markdown(body), slug)
}

// endsByItself: head, a text up to the end of a line, is cleaned as it is with
// the rest behind it. A comment, a tag, a link and an embed may end lines
// later, an address at a line's end that is none to it, and a "---" that
// opens the text may be closed by one that only the cleaning lays bare.
func endsByItself(head string) bool {
	return strings.HasSuffix(head, "\n") && !strings.ContainsAny(head, "<[]") && !strings.HasPrefix(strings.TrimSpace(head), "---")
}

// title: the title of the page slug, its text cleaned.
func (v shareView) title(cleaned, slug string) string {
	return v.plain(mdtext.PageTitle(cleaned, slug))
}

// shareText: the page slug's content as strangers read it. Its title is
// the one its text has without its comments: a "# " line in one is none.
func (v shareView) shareText(content, slug string) sharedWords {
	v.page = slug
	meta, body := mdtext.ParseFrontmatter(content)
	out := sharedWords{Tldr: v.plain(meta.Tldr), Text: v.markdown(body)}
	out.Title = v.title(out.Text, slug)
	for _, s := range meta.Sources {
		out.Sources = append(out.Sources, v.markdown(s))
	}
	return out
}

// markdown: text without its HTML comments, and outside its code each embed
// as aTask, each wikilink to what the link doesn't reach and each of the
// wiki's addresses that is words as mdtext.AnotherPage.
func (v shareView) markdown(text string) string {
	masked, stash := mdtext.MaskCode(withoutComments(text))
	for _, k := range v.kinds.All() {
		masked = k.Pattern().ReplaceAllLiteralString(masked, aTask)
	}
	masked = v.wikilinks(masked, stash)
	return mdtext.UnmaskCode(v.hideAddresses(masked), stash)
}

// maxShareRounds: how often a text is read again for what taking a comment
// out of it made of its code. Past it the rest goes too.
const maxShareRounds = 50

// withoutComments: text without its HTML comments, one without its end up
// to the text's. A comment ends at its "-->" even where that reads as code
// (a comment that holds a fence), so what is code is asked again after it.
func withoutComments(text string) string {
	for range maxShareRounds {
		masked, stash := mdtext.MaskCode(text)
		if !strings.Contains(masked, "<!--") {
			return text
		}
		var b strings.Builder
		rest, again := masked, false
		for !again {
			before, comment, open := strings.Cut(rest, "<!--")
			b.WriteString(mdtext.UnmaskCode(before, stash))
			if !open {
				break
			}
			var inside string
			inside, rest, open = strings.Cut(comment, "-->")
			if !open || strings.Contains(mdtext.UnmaskCode(inside, stash), "-->") {
				_, after, _ := strings.Cut(mdtext.UnmaskCode(comment, stash), "-->")
				b.WriteString(after)
				again = true
			}
		}
		text = b.String()
	}
	before, _, _ := strings.Cut(text, "<!--")
	return before
}

// wikilinks: masked with each wikilink the link doesn't reach as
// mdtext.AnotherPage, and so what is written as one with brackets in it.
func (v shareView) wikilinks(masked string, stash []string) string {
	var b strings.Builder
	at := 0
	for _, s := range mdtext.BracketLinks(masked) {
		m, words := masked[s[0]:s[1]], mdtext.AnotherPage
		if mdtext.WikilinkRE.FindString(m) == m {
			words = v.wikilink(m, stash)
		}
		b.WriteString(masked[at:s[0]] + words)
		at = s[1]
	}
	return b.String() + masked[at:]
}

// wikilink: the wikilink m, as it is where it names a section of its own
// page or a page the link reaches. One there without a label gets the
// page's own name for it: its folders and its space, which it is written
// with, are no stranger's to know. Another page's section goes: whether that
// page still has it, and shows it, isn't known here, and it may be named
// after a page the link doesn't reach.
func (v shareView) wikilink(m string, stash []string) string {
	l := mdtext.ParseWikilink(m)
	page := strings.TrimSpace(mdtext.UnmaskCode(l.Page, stash))
	if page == "" {
		return m
	}
	rel, ok := place.ResolveLink(v.from, page, v.reaches)
	if !ok || !v.reaches(rel) {
		return mdtext.AnotherPage
	}
	if rel != v.page {
		l.Section, l.HasSection = "", false
	}
	return l.OwnName().String()
}

// hideAddresses: masked with each of the wiki's addresses that is words as
// mdtext.AnotherPage, an autolink's brackets with it. A link's target
// stays, for the render to open or drop: it shows the words before it.
func (v shareView) hideAddresses(masked string) string {
	found := v.own.Find(masked)
	if len(found) == 0 {
		return masked
	}
	// Every name with spaces is a target, there or not: the web encodes it so.
	targets, _ := mdRefs(masked, func(string) bool { return true }, nil)
	var spans [][2]int
	for _, r := range append(targets, attrRefs(masked, true)...) {
		spans = append(spans, [2]int{r.start, r.end})
	}
	links := newTextSpans(spans)
	var b strings.Builder
	at := 0
	for _, s := range found {
		if links.overlap(s[0], s[1]) {
			continue
		}
		if s[0] > at && masked[s[0]-1] == '<' && s[1] < len(masked) && masked[s[1]] == '>' {
			s = [2]int{s[0] - 1, s[1] + 1}
		}
		b.WriteString(masked[at:s[0]] + mdtext.AnotherPage)
		at = s[1]
	}
	return b.String() + masked[at:]
}

// cleanTagRE: a tag of a cleaned render, whose values hold no ">", and a
// style with its text.
var cleanTagRE = regexp.MustCompile(`<style>[^<]*</style>|<[^>]*>`)

// plain: text, a title or a tldr, as strangers read it, in plain words:
// what the render shows of it, cleaned as the page's own is, without its
// tags. So a target is none of them however it is written. A link to a
// section is neutral words here: which ones the page has, the render of its
// text alone tells. A link whose words are only a file's name is, too, as
// which files are shown isn't known yet.
func (v shareView) plain(text string) string {
	target := func(target string) (string, bool) {
		if v.opens(target) {
			return "", true
		}
		return render.UnopenedTarget(target), true
	}
	env := &render.Env{NoDates: true, Uploads: target, Wikilink: func(inner string) (string, string, string) {
		m := v.wikilink("[["+inner+"]]", nil)
		if m == mdtext.AnotherPage || mdtext.ParseWikilink(m).HasSection {
			return render.AnotherPage, "", ""
		}
		_, _, label := mdtext.SplitWikilink(strings.TrimSuffix(strings.TrimPrefix(m, "[["), "]]"))
		return "", label, ""
	}}
	link := func(target string) (string, bool) { return "", v.opens(target) }
	none := func(string) (string, bool) { return "", false }
	src := pagefiles.EncodeUploadLinks(v.markdown(text), nil)
	out, _ := render.Strangers{Link: link, Load: none, Words: v.own.Neutral, Drawn: v.own.Hide}.Clean(render.Markdown(src, env, true))
	return strings.TrimSpace(html.UnescapeString(cleanTagRE.ReplaceAllString(out, "")))
}

// opens: target, a link's in a title or a tldr, is a page the link reaches or
// on another site, so its words may name it.
func (v shareView) opens(target string) bool {
	if own, ok := v.own.Path(target); ok {
		target = own
	} else if strings.Contains(target, "://") {
		return v.own.Neutral(target) == target
	}
	if i := strings.IndexAny(target, "?#"); i >= 0 {
		target = target[:i]
	}
	path, err := url.PathUnescape(target)
	if err != nil {
		return false
	}
	rel, _, ok := place.ResolveHref(v.from, path)
	return ok && v.reaches(rel)
}
