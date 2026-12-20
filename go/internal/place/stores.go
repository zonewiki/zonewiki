// The stores a wiki is kept in: which one holds a wiki rel, under the
// layout of the time (one store for the whole wiki, or one per space).

package place

import (
	"slices"
	"strings"
	"unicode/utf8"
	"zonewiki/internal/mdtext"
)

// StoreLayout: how a wiki's files are split among its stores.
type StoreLayout int

const (
	// OneStore: every rel is in the one store "" (today's wiki, and a
	// wiki in SQLite always).
	OneStore StoreLayout = iota
	// SpaceStores: one store per space, a rel's first names say which:
	// "~", a user's name and a private space's name, or a made space's
	// name (or "main"), each followed by the rel inside it.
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
// names (alice/home/x).
func (l StoreLayout) Slug(name string) string {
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

// PromotedSlug: where a note moved into the wiki goes under l, folder/name
// with date_ before the name where the date is kept (mdtext.PromotedSlug,
// its answer under OneStore); under SpaceStores the folder's space key
// stays as written (Slug). "" where the name slugs to nothing.
func (l StoreLayout) PromotedSlug(folder, name, date string) string {
	inner := mdtext.PromotedSlug("", name, date)
	if l != SpaceStores || inner == "" || strings.Trim(folder, " /") == "" {
		return mdtext.PromotedSlug(folder, name, date)
	}
	return l.Slug(strings.TrimRight(folder, " /") + "/" + inner)
}

// StoreWord: a word of a text that is a rel of a store, as it was spelt.
type StoreWord struct {
	Word  string // the word as written, with the words its name goes on in (NameWordsEnd)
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
			if n, key, rel, ok := storeWordAt(text[i:]); ok {
				found = append(found, StoreWord{Word: text[i : i+n], Store: key, At: i, Rel: rel})
			}
		}
		prev = r
	}
	return found
}

// storeWordAt: the length of the word of StoreWords that text starts
// with, the key of its store under SpaceStores and the rel it reads as;
// false where it is no store's rel.
func storeWordAt(text string) (n int, key, rel string, ok bool) {
	path := text[:storePathLen(text)]
	rel = strings.NewReplacer("%2f", "/", `\`, "/").Replace(FoldName(path))
	if !strings.Contains(rel, "/") {
		return 0, "", "", false
	}
	rel = strings.TrimRight(strings.TrimPrefix(rel, SpacesDir+"/"), "/")
	if key, _, ok = StoreOf(SpaceStores, rel+"/."); !ok {
		return 0, "", "", false
	}
	return NameWordsEnd(text, len(path)), key, rel, true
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
