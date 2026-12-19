package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"syscall"
	"testing"
)

// rules: every clean name but those with "x" folders, for the scope's own
// tests (the real rules are storagetest.Rules).
var rules = NameRules{Page: func(slug string) bool { return !strings.HasPrefix(slug, "_") }}

// The zero Scope and one of no folders hold nothing; Under("") is refused,
// never the whole wiki; only Whole() covers everything.
func TestTheZeroScopeHoldsNothing(t *testing.T) {
	t.Parallel()
	for name, s := range map[string]Scope{"zero": {}, "Under()": Under(), "In()": In(), "zero.But": Scope{}.But("a")} {
		if !s.Empty() || s.Covers("a") || s.Covers("a/b") || s.Enters("a") || s.Valid(rules, PagesOnly) != nil {
			t.Errorf("%s: empty %v, covers %v, enters %v, valid %v", name, s.Empty(), s.Covers("a"), s.Enters("a"), s.Valid(rules, PagesOnly))
		}
	}
	bad := under(false, []string{""})
	if bad.Empty() || !errors.Is(bad.Valid(rules, PagesOnly), ErrBadScope) || bad.Covers("a") || bad.Enters("a") {
		t.Errorf(`Under(""): empty %v, valid %v`, bad.Empty(), bad.Valid(rules, PagesOnly))
	}
	if !errors.Is(Whole().And(bad).Valid(rules, PagesOnly), ErrBadScope) || !errors.Is(bad.But("a").Valid(rules, PagesOnly), ErrBadScope) {
		t.Error(`Under("") joined to another scope is read`)
	}
	if !Whole().Covers("a") || !Whole().Covers("a/b/c") || !Whole().Enters("a/b") {
		t.Error("Whole() leaves something out")
	}
}

// Under("") panics in a test, where the mistake is to be seen at once;
// outside one it is the refused scope (TestTheZeroScopeHoldsNothing).
func TestUnderNothingPanicsInATest(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]func(){`Under("")`: func() { Under("") }, `Under("a", "")`: func() { Under("a", "") }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic in a test", name)
				}
			}()
			f()
		}()
	}
}

// What each kind of scope covers and walks into.
func TestAScopeCoversItsFoldersOnly(t *testing.T) {
	t.Parallel()
	cases := []struct {
		s              Scope
		covers, misses []string
		enters, skips  []string
	}{
		{Under("a"), []string{"a/x", "a/b/x"}, []string{"a", "ab/x", "x"}, []string{"a", "a/b"}, []string{"ab", "b"}},
		{Under("a/b"), []string{"a/b/x"}, []string{"a/x", "a/bc/x"}, []string{"a", "a/b", "a/b/c"}, []string{"a/c", "b"}},
		{In(""), []string{"x"}, []string{"a/x"}, nil, []string{"a"}},
		{In("a"), []string{"a/x"}, []string{"x", "a/b/x"}, []string{"a"}, []string{"a/b", "b"}},
		{Whole().But("spaces"), []string{"x", "a/x"}, []string{"spaces", "spaces/x", "spaces/a/x"}, []string{"a"}, []string{"spaces", "spaces/a"}},
		{In("").But("x"), []string{"y"}, []string{"x", "a/y"}, nil, []string{"a"}},
		{Under("a").And(In("")), []string{"a/x", "x"}, []string{"b/x"}, []string{"a"}, []string{"b"}},
		{Under("a").But("a/b").And(Under("a/b/c")), []string{"a/x", "a/b/c/x"}, []string{"a/b/x"}, []string{"a/b", "a/b/c"}, []string{"a/b/d"}},
	}
	for i, c := range cases {
		for _, rel := range c.covers {
			if !c.s.Covers(rel) {
				t.Errorf("%d: %s not covered", i, rel)
			}
		}
		for _, rel := range c.misses {
			if c.s.Covers(rel) {
				t.Errorf("%d: %s covered", i, rel)
			}
		}
		for _, dir := range c.enters {
			if !c.s.Enters(dir) {
				t.Errorf("%d: %s not entered", i, dir)
			}
		}
		for _, dir := range c.skips {
			if c.s.Enters(dir) {
				t.Errorf("%d: %s entered", i, dir)
			}
		}
	}
}

// A scope's folders and what it leaves out pass the name rules and the
// clean-path rule; anything else is ErrBadScope.
func TestAScopeNamesOnlyWhatTheRulesAccept(t *testing.T) {
	t.Parallel()
	for _, s := range []Scope{Under("_x"), Under("a/../b"), Under(".zone"), Under(".git"), Under("/a"), Under(`a\b`), In("a//b"), Whole().But(""), Whole().But("_x"), Whole().But("..")} {
		if err := s.Valid(rules, PagesOnly); !errors.Is(err, ErrBadScope) {
			t.Errorf("%+v: %v", s, err)
		}
	}
	for _, s := range []Scope{Whole(), In(""), Under("a/b"), Whole().But("a", "a/b")} {
		if err := s.Valid(rules, PagesOnly); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	if (NameRules{}).PageOK("a") || (NameRules{}).FolderOK("a") {
		t.Error("no rules accept a name")
	}
}

// A clean rel and what is not one.
func TestCleanRelRefusesWhatLeavesTheWiki(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{"", "/a", "a/", "a//b", "./a", "a/.", "..", "a/../b", `a\b`, ".zone", ".zone/config", ".git/HEAD",
		".GIT", ".Zone/config", "a/.zone", "notes/.git", "notes/.Git/HEAD", "lost+found", "LOST+FOUND/y", "System Volume Information", "$Recycle.Bin/x",
		// what Windows or macOS reads as .git or .zone: a trailing dot or
		// space, an 8.3 short name, a code point a file system ignores
		".git.", ".git ", "a/.git. . ", ".zone./config", "GIT~1", "a/git~2/HEAD", "ZONE~1", "Zone~12", ".g\u200cit", ".git\ufeff",
		"a/.\u200dzone", ".GI\u034fT", ".git\U000e0001", "lost+found."} {
		if CleanRel(rel) {
			t.Errorf("%q is clean", rel)
		}
	}
	for _, rel := range []string{"a", "a/b", ".zonex", "a/.gitx", "~", "lost+foundx", "git", "x/lost+found", "x/LOST+FOUND/y", "d/$Recycle.Bin",
		"git~", "GIT~X", "GIT~1x", "a.b.", "notes ", "g\u200cit"} {
		if !CleanRel(rel) {
			t.Errorf("%q is not clean", rel)
		}
	}
}

// A store below the wiki's top (Below, or BelowTop) takes a file system's
// own folder as its first part, which the top's rule refuses; the rest of
// CleanRel holds for it too.
func TestCleanRelBelowTheTopTakesFsFolders(t *testing.T) {
	t.Parallel()
	all := func(string) bool { return true }
	top := NameRules{Page: all, File: all}
	below := top.Below("dev")
	if !below.BelowTop || top.BelowTop || top.Below("").BelowTop {
		t.Errorf("BelowTop: below %v, top %v, Below(\"\") %v", below.BelowTop, top.BelowTop, top.Below("").BelowTop)
	}
	for _, rel := range []string{"lost+found", "LOST+FOUND/y", "System Volume Information/a", "$Recycle.Bin/x", "lost+found."} {
		if top.CleanRel(rel) || top.FileOK(rel) || CleanRel(rel) {
			t.Errorf("%q is clean at the top", rel)
		}
		if !below.CleanRel(rel) || !below.FileOK(rel) || !below.PageOK(rel) {
			t.Errorf("%q is not clean below the top", rel)
		}
		if err := Under(rel).Valid(below, AnyFile); err != nil {
			t.Errorf("Under(%q) below the top: %v", rel, err)
		}
		if err := Under(rel).Valid(top, AnyFile); err == nil {
			t.Errorf("Under(%q) at the top: valid", rel)
		}
	}
	for _, rel := range []string{"", "..", "a/../b", ".git/HEAD", "a/.zone", "GIT~1", "lost+found/.git/x"} {
		if below.CleanRel(rel) {
			t.Errorf("%q is clean below the top", rel)
		}
	}
}

// A stamp written down reads back as itself; nothing else reads as one.
func TestAStampReadsBackAsWritten(t *testing.T) {
	t.Parallel()
	for _, s := range []Stamp{MakeStamp(1, 2, 3), MakeStamp(-1, 0, 1<<62)} {
		got, err := ParseStamp(s.String())
		if err != nil || got != s || got.IsZero() {
			t.Errorf("%v: %v, %v", s, got, err)
		}
	}
	for _, text := range []string{"", "s1.1.2", "s2.1.2.3", "s1.1.2.3x", "s1.01.2.3"} {
		if s, err := ParseStamp(text); err == nil || !s.IsZero() {
			t.Errorf("%q read as %v", text, s)
		}
	}
}

// pagesStub: a Pages whose Stat answers err.
type pagesStub struct {
	Pages
	err error
}

func (p pagesStub) Stat(context.Context, string) (PageInfo, error) { return PageInfo{}, p.err }

// Exists keeps "not there" apart from "could not say".
func TestExistsKeepsAFailedStat(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err   error
		there bool
		fails bool
	}{{nil, true, false}, {ErrNotExist, false, false}, {fmt.Errorf("x: %w", ErrNotExist), false, false}, {errors.New("disk"), false, true}} {
		there, err := Exists(context.Background(), pagesStub{err: c.err}, "a")
		if there != c.there || (err != nil) != c.fails {
			t.Errorf("%v: %v, %v", c.err, there, err)
		}
	}
}

// NoPageFile: a folder in a page's place, a name too long, a file on the
// way are no page's file, wrapped or not; "not there" and any other
// failure are not.
func TestNoPageFileNamesThePathsNoPageCanBe(t *testing.T) {
	t.Parallel()
	for _, err := range []error{syscall.EISDIR, syscall.ENAMETOOLONG, syscall.ENOTDIR, &fs.PathError{Op: "open", Path: "a", Err: syscall.EISDIR}, fmt.Errorf("x: %w", syscall.ENOTDIR)} {
		if !NoPageFile(err) {
			t.Errorf("%v: not counted as no page's file", err)
		}
	}
	for _, err := range []error{nil, ErrNotExist, syscall.EACCES, errors.New("disk")} {
		if NoPageFile(err) {
			t.Errorf("%v: counted as no page's file", err)
		}
	}
}

// A scope for any stored file reaches _tasks and _assets, which one for
// pages refuses; both refuse what leaves the wiki or lies in .zone or
// .git; no kind is no check.
func TestAScopeForAnyFileReachesZonewikisFolders(t *testing.T) {
	t.Parallel()
	for _, s := range []Scope{Under("_tasks"), Under("_assets"), Under("notes/_assets"), In("_tasks/lists"), Whole().But("_tasks"), In("")} {
		if err := s.Valid(rules, AnyFile); err != nil {
			t.Errorf("AnyFile %+v: %v", s, err)
		}
	}
	for _, s := range []Scope{Under("_tasks"), Under("_assets"), Whole().But("_tasks")} {
		if err := s.Valid(rules, PagesOnly); !errors.Is(err, ErrBadScope) {
			t.Errorf("PagesOnly %+v: %v", s, err)
		}
	}
	for _, s := range []Scope{Under(".zone"), Under(".git"), Under(".git/objects"), In(".zone"), Under(".."), Under("a/../b"), Under("/a"), Under(`a\b`),
		Under(".GIT"), Under(".Zone"), Under("notes/.git"), Under("lost+found"), Whole().But(".zone"), Whole().But(".git"), Whole().But(""), under(false, []string{""})} {
		for _, kind := range []ScopeKind{PagesOnly, AnyFile} {
			if err := s.Valid(rules, kind); !errors.Is(err, ErrBadScope) {
				t.Errorf("kind %d %+v: %v", kind, s, err)
			}
		}
	}
	if err := Whole().Valid(rules, 0); !errors.Is(err, ErrBadScope) {
		t.Errorf("no kind: %v", err)
	}
}

// A scope's prefixes cover every rel it covers, each once, none for the
// zero Scope.
func TestAScopesPrefixesCoverItOnce(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		s    Scope
		want string
	}{
		"zero":            {Scope{}, ""},
		"Whole":           {Whole().But("spaces"), `""`},
		`In("")`:          {In(""), `""`},
		"Under, In":       {Under("notes", "notes-x").And(In("a/b")), `"a/b/" "notes-x/" "notes/"`},
		"nested":          {Under("a/b", "a").And(Under("a/b/c")), `"a/"`},
		"top and folders": {Under("a").And(In("")), `""`},
		"twice":           {Under("a").And(In("a")), `"a/"`},
	}
	for name, c := range cases {
		got := Scope.Prefixes(c.s)
		if s := strings.Trim(fmt.Sprintf("%q", got), "[]"); s != c.want {
			t.Errorf("%s: %s, want %s", name, s, c.want)
		}
	}
}

// Folders names each part's folder and whether it takes all below it:
// Whole() "" deep, In("") "" flat, Under deep, In flat; But unsaid.
func TestScopeFoldersSayEachPartsDepth(t *testing.T) {
	got := Whole().And(In("")).And(Under("a").But("a/b")).And(In("c")).Folders()
	want := []ScopeFolder{{"", true, nil}, {"", false, nil}, {"a", true, []string{"a/b"}}, {"c", false, nil}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("Folders: %v, want %v", got, want)
	}
	if got := (Scope{}).Folders(); len(got) != 0 {
		t.Errorf("the zero Scope's Folders: %v", got)
	}
}
