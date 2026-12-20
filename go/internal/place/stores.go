// The stores a wiki is kept in: which one holds a wiki rel, under the
// layout of the time (one store for the whole wiki, or one per space).

package place

import (
	"strings"
	"unicode"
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
	Word  string // the word as written, without quotes, brackets or trailing punctuation
	Store string // the key of the store it is a rel of (StoreOf), its case folded
}

// StoreWords: the words of text that are rels of a store of l, in the
// order they stand, each with its store key. A word ends at white space,
// a quote, a bracket or a comma or semicolon, and loses trailing
// punctuation; it is read by its spelling alone, its case folded
// (FoldName), so a text over-names a store, never under: "Dev/plan" is a
// rel of "dev", "read/write" one of the store "read" (whether the word
// means a path is not asked). Under OneStore there are none: the one
// store "" is no word's.
func (l StoreLayout) StoreWords(text string) []StoreWord {
	if l != SpaceStores {
		return nil
	}
	var found []StoreWord
	for _, w := range strings.FieldsFunc(text, endsStoreWord) {
		w = strings.TrimRight(w, ".:!?")
		if key, _, ok := StoreOf(l, FoldName(w)); ok {
			found = append(found, StoreWord{Word: w, Store: key})
		}
	}
	return found
}

// endsStoreWord: whether r ends a word of StoreWords: white space, a
// quote (plain or typographic), a bracket, a comma or a semicolon.
func endsStoreWord(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("\"'`“”‘’„«»()[]{}<>,;", r)
}
