// Package embeds: the kinds of embed a page's text may hold, written
// [[<name>: args]] (the tasks' two today: [[tasks: …]], [[task:…]]), and
// the registry of a wiki's kinds (Kinds), through which the pages reach
// the kinds they don't know: what an embed points to, its words for
// search, and its text as a move of pages leaves it. A leaf: it imports of
// Zonewiki only mdtext (code masked), and names no wiki; a kind is made
// where what it names lives, and handed in.
package embeds

import (
	"regexp"
	"zonewiki/internal/mdtext"
)

// Kind is one kind of embed in page text, written [[<name>: args]].
type Kind interface {
	// Name: what stands before the colon: "tasks", "task", later "chat".
	Name() string
	// Pattern: one embed of the kind in a text whose code is masked; group 1 is its args.
	Pattern() *regexp.Regexp
	// Refs: what an embed with these args points to.
	Refs(args string) []Ref
	// Rewrite: text with its embeds of this kind as a move of pages leaves them.
	Rewrite(text string, m Move) string
	// Words: text, as it is (code included), with each embed of this kind as the words every reader of the
	// page at sees in its place; a kind whose embeds say nothing of their own returns the text unchanged.
	Words(at Site, text string) string
	// ForReaders: Words depends on who reads the page (a task's title): a page with such an embed is kept
	// from a reader that sees none of what the kind names.
	ForReaders() bool
	// Inline: read in a task's notes and comments too, not only in a page.
	Inline() bool
}

// Ref: what an embed points to: a page (its slug) or a name of the kind's own (a list's address, a task's id).
type Ref struct{ Kind, Page, Name string }

// Site: the page a text is of ("" for none).
type Site struct{ Slug string }

// Move: a move of pages, as one text sees it.
type Move struct {
	Slug, NewSlug string            // the page whose text this is, before and after (equal: it stays)
	Moves         map[string]string // every page the operation moves, old → new slug
	Follows       bool              // the text's place names the moved pages by their new address (LinksInto)
	// Space: set where the move is a space's store renamed whole (Share…,
	// Make private), whose lists change owner with it; nil for a move of
	// pages, whose Slug, NewSlug say whose a text's lists are.
	Space *SpaceRename
}

// SpaceRename: a space's store renamed whole, as one text sees it: whose
// the space's tasks and lists were and are (From, To), and whose lists
// the text names as written (Home: where a plain name is read), each an
// owner as the tasks write one (taskmodel's Owner.String), since embeds
// names no owner of its own.
type SpaceRename struct{ From, To, Home string }

// Kinds: the kinds of a wiki, in the order they were given. Of refuses two of one name.
type Kinds struct {
	kinds []Kind
}

// Of: the registry of kinds, in their order; it panics on a nil kind or a
// name given twice, which would leave one kind's embeds to the other.
func Of(kinds ...Kind) *Kinds {
	seen := map[string]bool{}
	for _, k := range kinds {
		if k == nil {
			panic("embeds.Of: a nil kind")
		}
		if seen[k.Name()] {
			panic("embeds.Of: two kinds named " + k.Name())
		}
		seen[k.Name()] = true
	}
	return &Kinds{kinds: append([]Kind(nil), kinds...)}
}

// All: the kinds, in their order (a copy): for who keeps a part of its own
// per kind, as the web its view of each.
func (ks *Kinds) All() []Kind { return append([]Kind(nil), ks.kinds...) }

// Refs: what the embeds of every kind in text point to, code masked, kind
// by kind in their order, each kind's in the text's.
func (ks *Kinds) Refs(text string) []Ref {
	masked, _ := mdtext.MaskCode(text)
	var out []Ref
	for _, k := range ks.kinds {
		for _, m := range k.Pattern().FindAllStringSubmatch(masked, -1) {
			out = append(out, k.Refs(m[1])...)
		}
	}
	return out
}

// Has: the names of the kinds whose pattern matches the text as it is,
// code included.
func (ks *Kinds) Has(text string) []string {
	var out []string
	for _, k := range ks.kinds {
		if k.Pattern().MatchString(text) {
			out = append(out, k.Name())
		}
	}
	return out
}

// ForReaders: a kind that Has(text) names, the text as it is, code
// included, is ForReaders: search reads the text with words for a reader
// in place of such an embed, a code block's too, so a page that holds one
// is kept from a reader who sees none of what it names.
func (ks *Kinds) ForReaders(text string) bool {
	for _, k := range ks.kinds {
		if k.ForReaders() && k.Pattern().MatchString(text) {
			return true
		}
	}
	return false
}

// Rewrite: text as the move m leaves it, each kind's Rewrite in turn.
func (ks *Kinds) Rewrite(text string, m Move) string {
	for _, k := range ks.kinds {
		text = k.Rewrite(text, m)
	}
	return text
}

// Words: text with each kind's embeds as their words to the readers of at,
// each kind's Words in turn.
func (ks *Kinds) Words(at Site, text string) string {
	for _, k := range ks.kinds {
		text = k.Words(at, text)
	}
	return text
}

// Strip: the text as it is without the embeds of the kinds drop takes
// (nil: every kind), each such kind's Pattern replaced by "" in turn. It
// masks no code: the caller masks where it wants to.
func (ks *Kinds) Strip(text string, drop func(Kind) bool) string {
	for _, k := range ks.kinds {
		if drop == nil || drop(k) {
			text = k.Pattern().ReplaceAllString(text, "")
		}
	}
	return text
}

// IsEmbed: the wikilink link, as matched (mdtext.WikilinkRE), is an
// embed of a kind, whose Pattern matches all of it, so a walk of page
// links leaves it. inline: link is in a task's text, where only an Inline
// kind's embed is one. Anything else that looks like one ([[task:abc]],
// [[ tasks: x]]) renders as a page link, and is one. A nil Kinds has none.
func (ks *Kinds) IsEmbed(link string, inline bool) bool {
	if ks == nil {
		return false
	}
	for _, k := range ks.kinds {
		if inline && !k.Inline() {
			continue
		}
		if loc := k.Pattern().FindStringIndex(link); loc != nil && loc[0] == 0 && loc[1] == len(link) {
			return true
		}
	}
	return false
}
