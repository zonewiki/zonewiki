package embeds

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// embedsKind: a kind for the tests, [[<name>:args]], whose refs are its
// args by name, whose Rewrite and Words append a mark of its own, so that
// the order the registry calls them in shows.
type embedsKind struct {
	name    string
	re      *regexp.Regexp
	readers bool
}

func newEmbedsKind(name string, readers bool) embedsKind {
	return embedsKind{name: name, re: regexp.MustCompile(`\[\[` + name + `:([^\]]*)\]\]`), readers: readers}
}

func (k embedsKind) Name() string            { return k.name }
func (k embedsKind) Pattern() *regexp.Regexp { return k.re }
func (k embedsKind) Refs(args string) []Ref  { return []Ref{{Kind: k.name, Name: args}} }
func (k embedsKind) Rewrite(text string, m Move) string {
	return text + "|" + k.name + ":" + m.Slug + ">" + m.NewSlug
}
func (k embedsKind) Words(at Site, text string) string { return text + "|" + k.name + "@" + at.Slug }
func (k embedsKind) ForReaders() bool                  { return k.readers }
func (k embedsKind) Inline() bool                      { return false }

func embedsTwoKinds() *Kinds {
	return Of(newEmbedsKind("tasks", false), newEmbedsKind("task", true))
}

// Of refuses a nil kind and two kinds of one name.
func TestOfRefusesANilKindAndANameTwice(t *testing.T) {
	for name, kinds := range map[string][]Kind{
		"nil":   {newEmbedsKind("tasks", false), nil},
		"twice": {newEmbedsKind("tasks", false), newEmbedsKind("tasks", true)},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: Of took it", name)
				}
			}()
			Of(kinds...)
		}()
	}
	if ks := embedsTwoKinds(); len(ks.All()) != 2 || ks.All()[0].Name() != "tasks" || ks.All()[1].Name() != "task" {
		t.Errorf("All: %v", ks.All())
	}
	if got := Of().Refs("[[tasks:a]]"); got != nil {
		t.Errorf("no kinds: refs %v", got)
	}
}

// Refs reads the text with its code masked, kind by kind in their order;
// Has reads it as it is, code included.
func TestRefsMaskCodeAndHasReadsItAsItIs(t *testing.T) {
	ks := embedsTwoKinds()
	text := "[[task:b]] [[tasks:a]] `[[tasks:code]]`\n\n```\n[[task:fenced]]\n```\n[[tasks:c]]\n"
	want := []Ref{{Kind: "tasks", Name: "a"}, {Kind: "tasks", Name: "c"}, {Kind: "task", Name: "b"}}
	if got := ks.Refs(text); !reflect.DeepEqual(got, want) {
		t.Errorf("Refs: %v, want %v", got, want)
	}
	if got := ks.Has("```\n[[task:fenced]]\n```\n"); !reflect.DeepEqual(got, []string{"task"}) {
		t.Errorf("Has in a fenced block: %v", got)
	}
	if got := ks.Refs("```\n[[task:fenced]]\n```\n"); got != nil {
		t.Errorf("Refs in a fenced block: %v", got)
	}
	if got := ks.Has("[[tasks:a]] [[task:b]]"); !reflect.DeepEqual(got, []string{"tasks", "task"}) {
		t.Errorf("Has: %v", got)
	}
	if got := ks.Has("[[chat:x]]"); got != nil {
		t.Errorf("Has of no kind's: %v", got)
	}
}

// ForReaders: a kind that is ForReaders matches the text as it is, a
// fenced block's embed counted; a kind that isn't counts for nothing.
func TestForReadersReadsTheTextAsItIs(t *testing.T) {
	ks := embedsTwoKinds()
	for text, want := range map[string]bool{
		"[[task:b]]":                         true,
		"```\n[[task:fenced]]\n```\n":        true,
		"`[[task:code]]`":                    true,
		"[[tasks:a]]\n```\n[[tasks:b]]\n```": false,
		"[[chat:x]]":                         false,
	} {
		if got := ks.ForReaders(text); got != want {
			t.Errorf("ForReaders(%q): %v, want %v", text, got, want)
		}
	}
}

// Rewrite and Words hand the text to each kind in turn, in their order.
func TestRewriteAndWordsGoThroughEachKindInOrder(t *testing.T) {
	ks := embedsTwoKinds()
	if got := ks.Rewrite("x", Move{Slug: "a", NewSlug: "b"}); got != "x|tasks:a>b|task:a>b" {
		t.Errorf("Rewrite: %q", got)
	}
	if got := ks.Words(Site{Slug: "p"}, "x"); got != "x|tasks@p|task@p" {
		t.Errorf("Words: %q", got)
	}
}

// Strip drops the embeds of the kinds drop takes (nil: all), code
// included, and leaves the rest as it is.
func TestStripDropsTheKindsAskedForCodeIncluded(t *testing.T) {
	ks := embedsTwoKinds()
	text := "a [[tasks:x]] b [[task:y]] `[[tasks:z]]` [[chat:w]]"
	if got := ks.Strip(text, nil); got != "a  b  `` [[chat:w]]" {
		t.Errorf("Strip all: %q", got)
	}
	notForReaders := func(k Kind) bool { return !k.ForReaders() }
	if got := ks.Strip(text, notForReaders); got != "a  b [[task:y]] `` [[chat:w]]" {
		t.Errorf("Strip not ForReaders: %q", got)
	}
	if got := ks.Strip(text, func(Kind) bool { return false }); got != text {
		t.Errorf("Strip none: %q", got)
	}
	// One pass per kind: a [[task:…]] made by joining the text around a
	// dropped [[tasks:…]] stays, as a drop of the tasks' pattern alone leaves it.
	joined := "[[task:[[tasks:x]]ab]]"
	if got := ks.Strip(joined, notForReaders); got != "[[task:ab]]" {
		t.Errorf("Strip joined: %q", got)
	}
	if got := ks.Strip("", nil); got != "" || strings.Contains(ks.Strip(text, nil), "[[task") {
		t.Errorf("Strip: %q", got)
	}
}
