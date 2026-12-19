// The grep's contract (RunGrep): the lines of the scope's pages only, by
// slug then line, in the dialect every store shares; the zero Scope
// reading nothing, not even the pattern; a refused scope, a refused
// pattern, an ended context and a failed listing each an error with no
// hits, never "nothing matched".

package storagetest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"testing"
	"time"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// grepWiki: what each of the grep's contract tests starts from: lines
// that match "find me" in pages at the top, in folders and spaces, in a
// top page named as a space's folder, in a binary page, and in what is
// no page.
var grepWiki = map[string]string{
	"index.md":                         "# Home\nfind me\n",
	"a.md":                             "find me\n",
	"a-b.md":                           "find me\n",
	"spaces.md":                        "find me at the top\n",
	"bin.md":                           "find me\x00\n",
	"notes/a.md":                       "find me\nfind you\n",
	"notes/deep/b.md":                  "fiind me\n",
	"notes-x/c.md":                     "no\nfind me",
	place.SpaceFolder("dev") + "/d.md": "# D\nfind me\nnot this\nFIND ME too\n",
	alice + "/e.md":                    "find me\n",
	alice + "/_assets/u.md":            "find me\n",
	"_x/page.md":                       "find me\n",
	"notes/a.txt":                      "find me\n",
	".git/HEAD.md":                     "find me\n",
}

// grepContractStore: a store of grepWiki its Maker made, as a Grepper.
func grepContractStore(t *testing.T, make Maker) storage.Grepper {
	t.Helper()
	g, ok := make(t, Rules(), maps.Clone(grepWiki)).(storage.Grepper)
	if !ok {
		t.Fatal("the store is no storage.Grepper")
	}
	return g
}

// grepContractSlugs: each hit as "slug:number:line".
func grepContractSlugs(hits []storage.GrepHit) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, fmt.Sprintf("%s:%d:%s", h.Slug, h.Number, h.Line))
	}
	return out
}

// RunGrep: the grep's contract, a subtest each, for a store that is a
// storage.Grepper; unlistable makes a folder it can't list.
func RunGrep(t *testing.T, make Maker, unlistable Unlistable) {
	t.Helper()
	for name, f := range map[string]func(t *testing.T, ctx context.Context, g storage.Grepper){
		"the zero Scope reads nothing, not even the pattern": grepContractZero,
		"a refused scope is ErrBadScope":                     grepContractBadScope,
		"hits by slug, then line":                            grepContractOrder,
		"only the scope's pages":                             grepContractScope,
		"the shared dialect":                                 grepContractDialect,
		"a refused pattern is a GrepError":                   grepContractBadPattern,
		"an ended context is TimedOut":                       grepContractEnded,
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); f(t, context.Background(), grepContractStore(t, make)) })
	}
	t.Run("a folder it can't list is an error", func(t *testing.T) {
		t.Parallel()
		st := make(t, Rules(), maps.Clone(grepWiki))
		unlistable(t, st, "notes/long")
		hits, err := st.(storage.Grepper).Grep(context.Background(), storage.GrepAsk{Pattern: "find", In: storage.Under("notes")})
		if err == nil || !storage.OnlySkipped(err) && hits != nil {
			t.Errorf("%q, %v: a folder that can't be listed read as one with nothing found", grepContractSlugs(hits), err)
		}
	})
}

// grepContractZero: the zero Scope, of any making: nil, nil, though the
// pattern is none.
func grepContractZero(t *testing.T, ctx context.Context, g storage.Grepper) {
	for name, in := range map[string]storage.Scope{"zero": {}, "Under()": storage.Under(), "In()": storage.In(), "zero.But": storage.Scope{}.But("a")} {
		if hits, err := g.Grep(ctx, storage.GrepAsk{Pattern: "(", In: in}); hits != nil || err != nil {
			t.Errorf("%s: %q, %v", name, grepContractSlugs(hits), err)
		}
	}
}

// grepContractBadScope: a folder or a rel left out that the rules refuse,
// and a rel left out of a deep part: ErrBadScope, no hits, before the
// pattern is looked at (a pattern none reads).
func grepContractBadScope(t *testing.T, ctx context.Context, g storage.Grepper) {
	for name, in := range map[string]storage.Scope{
		`Under("_x")`:                 storage.Under("_x"),
		`In("notes/~x")`:              storage.In("notes/~x"),
		`In("").But("_x/page")`:       storage.In("").But("_x/page"),
		`Under("notes").But(deep)`:    storage.Under("notes").But("notes/deep"),
		`Whole().But("spaces")`:       storage.Whole().But(place.SpacesDir),
		`In("").And(Under(n).But(d))`: storage.In("").And(storage.Under("notes").But("notes/deep")),
	} {
		for _, pattern := range []string{"find", "("} {
			if hits, err := g.Grep(ctx, storage.GrepAsk{Pattern: pattern, In: in}); hits != nil || !errors.Is(err, storage.ErrBadScope) {
				t.Errorf("%s, %q: %q, %v; want ErrBadScope", name, pattern, grepContractSlugs(hits), err)
			}
		}
	}
}

// grepContractOrder: every page's matching lines, by slug in byte order
// ("a" before "a-b", "notes-x" before "notes/"), then line; the binary
// page and what is no page left out.
func grepContractOrder(t *testing.T, ctx context.Context, g storage.Grepper) {
	hits, err := g.Grep(ctx, storage.GrepAsk{Pattern: "find (me|you)", In: storage.Whole()})
	want := fmt.Sprint([]string{"a:1:find me", "a-b:1:find me", "index:2:find me", "notes-x/c:2:find me", "notes/a:1:find me",
		"notes/a:2:find you", "spaces:1:find me at the top", place.SpaceFolder("dev") + "/d:2:find me", alice + "/e:1:find me"})
	if got := fmt.Sprint(grepContractSlugs(hits)); err != nil || got != want {
		t.Errorf("%s, %v; want %s", got, err, want)
	}
}

// grepContractScope: the scope's pages only: In("") nothing below the
// top, a page left out of an In part not read, though a folder of its
// name is (an unseen top page "spaces" and a seen space).
func grepContractScope(t *testing.T, ctx context.Context, g storage.Grepper) {
	for name, c := range map[string]struct {
		scope storage.Scope
		hits  []string
	}{
		`In("")`:               {storage.In(""), []string{"a:1:find me", "a-b:1:find me", "index:2:find me", "spaces:1:find me at the top"}},
		`In("notes")`:          {storage.In("notes"), []string{"notes/a:1:find me"}},
		`Under("notes")`:       {storage.Under("notes"), []string{"notes/a:1:find me"}},
		`Under("spaces/dev")`:  {storage.Under(place.SpaceFolder("dev")), []string{place.SpaceFolder("dev") + "/d:2:find me"}},
		`In("").But(spaces,a)`: {storage.In("").But(place.SpacesDir, "a"), []string{"a-b:1:find me", "index:2:find me"}},
		`Under(spaces).And(In("").But(spaces))`: {storage.Under(place.SpacesDir).And(storage.In("").But(place.SpacesDir)),
			[]string{"a:1:find me", "a-b:1:find me", "index:2:find me", place.SpaceFolder("dev") + "/d:2:find me", alice + "/e:1:find me"}},
	} {
		hits, err := g.Grep(ctx, storage.GrepAsk{Pattern: "find me", In: c.scope})
		if got := fmt.Sprint(grepContractSlugs(hits)); err != nil || got != fmt.Sprint(c.hits) {
			t.Errorf("%s: %s, %v; want %q", name, got, err, c.hits)
		}
	}
}

// grepContractDialect: what extended regexes, PCRE and RE2 read alike,
// each pattern with the hits it gives in spaces/dev and notes.
func grepContractDialect(t *testing.T, ctx context.Context, g storage.Grepper) {
	in := storage.Under(place.SpaceFolder("dev")).And(storage.Under("notes"))
	for _, c := range []struct {
		pattern string
		fold    bool
		want    []string
	}{
		{"find me", false, []string{"notes/a:1", place.SpaceFolder("dev") + "/d:2"}},
		{"find me", true, []string{"notes/a:1", place.SpaceFolder("dev") + "/d:2", place.SpaceFolder("dev") + "/d:4"}},
		{"FIND ME", false, []string{place.SpaceFolder("dev") + "/d:4"}},
		{"^find me$", false, []string{"notes/a:1", place.SpaceFolder("dev") + "/d:2"}},
		{"too$", false, []string{place.SpaceFolder("dev") + "/d:4"}},
		{"^#", false, []string{place.SpaceFolder("dev") + "/d:1"}},
		{"f.nd [a-m]e", false, []string{"notes/a:1", place.SpaceFolder("dev") + "/d:2"}},
		{"find [^m]", false, []string{"notes/a:2"}},
		{"fi+nd", false, []string{"notes/a:1", "notes/a:2", "notes/deep/b:1", place.SpaceFolder("dev") + "/d:2"}},
		{"fi{2}nd", false, []string{"notes/deep/b:1"}},
		{"fi?i?nd y", false, []string{"notes/a:2"}},
		{"(not|you)", false, []string{"notes/a:2", place.SpaceFolder("dev") + "/d:3"}},
		{"x*y", false, []string{"notes/a:2"}},
		{"nomatch|neither", false, nil},
	} {
		hits, err := g.Grep(ctx, storage.GrepAsk{Pattern: c.pattern, IgnoreCase: c.fold, In: in})
		var got []string
		for _, h := range hits {
			got = append(got, fmt.Sprintf("%s:%d", h.Slug, h.Number))
		}
		if err != nil || fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%q (ignoring case %v): %q, %v; want %q", c.pattern, c.fold, got, err, c.want)
		}
	}
}

// grepContractBadPattern: a pattern no dialect reads: a *GrepError that
// says what is wrong with it, no hits.
func grepContractBadPattern(t *testing.T, ctx context.Context, g storage.Grepper) {
	for _, pattern := range []string{"(", "[a", "a{2,1}"} {
		hits, err := g.Grep(ctx, storage.GrepAsk{Pattern: pattern, In: storage.Whole()})
		var ge *storage.GrepError
		if hits != nil || !errors.As(err, &ge) || ge.Pattern == "" || ge.TimedOut {
			t.Errorf("%q: %q, %v", pattern, grepContractSlugs(hits), err)
		}
	}
}

// grepContractEnded: a context cancelled or past its deadline: a
// *GrepError TimedOut, no hits.
func grepContractEnded(t *testing.T, ctx context.Context, g storage.Grepper) {
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	past, cancelPast := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancelPast()
	for name, ended := range map[string]context.Context{"cancelled": cancelled, "past its deadline": past} {
		hits, err := g.Grep(ended, storage.GrepAsk{Pattern: "find", In: storage.Whole()})
		var ge *storage.GrepError
		if hits != nil || !errors.As(err, &ge) || !ge.TimedOut {
			t.Errorf("%s: %q, %v", name, grepContractSlugs(hits), err)
		}
	}
}
