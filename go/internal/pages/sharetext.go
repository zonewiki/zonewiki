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
	"regexp"
	"strings"
	"zonewiki/internal/embeds"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
)

// shareView: what a page's text is made fit for strangers with: where its
// links resolve from, the pages the link reaches (by rel, as
// place.ResolveLink gives one), the kinds of embed the wiki has and its own
// addresses (the request's host, base-url's and each of the hosts setting).
type shareView struct {
	from    place.From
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

// shareText: the page slug's content as strangers read it. Its title is
// the one its text has without its comments: a "# " line in one is none.
func (v shareView) shareText(content, slug string) sharedWords {
	meta, body := mdtext.ParseFrontmatter(content)
	out := sharedWords{Tldr: v.plain(meta.Tldr), Text: v.markdown(body)}
	out.Title = v.plain(mdtext.PageTitle(out.Text, slug))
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

// maxShareRounds: how often a text is read again for what taking something
// out of it made (a comment ended in code, a link in a link's brackets).
// Past it the rest goes too.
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
// mdtext.AnotherPage, read again until nothing changes: what stood in
// another's brackets makes that one a link.
func (v shareView) wikilinks(masked string, stash []string) string {
	for range maxShareRounds {
		next := mdtext.WikilinkRE.ReplaceAllStringFunc(masked, func(m string) string { return v.wikilink(m, stash) })
		if next == masked {
			return masked
		}
		masked = next
	}
	return strings.ReplaceAll(masked, "[[", mdtext.AnotherPage)
}

// wikilink: the wikilink m, as it is where it names a section of its own
// page or a page the link reaches. One there without a label gets the
// page's own name for it: its folders and its space, which it is written
// with, are no stranger's to know.
func (v shareView) wikilink(m string, stash []string) string {
	l := mdtext.ParseWikilink(m)
	page := strings.TrimSpace(mdtext.UnmaskCode(l.Page, stash))
	if page == "" {
		return m
	}
	if rel, ok := place.ResolveLink(v.from, page, v.reaches); !ok || !v.reaches(rel) {
		return mdtext.AnotherPage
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

// shareTagRE: a raw HTML tag, one without its end up to the text's.
var shareTagRE = regexp.MustCompile(`</?[A-Za-z](?:[^>"']|"[^"]*"|'[^']*')*(?:>|$)`)

// shareTargetRE: a target still there once the links are their words: one
// whose label held brackets.
var shareTargetRE = regexp.MustCompile(`\]\((?:[^()]|\([^()]*\))*\)`)

// plain: text, a title or a tldr, as strangers read it, in plain words:
// its links as their words and its tags gone, as a target would show.
func (v shareView) plain(text string) string {
	masked, stash := mdtext.MaskCode(v.markdown(text))
	masked = shareTagRE.ReplaceAllString(masked, "")
	masked = v.own.Hide(shareTargetRE.ReplaceAllString(mdtext.StripLinks(masked), "]"))
	return strings.TrimSpace(mdtext.UnmaskCode(masked, stash))
}
