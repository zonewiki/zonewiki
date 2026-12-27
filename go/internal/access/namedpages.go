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
// screen say, as they name a page or folder hidden there: a message is
// asked Page, a source Source.
type Unsaid struct {
	off  bool                  // out of sharing mode: every text is said
	kept func(key string) bool // a key is one of the wiki's places (storeOrSpace)
}

// ListsUnsaid: Unsaid of a screen in sharing mode or not, by the wiki's
// places as they are now, read once.
func (ac *Access) ListsUnsaid(_ Asker, sharing bool) Unsaid {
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

// Source: source, where a commit's text is from, isn't said: Page, asked
// of it as written and as one address, whose name may hold spaces
// ("main/how to quit#part").
func (u Unsaid) Source(source string, seen []history.FileChange, shows func(rel string) bool) bool {
	return u.Page(source, seen, shows) || u.Page(strings.ReplaceAll(source, " ", "%20"), seen, shows)
}

// Page: text names a page or folder the door doesn't show (shows, of a file
// as it is now), so that it isn't said in sharing mode: by its path, in an
// address or a wikilink, its escapes decoded or not. One that can't be
// decoded is unsaid. A page that isn't there is one the door shows but for
// its folder. seen: the commit's files its reader sees, whose names are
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
	return !ok || n.inPaths(text) || n.inLinks(text) || read != text && (n.inPaths(read) || n.inLinks(read))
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
// One inside a file's name of the commit, or read from within a place's
// path ("dev/plan" of "main/dev/plan"), is none; but in a URL, whose host
// may be called as a place is, each counts.
func (n pageNames) inPaths(text string) bool {
	own, urls := place.OwnWords(text, n.files), place.URLSpans(text)
	end := 0 // of the last place's path
	for _, w := range place.StoreWords(text) {
		inURL := slices.ContainsFunc(urls, func(s place.URLSpan) bool { return s.From <= w.At && w.At < s.To })
		inOwn := slices.ContainsFunc(own, func(o place.JudgedWord) bool {
			return o.Word.At <= w.At && w.At < o.Word.At+len(o.Word.Word)
		})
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

// pathText: of text, which starts with the path w, what may be its name: up
// to the next space, or w's end where that is further. In a URL (inURL) a
// path of no place's ends at the space, or before it at the query, which
// is no part of a page's address ("?" in a name is "%3F" there).
func (n pageNames) pathText(text string, w place.StoreWord, inURL bool) string {
	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		end = len(text)
	}
	if !inURL || n.places(w) {
		return text[:max(end, len(w.Word))]
	}
	if query := strings.IndexAny(text[:end], "?#"); query >= 0 {
		end = query
	}
	return text[:end]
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
