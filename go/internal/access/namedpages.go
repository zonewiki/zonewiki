// Which pages and folders a commit's message or source names, for sharing
// mode, which says no text that names one its door doesn't show (Unsaid.Page).

package access

import (
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// pageAddress: what an address of a page has before its name.
const pageAddress = "page/"

// namesAsked: how many names a text is asked of at most (two questions
// each): one that may name more is unsaid.
const namesAsked = 64

// Unsaid: which texts of a commit sharing mode doesn't let its reader's
// screen say, as they name a page or folder hidden there: a message and a
// source are each asked Page.
type Unsaid struct {
	off  bool                  // out of sharing mode: every text is said
	kept func(key string) bool // a key is one of the wiki's places (storeOrSpace)
}

// PagesUnsaid: Unsaid of a screen in sharing mode or not, by the wiki's
// places as they are now, read once.
func (ac *Access) PagesUnsaid(sharing bool) Unsaid {
	return Unsaid{off: !sharing, kept: ac.historyKeeps()}
}

// historyKeeps: whether a key names one of the wiki's places
// (storeOrSpace, of the stores as they are now).
func (ac *Access) historyKeeps() func(key string) bool {
	keeps := sync.OnceValue(func() func(string) bool {
		stores := map[storage.StoreKey]bool{}
		for _, k := range ac.HistoryKeys() {
			stores[k] = true
		}
		return ac.storeOrSpace(stores)
	})
	return func(key string) bool { return keeps()(key) }
}

// Page: text names a page or folder the door doesn't show (shows, of a file
// as it is now), so that it isn't said in sharing mode: by its path, in an
// address, a wikilink or a markdown link, its escapes decoded or not. One
// that can't be decoded, or may have been cut off within a name (mayBeCut),
// is unsaid. A page that isn't there is one the door shows but for its
// folder. seen: the commit's files its reader sees, whose names are
// read whole ("Update main/a, b" names no main/a), and in whose spaces a
// bare link or path is read. Out of sharing mode nothing is asked.
func (u Unsaid) Page(text string, seen []history.FileChange, shows func(rel string) bool) bool {
	if u.off || text == "" {
		return false
	}
	read, ok := place.PercentDecoded(text)
	n := pageNames{u: u, shows: shows, asked: map[string]bool{}}
	for _, c := range seen {
		n.files = append(n.files, c.Path)
		if key, _, ok := place.StoreOf(c.Path); ok && !slices.Contains(n.spaces, key) {
			n.spaces = append(n.spaces, key)
		}
	}
	return !ok || mayBeCut(text) || slices.ContainsFunc(slices.Compact([]string{text, read, unquoted(read)}), func(text string) bool {
		return n.inPaths(text) || n.inLinks(text) || n.inHrefs(text)
	})
}

// unquoted: text with a searched text in it as it was before a message
// quoted it (`Replace "see\nmain/x"`, strconv.Quote), so that the letter of
// an escape is no part of a name.
func unquoted(text string) string {
	return strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\r`, "\n", `\t`, " ", `\"`, `"`, `\'`, "'", `\u00a0`, " ", `\xa0`, " ").Replace(text)
}

// mayBeCut: text may have been cut off within a name: it is as long as a
// source or an assistant's summary is at most (history.SourceMax, or one
// less where the cut left a space at its end; a message holds more than its
// summary), or quotes a searched text cut off ("Replace \"main/how to…\"",
// in single quotes in the messages of before 2026-10-26).
func mayBeCut(text string) bool {
	return utf8.RuneCountInString(text) >= history.SourceMax-1 || strings.Contains(text, `…"`) || strings.Contains(text, "…'")
}

// pageNames: one question of Unsaid.Page.
type pageNames struct {
	u      Unsaid
	shows  func(rel string) bool
	files  []string        // the commit's files its reader sees
	spaces []string        // the spaces they are in
	asked  map[string]bool // the names asked of already: none is hidden
}

// inPaths: a path in text (place.StoreWords) is one the door doesn't show.
// One inside a file's name of the commit (but for a longer name,
// hidesLonger), or read from within a place's path ("dev/plan" of
// "main/dev/plan"), is none; but in a URL, whose host may be called as a
// place is, each counts.
func (n pageNames) inPaths(text string) bool {
	own, urls := place.OwnWords(text, n.files), place.URLSpans(text)
	end := 0 // of the last place's path
	for _, w := range place.StoreWords(text) {
		inURL := slices.ContainsFunc(urls, func(s place.URLSpan) bool { return s.From <= w.At && w.At < s.To })
		inOwn := slices.ContainsFunc(own, func(o place.JudgedWord) bool {
			return o.Word.At <= w.At && w.At < o.Word.At+len(o.Word.Word)
		})
		if n.hidesLonger(text, w, own) {
			return true
		}
		if inOwn || !inURL && w.At < end {
			continue
		}
		if n.hidesPath(w, nameReadings(n.pathText(text[w.At:], w, inURL))) {
			return true
		}
		// "spaces/main/x" and "page/main/x" are read from within too.
		if n.places(w) && strings.HasPrefix(place.FoldName(text[w.At:]), w.Store) && !strings.HasPrefix(w.Rel, pageAddress) {
			end = w.At + pathLen(text[w.At:])
		}
	}
	return slices.ContainsFunc(place.UserFolderWords(text), func(w place.StoreWord) bool { return n.hides(w.Rel + "/home") })
}

// hidesLonger: where a file's name of the commit (own) starts at the path w
// of text, the door doesn't show a page whose name goes on after it ("main/how
// to quit" in a commit of main/how.md).
func (n pageNames) hidesLonger(text string, w place.StoreWord, own []place.JudgedWord) bool {
	longest := 0
	for _, o := range own {
		if o.Word.At == w.At {
			longest = max(longest, len(o.Word.Word))
		}
	}
	return longest > 0 && n.places(w) && slices.ContainsFunc(nameReadings(n.pathText(text[w.At:], w, false)), func(name string) bool {
		return len(name) > longest && n.hides(name)
	})
}

// pathText: of text, which starts with the path w, what may be its name: up
// to its line's end, as a name may hold any words ("main/how to quit"), or
// a "/" before a space, with which no name starts. In a URL (inURL) a path
// of no place's ends at the space, or before it at the query, which is no
// part of a page's address ("?" in a name is "%3F" there); but not one after
// "/page/", an address of before the wiki's format (hidesPath).
func (n pageNames) pathText(text string, w place.StoreWord, inURL bool) string {
	text, _, _ = strings.Cut(text, "\n")
	if !inURL || n.places(w) || strings.HasPrefix(w.Rel, pageAddress) {
		if end := strings.Index(text, "/ "); end >= 0 {
			return text[:end+1]
		}
		return text
	}
	if end := strings.IndexFunc(text, func(r rune) bool { return unicode.IsSpace(r) || r == '?' || r == '#' }); end >= 0 {
		return text[:end]
	}
	return text
}

// places: w is a path of a place of the wiki's, or of a user's folder.
func (n pageNames) places(w place.StoreWord) bool {
	return strings.HasPrefix(w.Store, place.UserMark) || n.u.kept(w.Store)
}

// hidesPath: the door doesn't show w, which may be any of names: as a
// place's path, or else as one in the commit's spaces, and in the main
// space too after "/page/" (an address of before the wiki's format).
func (n pageNames) hidesPath(w place.StoreWord, names []string) bool {
	names = append(names, w.Rel)
	if n.places(w) && slices.ContainsFunc(names, n.hides) {
		return true
	}
	spaces := n.spaces
	switch address := strings.HasPrefix(w.Rel, pageAddress); {
	case address:
		spaces = append(slices.Clone(spaces), place.MainSpaceName)
		for i, name := range names {
			names[i] = name[min(len(pageAddress), len(name)):]
		}
	case n.places(w):
		return false
	}
	return slices.ContainsFunc(spaces, func(key string) bool {
		return slices.ContainsFunc(names, func(name string) bool { return n.hides(key + "/" + name) })
	})
}

// inLinks: a wikilink in text leads to a page the door doesn't show, a bare
// one read in each of the commit's spaces. One with no end counts too.
func (n pageNames) inLinks(text string) bool {
	for _, link := range strings.Split(text, "[[")[1:] {
		if end := strings.IndexAny(link, "]|#\n"); end >= 0 {
			link = link[:end]
		}
		for _, key := range append(slices.Clone(n.spaces), place.MainSpaceName) {
			if !strings.HasPrefix(strings.TrimSpace(link), "/") && !slices.Contains(n.spaces, key) {
				continue // the main space is no bare link's but in its own commits
			}
			if slices.ContainsFunc(place.LinkCandidates(place.FromSpace(key), strings.TrimSpace(link)), n.hides) {
				return true
			}
		}
	}
	return false
}

// inHrefs: a markdown link in text leads to a page the door doesn't show,
// read from the folder of each of the commit's files (one from the top is
// inPaths'). One with no end counts too.
func (n pageNames) inHrefs(text string) bool {
	for _, href := range strings.Split(text, "](")[1:] {
		if end := strings.LastIndex(href, ")"); end >= 0 {
			href = href[:end] // a name may hold one: nameReadings cuts at each
		}
		href = strings.TrimLeft(href, " <")
		if strings.HasPrefix(href, "/") || strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
			continue
		}
		names := nameReadings(href)
		for _, file := range n.files {
			if slices.ContainsFunc(names, func(name string) bool { return n.hides(path.Join(path.Dir(file), name)) }) {
				return true
			}
		}
	}
	return false
}

// hides: the door doesn't show the page or folder name, decoded ("how%20to")
// and cleaned ("main//secret", "main/x/../secret"), or too many were asked
// of already (namesAsked); false for no place's.
func (n pageNames) hides(name string) bool {
	name, _ = place.PercentDecoded(name) // Page refused a text it can't decode
	name = strings.ReplaceAll(name, `\`, "/")
	for strings.HasSuffix(name, "/") || strings.HasSuffix(name, "/.") {
		name = strings.TrimSuffix(strings.TrimSuffix(name, "."), "/")
	}
	rel := path.Clean(strings.TrimSuffix(name, ".md"))
	key, _, ok := place.StoreOf(rel + "/.")
	if !ok || n.asked[rel] {
		return false
	}
	if len(n.asked) == namesAsked {
		return true
	}
	n.asked[rel] = true
	return rel != key && !n.shows(rel+".md") || !n.shows(place.IndexOf(rel)+".md")
}

// nameReadings: the names text (pathText) may start with, as a name may
// hold any sign and a text go on after it with one: cut before each sign,
// and whole; each also without what ends no name, and without the "_" of
// an emphasis ("_main/x_").
func nameReadings(text string) []string {
	var out []string
	add := func(name string) {
		name = strings.TrimRight(name, " ")
		cut := strings.TrimRightFunc(name, func(r rune) bool { return !place.PathNameRune(r) })
		bare := strings.TrimRightFunc(name, func(r rune) bool { return r == '_' || !place.PathNameRune(r) })
		out = append(out, slices.Compact([]string{name, cut, bare})...)
	}
	for i, r := range text {
		if i > 0 && (r == '.' || !pathRune(r)) && !escapesName(text[i:]) {
			add(text[:i])
		}
	}
	add(text)
	return out
}

// escapesName: text starts with an escape ("%C3") of what may go on with a
// name: a path's rune, a space or a part of a letter beyond ASCII.
func escapesName(text string) bool {
	if len(text) < 3 || text[0] != '%' {
		return false
	}
	b, err := strconv.ParseUint(text[1:3], 16, 8)
	return err == nil && (b >= utf8.RuneSelf || b == ' ' || pathRune(rune(b)))
}

// pathLen: the length of the path text starts with (pathRune).
func pathLen(text string) int {
	if end := strings.IndexFunc(text, func(r rune) bool { return !pathRune(r) }); end >= 0 {
		return end
	}
	return len(text)
}

// pathRune: r goes on with a path, as place.StoreWords reads one.
func pathRune(r rune) bool {
	return place.PathRune(r) || r == '~' || r == '\\'
}
