// The stores a wiki is kept in: which one holds a wiki rel, under the
// layout of the time (one store for the whole wiki, or one per space).

package place

import (
	"html"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/mdtext"
)

// StoreLayout: how a wiki's files are split among its stores.
type StoreLayout int

const (
	// OneStore: every rel is in the one store "" (a wiki in a format
	// before the repository per space).
	OneStore StoreLayout = iota
	// SpaceStores: one store per space, a rel's first names say which:
	// "~", a user's name and a private space's name, or a made space's
	// name (or "main"), each followed by the rel inside it. The paths of
	// a wiki kept whole in one store too (SQLite's: KeptWholeOf).
	SpaceStores
)

// StoreOf: the store a wiki rel is kept in under l (its key, a space's
// folder as written, "" the one store of OneStore), and the rel inside
// it; false where it is no one's: under SpaceStores a rel at the top,
// in no space's folder (spaces is reserved, a name no space may have
// is none), or that is a space's folder itself; under a layout it
// doesn't know, every rel. Read from the rel's
// names alone, as spelled: whether such a space exists is the router's
// question, never place's.
func StoreOf(l StoreLayout, rel string) (key, inner string, ok bool) {
	switch l {
	case OneStore:
		return "", rel, true
	case SpaceStores:
		first, rest, _ := strings.Cut(rel, "/")
		if first == UserMark {
			user, rest, _ := strings.Cut(rest, "/")
			name, inner, _ := strings.Cut(rest, "/")
			if !UserNameRE.MatchString(user) || !PrivateSpaceName(name) || inner == "" {
				return "", "", false
			}
			return UserMark + "/" + user + "/" + name, inner, true
		}
		if first == SpacesDir || first != MainSpaceName && !SpaceName(first) || rest == "" {
			return "", "", false
		}
		return first, rest, true
	}
	return "", "", false
}

// KeptWholeOf: StoreOf for a wiki kept whole in one store on l's paths
// (SQLite's, on SpaceStores' paths): the one store "" and the rel itself,
// where StoreOf gives the rel a store; false where it is no one's under
// l, as there. The paths are l's, the store one: a space's folder says
// who sees a page, not where it is kept.
func KeptWholeOf(l StoreLayout, rel string) (key, inner string, ok bool) {
	if _, _, ok := StoreOf(l, rel); !ok {
		return "", "", false
	}
	return "", rel, true
}

// StoreIgnoreFile: the file at a store's top that its history is set up
// with (store's GitSetup makes it where it is missing), and that the
// store keeps for itself (StoreKeeps).
const StoreIgnoreFile = ".gitignore"

// StoreKeeps: rel is a file the store holding it keeps for itself, no
// content of the space whose store it is: under SpaceStores the
// StoreIgnoreFile at a store's top (made with its history: store's
// GitSetup); under OneStore none, the wiki's top being no space's
// folder that could end.
func StoreKeeps(l StoreLayout, rel string) bool {
	_, inner, ok := StoreOf(l, rel)
	return ok && l == SpaceStores && inner == StoreIgnoreFile
}

// StoreFolder: the folder of the store key under the wiki's data folder
// ("" for the one store ""): the prefix of every rel kept in it.
func StoreFolder(key string) string { return key }

// Slug: the rel a page's typed name says under l (a slug kept as it is):
// under OneStore its slug (mdtext.ToSlug); under SpaceStores the space's
// key as written (StoreOf) followed by the rest slugged, so the "~" of a
// private space's key stays (design-6b, Facts), and the whole slugged
// where its names are no space's; a space's key alone (a folder) or
// followed by nothing a slug keeps is the key. The name is trimmed of
// spaces first; one led by "~" that is no private space's (~/Alice/x,
// ~/alice/home /x, ~alice/journal/x) is "", refused, never slugged into another space's
// names (alice/home/x); so is one with a part "." or ".." (climbs), never
// slugged into another page's name (ops/../dev/diary as ops/dev/diary).
func (l StoreLayout) Slug(name string) string {
	if l.climbs(name) {
		return ""
	}
	if l == SpaceStores {
		name = strings.TrimSpace(name)
		if key, inner, ok := StoreOf(l, strings.TrimRight(name, "/")+"/."); ok {
			if s := mdtext.ToSlug(inner); s != "" {
				return key + "/" + s
			}
			return key
		}
		if strings.HasPrefix(name, UserMark) {
			return ""
		}
	}
	return mdtext.ToSlug(name)
}

// climbs: under SpaceStores, a part of the typed name (spaces trimmed)
// is "." or "..", which Slug refuses rather than drop (ToSlug's way: a
// typed ops/../dev/diary would land as ops/dev/diary, another page);
// under OneStore false, its slugs as released.
func (l StoreLayout) climbs(name string) bool {
	return l == SpaceStores && slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool {
		part = strings.TrimSpace(part)
		return part == "." || part == ".."
	})
}

// PromotedSlug: where a note moved into the wiki goes under l, folder/name
// with date_ before the name where the date is kept (mdtext.PromotedSlug,
// its answer under OneStore); under SpaceStores the folder's space key
// stays as written (Slug), and no folder is the main space's (MainFolder),
// the wiki's top there. "" where the name slugs to nothing. Its twin is
// promotedSlug in public/js/mdtext.js.
func (l StoreLayout) PromotedSlug(folder, name, date string) string {
	inner := mdtext.PromotedSlug("", name, date)
	if l != SpaceStores || inner == "" {
		return mdtext.PromotedSlug(folder, name, date)
	}
	if strings.Trim(folder, " /") == "" {
		folder = l.MainFolder()
	}
	return l.Slug(strings.TrimRight(folder, " /") + "/" + inner)
}

// StoreWord: a word of a text that is a rel of a store, as it was spelt.
type StoreWord struct {
	Word  string // the word as written, with the words its name goes on in (nameWordsEnd)
	Store string // the key of the store it is a rel of (StoreOf), its case folded
	At    int    // where Word starts in the text, in bytes
	Rel   string // the rel its path reads as: case folded, "%2F" and "\\" as "/", without "spaces/" or a last "/"
}

// StoreWords: the words of text that are rels of a store of l, each with
// its store key, in the order they start. Read by spelling alone, so a
// text over-names a store, never under; a caller that hides names must
// be as safe: it shows a word only where its store exists and the reader
// sees it, and hides every other word, one whose store does not exist
// too ("spaces/~alice/journal/x" is found only as "alice/journal/x" of
// the store "alice" and "journal/x" of "journal"; "～/alice/secret/x",
// "%7E%2Falice%2Fsecret" and a former "spaces/~/alice/plan.md" likewise),
// and a text it hides where any word it does not show overlaps it.
//
// A word may start at any rune that follows one which cannot continue
// a name (anything but a letter or digit as FoldName folds it), at a
// "~" anywhere, or after "%2F", so "**main/x**", "[[/dev/plan]]",
// "[[x|dev/plan]]", "e.g.dev/plan", "key=dev/plan" and
// "https://host/dev/plan" each name dev or main. Its path runs over the
// runes of a path's name (PathRune, "~", a backslash, "%2F") to one that
// ends a name (PathNameClass) or "/", and the word goes on past a space
// as NameGoesOn says ("dev/Secret Plan]]"), the store read from the path.
// Words may overlap: one that starts inside another is found too
// ("main/dev/plan" gives "dev/plan" as well, "~/alice/home/x"
// "alice/home/x"), since either reading may be the true one
// ("http://localhost/dev/plan"). A word's case is folded: "Dev/plan" is
// a rel of "dev", "read/write" one of the store "read" (whether the word
// means a path is not asked). A store's key alone is a word of it
// ("~/alice/secret", "dev/"), but a space's name without a slash is not
// ("dev": that is any word), nor one with spaces around its slash
// ("dev / plan", which privateNameRE doesn't read either). The old
// spelling under "spaces/" names the same store ("spaces/dev/x",
// "spaces/~/alice/home"); "%2F" and a backslash are read as "/".
// Look-alikes are not read: letters that fold to no ASCII letter (a
// fullwidth "～" or "ｄ"), other slashes ("／", "∕", "⁄"), "&#47;" and
// "%252F". Under OneStore there are none: the one store "" is no word's.
func (l StoreLayout) StoreWords(text string) []StoreWord {
	if l != SpaceStores {
		return nil
	}
	var found []StoreWord
	prev := ' '
	for i, r := range text {
		if r == '~' || !nameLetter(prev) || i >= 3 && strings.EqualFold(text[i-3:i], "%2f") {
			if n, key, rel, ok := storeWordAt(text, i); ok {
				found = append(found, StoreWord{Word: text[i : i+n], Store: key, At: i, Rel: rel})
			}
		}
		prev = r
	}
	return found
}

// storeWordAt: the length of the word of StoreWords that starts at at in
// text, the key of its store under SpaceStores and the rel it reads as;
// false where it is no store's rel.
func storeWordAt(text string, at int) (n int, key, rel string, ok bool) {
	path := text[at : at+storePathLen(text[at:])]
	rel = strings.NewReplacer("%2f", "/", `\`, "/").Replace(FoldName(path))
	if !strings.Contains(rel, "/") {
		return 0, "", "", false
	}
	rel = strings.TrimRight(strings.TrimPrefix(rel, SpacesDir+"/"), "/")
	if key, _, ok = StoreOf(SpaceStores, rel+"/."); !ok {
		return 0, "", "", false
	}
	return nameWordsEnd(text, at+len(path)) - at, key, rel, true
}

// storePathLen: the length of the path text starts with, as a word of
// StoreWords reads it: over the runes of a path's name, "~", a backslash
// and "%2F", without the runes that end no name at its end.
func storePathLen(text string) int {
	end := 0
	for end < len(text) {
		if strings.HasPrefix(strings.ToLower(text[end:min(end+3, len(text))]), "%2f") {
			end += 3
			continue
		}
		r, size := utf8.DecodeRuneInString(text[end:])
		if !PathRune(r) && r != '~' && r != '\\' {
			break
		}
		end += size
	}
	return len(strings.TrimRightFunc(text[:end], func(r rune) bool { return r != '/' && r != '\\' && !PathNameRune(r) }))
}

// OtherStoresWords: the words of text (StoreWords) that are rels of a
// store other than key, the store a text is written in, each judged
// where it stands: one that starts inside the path of a word of key's
// own is that path read from within ("alice/home/x" and "home/x" of
// "~/alice/home/x", "dev/plan" of "main/dev/plan" in main) and is not
// one, while the same text anywhere else is ("dev/x" in "main/a then
// dev/x", though main's word goes on over it, NameGoesOn). Under
// OneStore there are none.
func (l StoreLayout) OtherStoresWords(text, key string) []StoreWord {
	words, own := l.StoreWords(text), FoldName(key)
	var other []StoreWord
	for _, w := range words {
		inside := slices.ContainsFunc(words, func(o StoreWord) bool {
			return o.Store == own && o.At < w.At && w.At < o.At+storePathLen(text[o.At:])
		})
		if w.Store != own && !inside {
			other = append(other, w)
		}
	}
	return other
}

// nameLetter: whether r is, its case folded (FoldName), an ASCII letter
// or digit.
func nameLetter(r rune) bool {
	f := FoldName(string(r))
	return len(f) == 1 && ('a' <= f[0] && f[0] <= 'z' || '0' <= f[0] && f[0] <= '9')
}

// The words a commit message is shown in where a reader may not see
// what it names: one rule for the read side (access's hideStoreWords,
// hidePrivateNames, HideSourceNames) and the write side (store's Land,
// HideOtherStores).

// HiddenAs: what a commit message says under l for a path its reader may
// not see, at the read side (access) and the write side (HideOtherStores)
// alike: "a task's file", one in a made space's folder "a group's page",
// any other "a private page" (a layout that is neither: every path).
func (l StoreLayout) HiddenAs(name string) string {
	switch l {
	case OneStore:
		if _, ok := TaskFileAt(name); ok {
			return "a task's file"
		}
		name = strings.ToLower(FoldTop(name))
	case SpaceStores:
		if _, _, ok := SpacedTaskFile(name); ok {
			return "a task's file"
		}
	}
	if l.InSpaceFolder(name) {
		return "a group's page"
	}
	return "a private page"
}

// FoldTop: p with its first name spelled spaces if it folds to that, as
// EqualFold folds it ("ſPACES/dev" is spaces/dev), for what reads that name
// as text (HiddenAs); any other first name as it is.
func FoldTop(p string) string {
	if dir, rest, found := strings.Cut(p, "/"); found && strings.EqualFold(dir, SpacesDir) {
		return SpacesDir + "/" + rest
	}
	return p
}

// SpacedStore: the store key of rel under SpaceStores and the rel inside
// it, as spelled (StoreOf); false where the rel is no store's or is
// spelled with an empty, "." or ".." name inside it (FromPage asks
// that), so that what PlaceOf reads and what the router opens are one
// string. Its false is no one's to every caller, never main's.
func SpacedStore(rel string) (key, inner string, ok bool) {
	if _, ok := FromPage(SpaceStores, rel); !ok {
		return "", "", false
	}
	return StoreOf(SpaceStores, rel)
}

// SpacedTaskFile: the store key of rel and the id of the task whose file
// it is, under SpaceStores, as spelled: <key>/_tasks/files/<id>/… where
// SpacedStore takes the rel; false for any other path, and for a task's
// folder itself.
func SpacedTaskFile(rel string) (key, id string, ok bool) {
	key, inner, ok := SpacedStore(rel)
	rest, files := strings.CutPrefix(inner, TaskFilesDir+"/")
	id, _, inFolder := strings.Cut(rest, "/")
	if !ok || !files || !inFolder {
		return "", "", false
	}
	return key, id, true
}

// TaskFileAt: the id of the task whose file rel is: in _tasks/files/<id>/
// at the wiki's top (TaskFileOf) or in a space's folder
// (spaces/<name>/_tasks/files/<id>/…, spaces/~/<user>/_tasks/files/<id>/…,
// spaces/ in any case as PlaceOf reads it); ok false for any other path,
// and for a task's folder itself.
func TaskFileAt(rel string) (id string, ok bool) {
	rest, ok := TaskFileOf(rel)
	if !ok {
		top, after, found := strings.Cut(rel, "/")
		if users, mine := strings.CutPrefix(after, UserMark+"/"); mine {
			after = users
		}
		if _, inner, inside := strings.Cut(after, "/"); found && inside && strings.EqualFold(top, SpacesDir) {
			rest, ok = TaskFileOf(inner)
		}
	}

	id, _, inFolder := strings.Cut(rest, "/")
	return id, ok && inFolder
}

// TaskFileOf: what follows _tasks/files/ in rel ("<id>/_assets/scan.png"),
// its two first names compared as EqualFold compares them (as PlaceOf
// compares spaces/, and a case-insensitive volume a folder's name:
// "_TASKS/Files/", "_taſks/files/" with ſ, "_tasKs/" with the Kelvin sign);
// ok false for any other path.
func TaskFileOf(rel string) (rest string, ok bool) {
	dir, files, _ := strings.Cut(TaskFilesDir, "/")
	first, after, ok1 := strings.Cut(rel, "/")
	second, rest, ok2 := strings.Cut(after, "/")
	if ok1 && ok2 && strings.EqualFold(first, dir) && strings.EqualFold(second, files) {
		return rest, true
	}
	return "", false
}

// userMarkBefore: where a user's mark that ends at at in msg starts: "~"
// and any slashes and dots after it ("~/", "~//", "~/./", as a path
// reads cleaned), with
// "spaces/" before it in any ASCII case; false where none ends there.
func userMarkBefore(msg string, at int) (int, bool) {
	before := strings.TrimRight(msg[:at], "/.")
	if !strings.HasSuffix(before, UserMark) {
		return at, false
	}
	from := len(before) - len(UserMark)
	if strings.HasSuffix(ASCIILower(msg[:from]), SpacesDir+"/") {
		from -= len(SpacesDir) + 1
	}
	return from, true
}

// JudgedWord: a word of a message, and whether it is hidden from the
// reader on its own: what HideJudged hides by, judged by the read side
// (access) for a reader, by HideOtherStores for a store's own.
type JudgedWord struct {
	Word   StoreWord
	Hidden bool
	Placed bool // judged by a place, never as a word of no store: a user's folder (access's userFolderWords), a URL (URLAddressHidden)
	Own    bool // shown, a file of the commit itself or a folder of one (OwnWords)
}

// OwnWords: the words of text, a commit's message, that name one of the
// commit's files or a folder of one below its store's (FoldersWithin,
// with its "/"), whole: its name may hold a space or a sign
// ("~/alice/home/how to quit/"), after which a word of no store ("quit/")
// would be hidden from its own reader. files: those the text's reader
// may know. A word in one of a store the reader doesn't see hides it all
// the same, but no more of the line than itself (hiddenToLineEnd).
func (l StoreLayout) OwnWords(text string, files []string) []JudgedWord {
	var out []JudgedWord
	asked := map[string]bool{} // each name once, however many files a folder holds
	for _, f := range files {
		for _, name := range append(l.FoldersWithin(f), f, strings.TrimSuffix(f, ".md")) {
			if !asked[name] {
				asked[name] = true
				out = append(out, wholeWords(text, name)...)
			}
		}
	}
	return out
}

// wholeWords: name where it stands whole in text, each an own word:
// nothing of a path just before it (PathRune, "~", a backslash, "%"), and
// after it, past a sentence's or a quote's signs, a space or the text's
// end: anything else may be a longer name's ("main/dev/Plan(x)",
// "main/dev/(x)" after the folder "main/dev/").
func wholeWords(text, name string) []JudgedWord {
	var out []JudgedWord
	for i := strings.Index(text, name); i >= 0; i = nextIndex(text, name, i) {
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		starts := !PathRune(before) && !strings.ContainsRune(`~\%`, before)
		after := strings.TrimLeft(text[i+len(name):], `.,:;)]"'”’`)
		if starts && (after == "" || strings.ContainsRune(" \t\n", rune(after[0]))) {
			out = append(out, JudgedWord{Word: StoreWord{Word: name, At: i, Rel: name}, Own: true})
		}
	}
	return out
}

// hiddenToLineEnd: words, of msg, each hidden one going on to the end of
// its line (NameLineEnd): a page's name may hold any word or sign a
// message goes on with, so no earlier end is sure to be past it. But one
// that starts inside the commit's own word (Own: "dev/plan" of
// "main/dev/plan", a page of main the commit writes) is that name read
// from within, and keeps its end.
func hiddenToLineEnd(msg string, words []JudgedWord) []JudgedWord {
	out := slices.Clone(words)
	for i, w := range words {
		at := w.Word.At
		inOwn := slices.ContainsFunc(words, func(o JudgedWord) bool { return o.Own && o.Word.At < at && at < o.Word.At+len(o.Word.Word) })
		if w.Hidden && !inOwn {
			out[i].Word.Word = msg[at:NameLineEnd(msg, at+len(w.Word.Word))]
		}
	}
	return out
}

// withoutNoStoreInsideShown: words without each hidden word whose store
// isn't one of the wiki's (isStore) that lies wholly inside a word shown,
// as "a/b" in "main/a/b", "alice/journal/x" in "~/alice/journal/x" or
// "tasks/files/t1/x" in "main/_tasks/files/t1/x": the same text, proven
// visible, read again from a later start, naming no store. A word of a
// store there is ("dev/plan" in "main/dev/plan") stays wherever it
// starts, and one of no store standing on its own ("ops/plan") too. So
// does a hidden word of no store that starts in a URL (urls: "org/wiki/x"
// of "https://en.wikipedia.org/wiki/x", "h/x ~/bob" of "https://h/x
// ~/bob"), a text whose host and path are no rel once the wiki's own
// addresses in it are judged (URLAddressHidden: a URL holding one the reader
// doesn't see is hidden whole); what follows the URL is read on its own.
// A word judged by its place (placed) stays wherever it lies
// ("main/x/~/bob").
func withoutNoStoreInsideShown(words []JudgedWord, isStore func(key string) bool, urls []URLSpan) []JudgedWord {
	var kept []JudgedWord
	for i, w := range words {
		end := w.Word.At + len(w.Word.Word)
		dropped := w.Hidden && !w.Placed && !isStore(w.Word.Store)
		inside := slices.ContainsFunc(urls, func(u URLSpan) bool { return u.From <= w.Word.At && w.Word.At < u.To })
		for j, o := range words {
			// A shown user's folder covers the words read inside it from
			// its own start too ("~/alice/" holds "~/alice/" and "alice/").
			starts := o.Word.At < w.Word.At || o.Placed && j != i && o.Word.At == w.Word.At
			inside = inside || !o.Hidden && starts && end <= o.Word.At+len(o.Word.Word)
		}
		if !dropped || !inside {
			kept = append(kept, w)
		}
	}
	return kept
}

// URLSpan: where a URL of a message lies after its "scheme://", to the
// next space, in bytes (URLSpans): a word of no store starting in it
// hides nothing (HideJudged).
type URLSpan struct{ From, To int }

// URLSpans: the URLs of msg, each a "scheme://" (letters, "+") and what
// follows it to the next space, a no-break or other Unicode one too (no
// URL holds one, and what follows is judged on its own: a word of no
// store there hides); a "://" with no scheme starts none.
func URLSpans(msg string) []URLSpan {
	var spans []URLSpan
	for at := 0; ; {
		j := strings.Index(msg[at:], "://")
		if j < 0 {
			break
		}
		i := at + j
		at = i + 1
		scheme := len(msg[:i]) - len(strings.TrimRightFunc(msg[:i], func(r rune) bool { return r < utf8.RuneSelf && (unicode.IsLetter(r) || r == '+') }))
		if scheme == 0 {
			continue
		}
		from := i + len("://")
		end := strings.IndexFunc(msg[from:], unicode.IsSpace)
		if end < 0 {
			end = len(msg) - from
		}
		spans = append(spans, URLSpan{from, from + end})
	}
	return spans
}

// urlSegments: text cut into the runs of runes a space's or user's name
// may hold (NameRune), each "~" a segment of its own: any other
// rune separates, a URL's "/", "?", "=" and ";" as markdown's ")", a
// sentence's "." or a quote, so "(https://h/dev)." holds
// the segment "dev".
func urlSegments(text string) []string {
	var segs []string
	from := -1
	for i, r := range text + " " {
		if NameRune(r) {
			if from < 0 {
				from = i
			}
			continue
		}
		if from >= 0 {
			segs, from = append(segs, text[from:i]), -1
		}
		if string(r) == UserMark {
			segs = append(segs, UserMark)
		}
	}
	return segs
}

// percentDecodeRounds: how often PercentDecoded decodes a text at most:
// no address the wiki serves is encoded more than twice.
const percentDecodeRounds = 4

// PercentDecoded: s with each "%XX" escape decoded, and each HTML
// character reference as markdown reads one in a link's address ("&#126;"
// is "~": html.UnescapeString), again while the text still changes
// ("%257E" and "%26%23126;" are "~"), at most percentDecodeRounds times;
// false where it still holds an escape then. A "%" without two hex digits
// after it is kept as written (url.PathUnescape would refuse the whole
// text).
func PercentDecoded(s string) (string, bool) {
	for range percentDecodeRounds + 1 {
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
				b.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
				i += 2
				continue
			}
			b.WriteByte(s[i])
		}
		next := html.UnescapeString(b.String())
		if next == s {
			return s, true
		}
		s = next
	}
	return s, false
}

// isHex: c is a hexadecimal digit.
func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// unhex: the value of the hexadecimal digit c.
func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// hiddenWithOverlaps: which of words are hidden, those hidden on their
// own and every word that overlaps a hidden one, however far that
// spreads.
func hiddenWithOverlaps(words []JudgedWord) []bool {
	all := make([]bool, len(words))
	for i, w := range words {
		all[i] = w.Hidden
	}
	for spread := true; spread; {
		spread = false
		for i, w := range words {
			for j, h := range words {
				if all[j] && !all[i] && w.Word.At < h.Word.At+len(h.Word.Word) && h.Word.At < w.Word.At+len(w.Word.Word) {
					all[i], spread = true, true
				}
			}
		}
	}
	return all
}

// hiddenSpan: a part of a message hidden, from and to in bytes, and what
// stands for it.
type hiddenSpan struct {
	from, to int
	as       string
}

// HideJudged: msg under l with its words (judged, sorted by where each
// starts) hidden: without each hidden word of no store (isStore false)
// that a shown word or a URL (urls) holds (withoutNoStoreInsideShown),
// each other one with the rest of its line (hiddenToLineEnd), each part
// hiddenSpans gives replaced by what stands for it.
func (l StoreLayout) HideJudged(msg string, words []JudgedWord, isStore func(key string) bool, urls []URLSpan) string {
	var out strings.Builder
	last := 0
	for _, span := range hiddenSpans(l, msg, hiddenToLineEnd(msg, withoutNoStoreInsideShown(words, isStore, urls))) {
		out.WriteString(msg[last:span.from] + span.as)
		last = span.to
	}
	return out.String() + msg[last:]
}

// hiddenSpans: the parts of msg to hide, in order, of its words (under
// l): each word hiddenWithOverlaps gives, overlapping ones joined into one
// part named as its first word is (HiddenAs). A part right after a user's
// mark ("~/", "~", either after "spaces/") starts at the mark, and is a
// user's path, named so: "~/alice/../bob/x" is "a private page", no "~/"
// left of it; so is one after "%" whose rel starts "7e/" ("%7E/alice/x").
func hiddenSpans(l StoreLayout, msg string, words []JudgedWord) []hiddenSpan {
	all := hiddenWithOverlaps(words)
	var spans []hiddenSpan
	for i, w := range words {
		if !all[i] {
			continue
		}
		n := len(spans)
		if n > 0 && w.Word.At < spans[n-1].to {
			spans[n-1].to = max(spans[n-1].to, w.Word.At+len(w.Word.Word))
			continue
		}
		span := hiddenSpan{w.Word.At, w.Word.At + len(w.Word.Word), l.HiddenAs(w.Word.Rel)}
		if from, rel, ok := markedUserRel(msg, w.Word); ok && (n == 0 || from >= spans[n-1].to) {
			span.from, span.as = from, l.HiddenAs(rel)
		}
		spans = append(spans, span)
	}
	return spans
}

// markedUserRel: the user's path w of msg reads as where a user's mark
// stands before it ("~/", "~", either after "spaces/": userMarkBefore),
// or "%" where its rel starts "7e" ("%7E/alice/x" and "%7Ealice/x" are
// "~/alice/x"), and where that mark starts; false for any other word.
func markedUserRel(msg string, w StoreWord) (from int, rel string, ok bool) {
	if from, ok := userMarkBefore(msg, w.At); ok {
		return from, UserMark + "/" + w.Rel, true
	}
	if rel, ok := strings.CutPrefix(w.Rel, "7e"); ok && rel != "" && w.At > 0 && msg[w.At-1] == '%' {
		return w.At - 1, UserMark + "/" + strings.TrimLeft(rel, "/"), true
	}
	return w.At, w.Rel, false
}

// UserFolderWords: the users' folders text names alone ("~/bob", "~/bob/"
// with nothing of a path after its "/": a path below one is a store's
// word, or read as one), each from the "spaces/" before it where one is
// ("spaces/~/bob", the old spelling), its Rel "~/<name>" with the name's
// case folded as PlaceOf folds a folder's ("~/Bob" is bob's), its Store
// none.
func UserFolderWords(text string) []StoreWord {
	var out []StoreWord
	mark := UserMark + "/"
	for i := strings.Index(text, mark); i >= 0; i = nextIndex(text, mark, i) {
		rest := text[i+len(mark):]
		n := strings.IndexFunc(rest, func(r rune) bool { return !PathNameRune(r) && r != '-' })
		if n < 0 {
			n = len(rest)
		}
		name, end := rest[:n], i+len(mark)+n
		if after, slash := strings.CutPrefix(rest[n:], "/"); slash {
			// Its path goes on where a name's rune follows, past dots and
			// dashes ("~/bob/.x"); a sentence's "." ends it ("~/bob/.").
			if r, _ := utf8.DecodeRuneInString(strings.TrimLeft(after, "./-")); PathNameRune(r) || r == '~' || r == '\\' || r == '%' {
				continue
			}
			end++
		}
		if name == "" {
			continue
		}
		from := i
		if strings.HasSuffix(ASCIILower(text[:i]), SpacesDir+"/") {
			from -= len(SpacesDir) + 1
		}
		out = append(out, StoreWord{Word: text[from:end], At: from, Rel: mark + FoldName(name)})
	}
	return out
}

// nextIndex: where sub is found in s after the one found at i, -1 for
// none.
func nextIndex(s, sub string, i int) int {
	if j := strings.Index(s[i+1:], sub); j >= 0 {
		return i + 1 + j
	}
	return -1
}

// AddressJudge: how URLAddressHidden judges a URL's addresses for its
// reader: Kept, whether a key is a store's or a space's the wiki knows;
// Sees, whether the reader is shown such a key's words; SeesUser,
// whether the reader is shown a user's folder by that user's name.
type AddressJudge struct {
	Kept, Sees, SeesUser func(string) bool
}

// URLAddressHidden: the first address of the wiki in the URL text (after
// its "://", URLSpans) that j's reader doesn't see, and whether there is
// one. The URL is read percent-decoded, its HTML character references
// too (as often as it holds an escape, "%257E" and "&#126;" too; one
// still holding an escape after PercentDecoded's rounds is hidden
// whole), its case folded, and cut into segments (urlSegments): a
// segment that is a store's key or a space j keeps ("dev", "ops" with no
// store) is judged as a word of it anywhere; "~" is that user's store or
// private space named next where it is one ("uploads/~alice/journal/x"),
// else that user's folder (SeesUser).
func URLAddressHidden(text string, j AddressJudge) (string, bool) {
	decoded, ok := PercentDecoded(text)
	if !ok {
		return "", true
	}
	segs := urlSegments(FoldName(decoded))
	sees := func(key string) bool { return !j.Kept(key) || j.Sees(key) }
	for i := 0; i < len(segs); i++ {
		if segs[i] != UserMark {
			if !sees(segs[i]) {
				return segs[i], true
			}
			continue
		}
		if i+1 == len(segs) || segs[i+1] == UserMark {
			continue
		}
		name := segs[i+1]
		folder := UserMark + "/" + name
		if i+2 < len(segs) && j.Kept(folder+"/"+segs[i+2]) {
			if key := folder + "/" + segs[i+2]; !sees(key) {
				return key, true
			}
		} else if !j.SeesUser(name) {
			return folder, true
		}
		i++
	}
	return "", false
}

// HideOtherStores: text, landing in the store key under l, as the read
// side shows it to a reader who sees key's store alone (design-9 open
// point 3c), judging each path by the places the settings name (names:
// people's Settings.Names) and nothing else: each word (StoreWords, a
// user's folder alone: UserFolderWords) whose path, read as its user's
// mark or "%7E" before it says (markedUserRel) or without it, as spelled
// or cleaned
// ("main/../dev/x" is dev's, "main/x/../../dev/y" main's and dev's), lies
// in a place names knows other than key's store (landHides), and each URL holding an address of one
// (URLAddressHidden), hidden as HideJudged hides them, with the rest of
// its line, a word overlapping a hidden one with it. files: the rels the
// commit writes, moves or commits, in whose names a word of another place
// hides no more than itself (OwnWords). A word of no place names knows ("client/server",
// "~/ghost") is kept as written, so a summary loses only what names
// another place; the read side still judges it per reader. And the
// places hidden, each once, for the log; none, and text as it is, under
// any layout but SpaceStores. Where a summary lands, so a clone of key's
// history gives no other place's names (store's Land).
func (l StoreLayout) HideOtherStores(text, key string, files []string, names func(key string) bool) (string, []string) {
	if l != SpaceStores {
		return text, nil
	}
	own := FoldName(key)
	ownUser, _, _ := strings.Cut(strings.TrimPrefix(own, UserMark+"/"), "/")
	if !strings.HasPrefix(own, UserMark+"/") {
		ownUser = ""
	}
	var words []JudgedWord
	places := map[StoreWord]string{}
	judge := func(w StoreWord, placed bool, rels ...string) {
		at, hides := "", false
		for _, rel := range rels {
			if at, hides = landHides(rel, own, ownUser, names); hides {
				break
			}
		}
		words, places[w] = append(words, JudgedWord{Word: w, Hidden: hides, Placed: placed}), at
	}
	for _, w := range UserFolderWords(text) {
		judge(w, true, w.Rel)
	}
	urls := URLSpans(text)
	j := AddressJudge{Kept: names, Sees: func(k string) bool { return k == own },
		SeesUser: func(name string) bool { return name == ownUser || !names(UserMark+"/"+name) }}
	for _, u := range urls {
		if at, hide := URLAddressHidden(text[u.From:u.To], j); hide {
			w := StoreWord{Word: text[u.From:u.To], At: u.From, Rel: at}
			words, places[w] = append(words, JudgedWord{Word: w, Hidden: true, Placed: true}), at
		}
	}
	for _, w := range l.StoreWords(text) {
		// One starting in a URL is the URL's to judge (URLAddressHidden),
		// unless its store, as spelled, is a place names knows: as the
		// read side drops it (withoutNoStoreInsideShown).
		judge(w, !slices.ContainsFunc(urls, func(u URLSpan) bool { return u.From <= w.At && w.At < u.To }), wordReadings(text, w)...)
	}
	words = append(words, l.OwnWords(text, files)...)
	// In the read side's order (access's hideStoreWords), so a part is
	// named by the same word.
	slices.SortStableFunc(words, func(a, b JudgedWord) int { return a.Word.At - b.Word.At })
	var hidden []string
	for _, w := range withoutNoStoreInsideShown(words, names, urls) {
		if w.Hidden && !slices.Contains(hidden, places[w.Word]) {
			hidden = append(hidden, places[w.Word])
		}
	}
	if len(hidden) == 0 {
		return text, nil
	}
	return l.HideJudged(text, words, names, urls), hidden
}

// wordReadings: the paths the word w of text may be read as: as its
// user's mark before it says (markedUserRel) and without the mark, as
// "~/dev/plan" and "%7Edev/plan" are no user's path but dev's; its rel
// alone where no mark stands before it.
func wordReadings(text string, w StoreWord) []string {
	if _, rel, marked := markedUserRel(text, w); marked {
		return []string{rel, strings.TrimPrefix(rel, UserMark+"/")}
	}
	return []string{w.Rel}
}

// landHides: whether the path rel lies in a place names knows other than
// the store own (of the user ownUser, "" for a space's), as spelled or
// cleaned, and that place's key (pathHides): either reading may be the
// one a reader takes, so a path cleaning into own still hides the place
// it is spelled in ("main/x/../../dev/y" in dev names main's x), and one
// spelled in own the place it cleans into ("~/alice/journal/../home/x").
func landHides(rel, own, ownUser string, names func(string) bool) (string, bool) {
	if at, hides := pathHides(rel, own, ownUser, names); hides {
		return at, true
	}
	return pathHides(path.Clean(rel), own, ownUser, names)
}

// pathHides: landHides of rel read as it is: a store's (StoreOf) names
// knows other than own, or any path in a user's folder names knows
// outside own, that folder alone too where it isn't ownUser's ("~/bob").
func pathHides(rel, own, ownUser string, names func(string) bool) (string, bool) {
	if key, _, ok := StoreOf(SpaceStores, rel+"/."); ok && (key == own || names(key)) {
		return key, key != own
	}
	rest, mine := strings.CutPrefix(rel, UserMark+"/")
	user, _, below := strings.Cut(rest, "/")
	folder := UserMark + "/" + user
	if !mine || user == "" || !names(folder) {
		return "", false
	}
	return folder, below || user != ownUser
}
