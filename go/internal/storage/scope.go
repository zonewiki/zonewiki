// Scope: the part of the wiki a question about many pages is about. The
// zero Scope is nothing, the whole wiki is Whole() and nothing else, and
// "" is never everything (check H1 of the storage design).

package storage

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"
)

// Scope: the part of the wiki a question is about. The zero Scope is
// nothing: a question about it sees nothing and asks the store nothing.
// Only Whole() is the whole wiki. A scope is a union of parts (And), each
// with the rels left out of it (But).
type Scope struct {
	parts []scopePart
	bad   string // why no store reads it (Under("")): ErrBadScope
}

// scopePart: one part of a scope: the whole wiki, a folder with everything
// below it, or a folder with only what lies directly in it; but: rels (a
// folder with all below it, or one page) left out of it.
type scopePart struct {
	kind   partKind
	folder string
	but    []string
}

type partKind int

const (
	partWhole partKind = iota + 1
	partUnder
	partIn
)

// Whole: every page, every file. Written at the few callers that mean it.
func Whole() Scope { return Scope{parts: []scopePart{{kind: partWhole}}} }

// Under: the folders, each with everything below it. No folders is the
// zero Scope; "" is refused (ErrBadScope from every method, and a panic in
// a test binary, where the mistake is to be seen at once): the whole wiki
// is Whole(), the top folder's own pages In("").
func Under(folders ...string) Scope { return under(testing.Testing(), folders) }

// under: Under, panicking on "" where panics.
func under(panics bool, folders []string) Scope {
	var s Scope
	for _, f := range folders {
		if f == "" {
			const why = `Under("") names no folder: the whole wiki is Whole(), the top's own pages In("")`
			if panics {
				panic(why)
			}
			return Scope{bad: why}
		}
		s.parts = append(s.parts, scopePart{kind: partUnder, folder: f})
	}
	return s
}

// In: what lies directly in each folder, nothing below it; In("") the
// pages at the top. No folders is the zero Scope.
func In(folders ...string) Scope {
	var s Scope
	for _, f := range folders {
		s.parts = append(s.parts, scopePart{kind: partIn, folder: f})
	}
	return s
}

// And: what s or t holds.
func (s Scope) And(t Scope) Scope {
	out := Scope{bad: s.bad}
	if out.bad == "" {
		out.bad = t.bad
	}
	out.parts = append(slices.Clone(s.parts), t.parts...)
	return out
}

// But: s without the rels (each a folder with everything below it, or one
// page by its slug). It only takes away: the zero Scope stays nothing.
func (s Scope) But(rels ...string) Scope {
	out := Scope{bad: s.bad, parts: make([]scopePart, len(s.parts))}
	for i, p := range s.parts {
		p.but = append(slices.Clone(p.but), rels...)
		out.parts[i] = p
	}
	return out
}

// Below: s as a store that holds the wiki's folder prefix (not "") reads
// it, its rels those below prefix, compared as written (for a folded
// question, s.Folded().Below(FoldRel(prefix))): a part at or above
// prefix is the store's whole, one below it is its folder there, one
// beside it is dropped, as is a part that leaves prefix out (it, or a
// folder above it, among its But); of a part's But, a rel below prefix
// is kept there, one beside it dropped. False where no part reaches the
// store, which is then asked nothing. A scope the wiki refuses (Valid
// for AnyFile: In("dev/"), "..") stays refused and reaches every store,
// which answers ErrBadScope: never cut into one a store takes.
func (s Scope) Below(prefix string) (Scope, bool) {
	if s.bad != "" {
		return Scope{bad: s.bad}, true
	}
	if err := s.Valid(NameRules{}, AnyFile); err != nil {
		return Scope{bad: "below " + prefix + ": " + err.Error()}, true
	}
	var out Scope
	for _, p := range s.parts {
		if q, ok := p.below(prefix); ok {
			out.parts = append(out.parts, q)
		}
	}
	return out, len(out.parts) > 0
}

// below: the part p as Below reads it in the store of prefix; false
// where it reaches nothing there.
func (p scopePart) below(prefix string) (scopePart, bool) {
	inner := func(rel string) string { return strings.TrimPrefix(rel, prefix+"/") }
	var q scopePart
	switch {
	case p.kind == partWhole, p.kind == partUnder && within(prefix, p.folder):
		q.kind = partWhole
	case p.kind == partUnder && within(p.folder, prefix):
		q = scopePart{kind: partUnder, folder: inner(p.folder)}
	case p.kind == partIn && p.folder == prefix:
		q = scopePart{kind: partIn}
	case p.kind == partIn && within(p.folder, prefix):
		q = scopePart{kind: partIn, folder: inner(p.folder)}
	default:
		return q, false
	}
	for _, b := range p.but {
		switch {
		case within(prefix, b):
			return q, false
		case within(b, prefix):
			q.but = append(q.but, inner(b))
		}
	}
	return q, true
}

// Empty: the scope holds nothing (the zero Scope, or one built from no
// folders); a refused one is not empty.
func (s Scope) Empty() bool { return len(s.parts) == 0 && s.bad == "" }

// ScopeKind: the kind of question a scope is checked for (Valid).
type ScopeKind int

const (
	// PagesOnly: a question about pages (the Pages methods): each folder
	// is one a page may lie in under the name rules (no "_" or "."
	// folder, a "~" only where the users' folders have it).
	PagesOnly ScopeKind = iota + 1
	// AnyFile: a question about any stored file (history, a file's
	// entries), which reaches _tasks and _assets too: each folder
	// only a clean rel (NameRules.CleanRel: nothing in .zone or .git, no "..", no
	// leading "/").
	AnyFile
)

// Valid: nil where a store may read the scope for a question of kind;
// else an error that is ErrBadScope: Under(""), a folder that kind's rule
// refuses, a rel left out that it refuses (for PagesOnly one that is
// neither a folder nor a page the rules accept), an unknown kind.
func (s Scope) Valid(rules NameRules, kind ScopeKind) error {
	if s.bad != "" {
		return fmt.Errorf("%w: %s", ErrBadScope, s.bad)
	}
	var folderOK, butOK func(string) bool
	switch kind {
	case PagesOnly:
		folderOK, butOK = rules.FolderOK, func(b string) bool { return rules.FolderOK(b) || rules.PageOK(b) }
	case AnyFile:
		folderOK, butOK = func(f string) bool { return f == "" || rules.CleanRel(f) }, rules.CleanRel
	default:
		return fmt.Errorf("%w: no kind of question", ErrBadScope)
	}
	for _, p := range s.parts {
		if p.kind != partWhole && !folderOK(p.folder) {
			return fmt.Errorf("%w: the folder %q", ErrBadScope, p.folder)
		}
		for _, b := range p.but {
			if b == "" || !butOK(b) {
				return fmt.Errorf("%w: left out: %q", ErrBadScope, b)
			}
		}
	}
	return nil
}

// Folded: s with each folder and each rel left out in ASCII lower case,
// for a question asked in any case (LogAsk.Fold): its Covers is asked of
// a rel in lower case (FoldRel).
func (s Scope) Folded() Scope {
	out := Scope{bad: s.bad, parts: make([]scopePart, len(s.parts))}
	for i, p := range s.parts {
		p.folder, p.but = FoldRel(p.folder), slices.Clone(p.but)
		for j := range p.but {
			p.but[j] = FoldRel(p.but[j])
		}
		out.parts[i] = p
	}
	return out
}

// FoldRel: rel in ASCII lower case, as Folded compares it.
func FoldRel(rel string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, rel)
}

// Enters: whether a walk goes into the folder dir (a rel; not "", the top
// is always entered): whether a part may hold something in it or below.
// False for a folder left out, which the walk then skips whole. A loop,
// not a closure: it is asked for every folder of a walk.
func (s Scope) Enters(dir string) bool {
	for _, p := range s.parts {
		if !leftOut(p.but, dir) && p.enters(dir) {
			return true
		}
	}
	return false
}

// enters: Enters for the part alone, what it leaves out aside.
func (p scopePart) enters(dir string) bool {
	switch p.kind {
	case partWhole:
		return true
	case partUnder:
		return within(dir, p.folder) || within(p.folder, dir)
	case partIn:
		return dir == p.folder || within(p.folder, dir)
	}
	return false
}

// Covers: whether rel (a page's slug, a file's rel) is in the scope. A
// loop, not a closure: it is asked for every page of a walk.
func (s Scope) Covers(rel string) bool {
	for _, p := range s.parts {
		if !leftOut(p.but, rel) && p.covers(rel) {
			return true
		}
	}
	return false
}

// covers: Covers for the part alone, what it leaves out aside.
func (p scopePart) covers(rel string) bool {
	switch p.kind {
	case partWhole:
		return true
	case partUnder:
		return strings.HasPrefix(rel, p.folder+"/")
	case partIn:
		dir := path.Dir(rel)
		return dir == p.folder || dir == "." && p.folder == ""
	}
	return false
}

// Prefixes: the prefixes of the rels a store reads by range for s (a
// database's key range): every rel s covers begins with one, "" for a part
// that is the whole wiki or the top folder's own pages; none for the zero
// Scope; none of them begins with another, so no rel is read twice. What
// a range holds beyond s (what But leaves out, what lies below an In's
// folder) the store drops by Covers.
func (s Scope) Prefixes() []string {
	var out []string
	for _, p := range s.parts {
		pre := ""
		if p.kind != partWhole && p.folder != "" {
			pre = p.folder + "/"
		}
		out = append(out, pre)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	kept := out[:0]
	for _, pre := range out {
		if len(kept) == 0 || !strings.HasPrefix(pre, kept[len(kept)-1]) {
			kept = append(kept, pre)
		}
	}
	return kept
}

// ScopeFolder: a folder a part of a Scope lies in, whether the part
// takes all below it (Deep) or only what lies directly in it, and the
// rels the part leaves out (But: its Scope's But).
type ScopeFolder struct {
	Folder string
	Deep   bool
	But    []string
}

// Folders: the folder of each part of s, for a store that picks by folder
// where a range of rels would read too much (git's pathspecs): Whole()'s
// is "" deep, In("")'s "" not deep. Each with what the part leaves out,
// for a store that must not read it at all (git grep's excludes: a hit
// dropped after git ran is too late); a store that may read it drops it
// by Covers.
func (s Scope) Folders() []ScopeFolder {
	out := make([]ScopeFolder, 0, len(s.parts))
	for _, p := range s.parts {
		out = append(out, ScopeFolder{Folder: p.folder, Deep: p.kind != partIn, But: slices.Clone(p.but)})
	}
	return out
}

// within: rel is folder or lies below it.
func within(rel, folder string) bool { return rel == folder || strings.HasPrefix(rel, folder+"/") }

// leftOut: rel is one of but or lies below one.
func leftOut(but []string, rel string) bool {
	for _, b := range but {
		if within(rel, b) {
			return true
		}
	}
	return false
}
