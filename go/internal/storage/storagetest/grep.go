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
// that match "find me" in pages of main, in folders and in the other
// spaces, in a main page named as a space's folder, in a binary page, and
// in what is no page.
var grepWiki = map[string]string{
	"main/index.md":                    "# Home\nfind me\n",
	"main/a.md":                        "find me\n",
	"main/a-b.md":                      "find me\n",
	"main/dev.md":                      "find me in main\n",
	"main/bin.md":                      "find me\x00\n",
	"main/notes/a.md":                  "find me\nfind you\n",
	"main/notes/deep/b.md":             "fiind me\n",
	"main/notes-x/c.md":                "no\nfind me",
	place.SpaceFolder("dev") + "/d.md": "# D\nfind me\nnot this\nFIND ME too\n",
	alice + "/e.md":                    "find me\n",
	alice + "/_assets/u.md":            "find me\n",
	"main/_x/page.md":                  "find me\n",
	"main/notes/a.txt":                 "find me\n",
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
		unlistable(t, st, "main/notes/long")
		hits, err := st.(storage.Grepper).Grep(context.Background(), storage.GrepAsk{Pattern: "find", In: storage.Under("main/notes")})
		if err == nil || !storage.OnlySkipped(err) && hits != nil {
			t.Errorf("%q, %v: a folder that can't be listed read as one with nothing found", grepContractSlugs(hits), err)
		}
	})
}

// grepContractZero: the zero Scope, of any making: nil, nil, though the
// pattern is none.
func grepContractZero(t *testing.T, ctx context.Context, g storage.Grepper) {
	for name, in := range map[string]storage.Scope{"zero": {}, "Under()": storage.Under(), "In()": storage.In(), "zero.But": storage.Scope{}.But("main/a")} {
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
		`Under("_x")`:                     storage.Under("_x"),
		`Under("main/_x")`:                storage.Under("main/_x"),
		`In("main/notes/~x")`:             storage.In("main/notes/~x"),
		`In("main").But("main/_x/page")`:  storage.In("main").But("main/_x/page"),
		`Under("main/notes").But(deep)`:   storage.Under("main/notes").But("main/notes/deep"),
		`Whole().But("dev")`:              storage.Whole().But(place.SpaceFolder("dev")),
		`In("main").And(Under(n).But(d))`: storage.In("main").And(storage.Under("main/notes").But("main/notes/deep")),
	} {
		for _, pattern := range []string{"find", "("} {
			if hits, err := g.Grep(ctx, storage.GrepAsk{Pattern: pattern, In: in}); hits != nil || !errors.Is(err, storage.ErrBadScope) {
				t.Errorf("%s, %q: %q, %v; want ErrBadScope", name, pattern, grepContractSlugs(hits), err)
			}
		}
	}
}

// grepContractOrder: every page's matching lines, by slug in byte order
// ("main/a" before "main/a-b", "main/notes-x" before "main/notes/"), then line; the binary
// page and what is no page left out.
func grepContractOrder(t *testing.T, ctx context.Context, g storage.Grepper) {
	hits, err := g.Grep(ctx, storage.GrepAsk{Pattern: "find (me|you)", In: storage.Whole()})
	want := fmt.Sprint([]string{place.SpaceFolder("dev") + "/d:2:find me", "main/a:1:find me", "main/a-b:1:find me", "main/dev:1:find me in main", "main/index:2:find me",
		"main/notes-x/c:2:find me", "main/notes/a:1:find me", "main/notes/a:2:find you", alice + "/e:1:find me"})
	if got := fmt.Sprint(grepContractSlugs(hits)); err != nil || got != want {
		t.Errorf("%s, %v; want %s", got, err, want)
	}
}

// grepContractScope: the scope's pages only: In("") nothing (main's pages
// are in main/), a page left out of an In part not read, though a folder of
// its name is (an unseen main page "dev" and a seen space).
func grepContractScope(t *testing.T, ctx context.Context, g storage.Grepper) {
	dev := place.SpaceFolder("dev")
	for name, c := range map[string]struct {
		scope storage.Scope
		hits  []string
	}{
		`In("")`:                {storage.In(""), []string{}},
		`In("main")`:            {storage.In("main"), []string{"main/a:1:find me", "main/a-b:1:find me", "main/dev:1:find me in main", "main/index:2:find me"}},
		`In("main/notes")`:      {storage.In("main/notes"), []string{"main/notes/a:1:find me"}},
		`Under("main/notes")`:   {storage.Under("main/notes"), []string{"main/notes/a:1:find me"}},
		`Under("dev")`:          {storage.Under(dev), []string{dev + "/d:2:find me"}},
		`In("main").But(dev,a)`: {storage.In("main").But("main/dev", "main/a"), []string{"main/a-b:1:find me", "main/index:2:find me"}},
		`Under(dev).And(In("main").But(dev))`: {storage.Under(dev).And(storage.In("main").But("main/dev")),
			[]string{dev + "/d:2:find me", "main/a:1:find me", "main/a-b:1:find me", "main/index:2:find me"}},
	} {
		hits, err := g.Grep(ctx, storage.GrepAsk{Pattern: "find me", In: c.scope})
		if got := fmt.Sprint(grepContractSlugs(hits)); err != nil || got != fmt.Sprint(c.hits) {
			t.Errorf("%s: %s, %v; want %q", name, got, err, c.hits)
		}
	}
}

// grepContractDialect: what extended regexes, PCRE and RE2 read alike,
// each pattern with the hits it gives in dev and main/notes.
func grepContractDialect(t *testing.T, ctx context.Context, g storage.Grepper) {
	dev := place.SpaceFolder("dev")
	in := storage.Under(dev).And(storage.Under("main/notes"))
	for _, c := range []struct {
		pattern string
		fold    bool
		want    []string
	}{
		{"find me", false, []string{dev + "/d:2", "main/notes/a:1"}},
		{"find me", true, []string{dev + "/d:2", dev + "/d:4", "main/notes/a:1"}},
		{"FIND ME", false, []string{dev + "/d:4"}},
		{"^find me$", false, []string{dev + "/d:2", "main/notes/a:1"}},
		{"too$", false, []string{dev + "/d:4"}},
		{"^#", false, []string{dev + "/d:1"}},
		{"f.nd [a-m]e", false, []string{dev + "/d:2", "main/notes/a:1"}},
		{"find [^m]", false, []string{"main/notes/a:2"}},
		{"fi+nd", false, []string{dev + "/d:2", "main/notes/a:1", "main/notes/a:2", "main/notes/deep/b:1"}},
		{"fi{2}nd", false, []string{"main/notes/deep/b:1"}},
		{"fi?i?nd y", false, []string{"main/notes/a:2"}},
		{"(not|you)", false, []string{dev + "/d:3", "main/notes/a:2"}},
		{"x*y", false, []string{"main/notes/a:2"}},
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
