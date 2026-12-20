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

// StoreWords: the words of text that are rels of a store of l, each with
// its store key, in the order they start. A word may start at any rune
// that follows one which cannot continue a name (anything but a letter
// or digit as FoldName folds it, or a dot), or that follows "%2F", so
// "**main/x**", "[[/dev/plan]]", "[[x|dev/plan]]", "key=dev/plan" and
// "https://host/dev/plan" each name dev or main; it runs to white space,
// a quote or a bracket and loses trailing runes other than letters,
// digits and "/". Words may overlap: one that starts inside another is
// found too ("main/dev/plan" gives "dev/plan" as well, "~/alice/home/x"
// "alice/home/x"), since either reading may be the true one
// ("http://localhost/dev/plan"). A word is read by its spelling alone,
// its case folded, so a text over-names a store, never under:
// "Dev/plan" is a rel of "dev", "read/write" one of the store "read"
// (whether the word means a path is not asked). A store's key alone is
// a word of it ("~/alice/secret", "dev/"), but a space's name without a
// slash is not ("dev": that is any word). The old spelling under
// "spaces/" names the same store ("spaces/dev/x", "spaces/~/alice/home");
// "%2F" and a backslash are read as "/". Look-alike letters that fold to
// no ASCII letter (a fullwidth "～" or "ｄ") are not read as one. Under
// OneStore there are none: the one store "" is no word's.
func (l StoreLayout) StoreWords(text string) []StoreWord {
	if l != SpaceStores {
		return nil
	}
	var found []StoreWord
	prev := ' '
	for i, r := range text {
		starts := !continuesName(prev) || i >= 3 && strings.EqualFold(text[i-3:i], "%2f")
		if starts && !endsStoreWord(r) {
			if w, key, ok := storeWordAt(text[i:]); ok {
				found = append(found, StoreWord{Word: w, Store: key})
			}
		}
		prev = r
	}
	return found
}

// storeWordAt: the word of StoreWords that text starts with, and the key
// of its store under SpaceStores; false where it is no store's rel.
func storeWordAt(text string) (word, key string, ok bool) {
	if end := strings.IndexFunc(text, endsStoreWord); end >= 0 {
		text = text[:end]
	}
	word = strings.TrimRightFunc(text, func(r rune) bool { return r != '/' && !nameLetter(r) })
	rel := strings.NewReplacer("%2f", "/", `\`, "/").Replace(FoldName(word))
	if !strings.Contains(rel, "/") {
		return "", "", false
	}
	rel = strings.TrimRight(strings.TrimPrefix(rel, SpacesDir+"/"), "/")
	key, _, ok = StoreOf(SpaceStores, rel+"/.")
	return word, key, ok
}

// endsStoreWord: whether r ends a word of StoreWords: white space, a
// quote (plain or typographic) or a bracket.
func endsStoreWord(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("\"'`“”‘’„«»()[]{}<>", r)
}

// continuesName: whether r continues a name before it, so no word of
// StoreWords starts after it: a letter or digit (nameLetter) or a dot.
func continuesName(r rune) bool { return r == '.' || nameLetter(r) }

// nameLetter: whether r is, its case folded (FoldName), an ASCII letter
// or digit.
func nameLetter(r rune) bool {
	f := FoldName(string(r))
	return len(f) == 1 && ('a' <= f[0] && f[0] <= 'z' || '0' <= f[0] && f[0] <= '9')
}
