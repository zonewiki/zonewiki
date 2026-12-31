// A store seen with other names: every rel, slug and scope translated
// on its way in and every one handed out translated back.

package router

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"strconv"
	"strings"
	"zonewiki/internal/storage"
)

// Names: how the names a store keeps differ from those it is seen with:
// the store's rel of a rel it is asked of, the rel it is seen with of
// one it hands out, and its part of a scope. Below's are the wiki's
// rels and those below a folder; routertest's above the reverse.
type Names struct {
	// Prefix: named before the error of every call ("" none), the
	// error wrapped, so errors.Is and errors.As still hold.
	Prefix string
	// Inner: the store's rel of rel, a file or a page; false where rel
	// isn't one of the store's (a read answers ErrNotExist, a landing
	// ErrBadName, a history nothing), the folder the store holds too:
	// as a file it is none of the store's, never the store's whole.
	Inner func(rel string) (string, bool)
	// Folder: the store's folder of folder, the one it holds its ""
	// (Folders, Files().List); false where folder isn't the store's.
	Folder func(folder string) (string, bool)
	// Rel: the rel the store's rel is seen with; "" the folder it holds.
	Rel func(inner string) string
	// Scope: the store's part of in, folded as Scope.Folded where the
	// question compares in any case; false where in reaches nothing of
	// the store, which is then asked nothing.
	Scope func(in storage.Scope, folded bool) (storage.Scope, bool)
}

// Renamed: st seen with n's names. It is a storage.Store and a
// storage.Grepper (st's grep, or storage.GrepTexts where st has none);
// what st holds beside them (Upkeep, Remote) it doesn't hand on, nor
// a store's test hooks (storagetest's): they name st's own rels, which
// n would have to translate for tests alone; routertest.Through, whose
// round trip ends in st's rels, hands them on as they are. The texts it leaves as
// they are: Diff's (its headers name st's rels), a Skipped entry's but
// for a quoted rel it starts with (as gitstore's Files().Entries
// writes them; the others are free words), and the words of st's
// errors.
func Renamed(st storage.Store, n Names) storage.Store { return &renamed{st: st, n: n} }

// renamed: Renamed's store.
type renamed struct {
	st storage.Store
	n  Names
}

// Hooks: h as a store with n's names calls it: the Landing and the
// Landed it is handed seen with the names a Renamed of n hands out.
func (n Names) Hooks(h storage.Hooks) storage.Hooks {
	out := storage.Hooks{}
	if h.Landed != nil {
		out.Landed = func(l storage.Landing, d storage.Landed) { h.Landed(n.landingOut(l), n.landed(d)) }
	}
	if h.Step != nil {
		out.Step = func(s storage.Step, l storage.Landing) error { return h.Step(s, n.landingOut(l)) }
	}
	return out
}

// err: err of a call to the store, a Skipped's lists (alone or joined)
// and a MarkedError's file seen with n's names, Prefix before it.
func (n Names) err(err error) error {
	if err == nil {
		return nil
	}
	err = n.skipped(err)
	if marked := (*storage.MarkedError)(nil); errors.As(err, &marked) {
		err = &storage.MarkedError{Rel: n.Rel(marked.Rel), Untracked: marked.Untracked}
	}
	if n.Prefix == "" {
		return err
	}
	return &prefixed{n.Prefix, err}
}

// prefixed: a store's error, the folder it holds named before it.
type prefixed struct {
	prefix string
	err    error
}

// Error: the store's error after its prefix, so a log line says which store answered.
func (e *prefixed) Error() string { return e.prefix + ": " + e.err.Error() }

// Unwrap: the store's own error, so errors.Is and errors.As still find it.
func (e *prefixed) Unwrap() error { return e.err }

// skipped: err with each Skipped in it, alone, joined, prefixed or
// wrapped once, seen with n's names; err itself where it holds none.
func (n Names) skipped(err error) error {
	switch e := err.(type) {
	case *prefixed:
		return &prefixed{e.prefix, n.skipped(e.err)}
	case *storage.Skipped:
		return &storage.Skipped{Entries: n.entries(e.Entries), Folders: n.rels(e.Folders), Pages: n.rels(e.Pages), Unread: n.rels(e.Unread), Files: n.rels(e.Files)}
	case interface{ Unwrap() []error }:
		var s *storage.Skipped
		if !errors.As(err, &s) {
			return err // nothing to translate: its type and words kept
		}
		var errs []error
		for _, one := range e.Unwrap() {
			errs = append(errs, n.skipped(one))
		}
		return errors.Join(errs...)
	case interface{ Unwrap() error }:
		return n.rewrapped(err, e.Unwrap())
	}
	return err
}

// rewrapped: err, a wrapper of inner, around inner seen with n's names,
// its words kept where they name inner's; err itself where inner holds
// no Skipped.
func (n Names) rewrapped(err, inner error) error {
	var s *storage.Skipped
	if !errors.As(inner, &s) {
		return err
	}
	out := n.skipped(inner)
	before, after, ok := strings.Cut(err.Error(), inner.Error())
	if !ok {
		return fmt.Errorf("%s: %w", err.Error(), out)
	}
	return fmt.Errorf("%s%w%s", before, out, after)
}

// entries: a Skipped's entries, the quoted rel one starts with seen with
// n's names; an entry without one as it is.
func (n Names) entries(inner []string) []string {
	if inner == nil {
		return nil
	}
	out := make([]string, len(inner))
	for i, entry := range inner {
		out[i] = entry
		if q, err := strconv.QuotedPrefix(entry); err == nil {
			if rel, err := strconv.Unquote(q); err == nil {
				out[i] = strconv.Quote(n.Rel(rel)) + entry[len(q):]
			}
		}
	}
	return out
}

// rels: the store's rels seen with n's names; nil stays nil.
func (n Names) rels(inner []string) []string {
	if inner == nil {
		return nil
	}
	out := make([]string, len(inner))
	for i, rel := range inner {
		out[i] = n.Rel(rel)
	}
	return out
}

// landingIn: l in the store's names; false where a rel of it isn't the
// store's.
func (n Names) landingIn(l storage.Landing) (storage.Landing, bool) { return n.landing(l, n.Inner) }

// landingOut: l, a Landing in the store's names, seen with n's.
func (n Names) landingOut(l storage.Landing) storage.Landing {
	out, _ := n.landing(l, func(rel string) (string, bool) { return n.Rel(rel), true })
	return out
}

// landing: l with every rel given by name; false where name refuses
// one. A From of "" stays "".
func (n Names) landing(l storage.Landing, name func(string) (string, bool)) (storage.Landing, bool) {
	ok := true
	one := func(rel string) string {
		got, good := name(rel)
		ok = ok && good
		return got
	}
	l.Writes = mapped(l.Writes, func(w storage.Write) storage.Write {
		w.Rel = one(w.Rel)
		if w.From != "" {
			w.From = one(w.From)
		}
		return w
	})
	l.Expect = mapped(l.Expect, func(e storage.Expect) storage.Expect { e.Rel = one(e.Rel); return e })
	l.Also = mapped(l.Also, one)
	return l, ok
}

// landed: d, the store's, seen with n's names.
func (n Names) landed(d storage.Landed) storage.Landed {
	d.Changed, d.Written = n.rels(d.Changed), n.rels(d.Written)
	if d.At != nil {
		at := make(map[string]storage.Stamp, len(d.At))
		for rel, s := range maps.All(d.At) {
			at[n.Rel(rel)] = s
		}
		d.At = at
	}
	d.Failed = mapped(d.Failed, func(w storage.WriteErr) storage.WriteErr { w.Rel = n.Rel(w.Rel); return w })
	return d
}

// change: c, the store's, seen with n's names (a From of "" stays "").
func (n Names) change(c storage.Change) storage.Change {
	c.Files = mapped(c.Files, func(f storage.FileChange) storage.FileChange {
		f.Rel = n.Rel(f.Rel)
		if f.From != "" {
			f.From = n.Rel(f.From)
		}
		return f
	})
	return c
}

// mapped: each of s through f, in a new slice; nil stays nil.
func mapped[T any](s []T, f func(T) T) []T {
	if s == nil {
		return nil
	}
	out := make([]T, len(s))
	for i, v := range s {
		out[i] = f(v)
	}
	return out
}

// picks: the store's Rel and In of a question that names one file (rel)
// or a scope (in, with rel ""); false where it reaches nothing of the
// store. A file's question keeps the store's part of in, or the zero
// Scope.
func (n Names) picks(rel string, in storage.Scope, folded bool) (string, storage.Scope, bool) {
	sc, reached := n.Scope(in, folded)
	if rel == "" {
		return "", sc, reached
	}
	inner, ok := n.Inner(rel)
	if !reached {
		sc = storage.Scope{}
	}
	return inner, sc, ok
}

// notThere: a read of a rel that isn't the store's.
func (r *renamed) notThere() error { return r.n.err(storage.ErrNotExist) }

// Read: the page's text from the store; a slug outside the store is not there (storage.ErrNotExist).
func (r *renamed) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	inner, ok := r.n.Inner(slug)
	if !ok {
		return "", storage.Stamp{}, r.notThere()
	}
	text, at, err := r.st.Read(ctx, inner)
	return text, at, r.n.err(err)
}

// Stat: the page's facts, its name the wiki's; a slug outside the store is not there.
func (r *renamed) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	inner, ok := r.n.Inner(slug)
	if !ok {
		return storage.PageInfo{}, r.notThere()
	}
	p, err := r.st.Stat(ctx, inner)
	if err != nil {
		return storage.PageInfo{}, r.n.err(err)
	}
	p.Slug = r.n.Rel(p.Slug)
	return p, nil
}

// Names: the store's page names within in, as the wiki names them; a scope that doesn't reach the store sees none.
func (r *renamed) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	sc, ok := r.n.Scope(in, false)
	if !ok {
		return nil
	}
	return r.n.err(r.st.Names(ctx, sc, func(slug string) bool { return see(r.n.Rel(slug)) }))
}

// List: the store's pages within in, their names the wiki's; a scope that doesn't reach the store sees none.
func (r *renamed) List(ctx context.Context, in storage.Scope, see func(storage.PageInfo) bool) error {
	sc, ok := r.n.Scope(in, false)
	if !ok {
		return nil
	}
	return r.n.err(r.st.List(ctx, sc, func(p storage.PageInfo) bool { p.Slug = r.n.Rel(p.Slug); return see(p) }))
}

// Texts: the store's pages and their texts within in, their names the wiki's; a scope that doesn't reach the store sees none.
func (r *renamed) Texts(ctx context.Context, in storage.Scope, see func(storage.PageInfo, string) bool) error {
	sc, ok := r.n.Scope(in, false)
	if !ok {
		return nil
	}
	return r.n.err(r.st.Texts(ctx, sc, func(p storage.PageInfo, text string) bool { p.Slug = r.n.Rel(p.Slug); return see(p, text) }))
}

// Folders: under's folders in the store; none where under isn't the
// store's (a folder above the store's is the router's to answer).
func (r *renamed) Folders(ctx context.Context, under string) ([]string, error) {
	inner, ok := r.n.Folder(under)
	if !ok {
		return nil, nil
	}
	got, err := r.st.Folders(ctx, inner)
	return r.n.rels(got), r.n.err(err)
}

// Land: lands l in the store, its names the store's; a name outside the store refuses the whole landing (storage.ErrBadName).
func (r *renamed) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	inner, ok := r.n.landingIn(l)
	if !ok {
		return storage.Landed{}, r.n.err(storage.ErrBadName)
	}
	d, err := r.st.Land(ctx, inner)
	return r.n.landed(d), r.n.err(err)
}

// Size: the store's size; the names don't change it.
func (r *renamed) Size(ctx context.Context) (int64, error) {
	n, err := r.st.Size(ctx)
	return n, r.n.err(err)
}

// Taken: ErrBadName for a rel that isn't the store's, never "free".
func (r *renamed) Taken(ctx context.Context, rel string) (bool, error) {
	inner, ok := r.n.Inner(rel)
	if !ok {
		return false, r.n.err(storage.ErrBadName)
	}
	taken, err := r.st.Taken(ctx, inner)
	return taken, r.n.err(err)
}

// Grep: the store's hits for ask, their names the wiki's: the store's own grep where it has one, else storage.GrepTexts over its texts.
func (r *renamed) Grep(ctx context.Context, ask storage.GrepAsk) ([]storage.GrepHit, error) {
	g, ok := storage.GrepperOf(r.st)
	if !ok {
		return storage.GrepTexts(ctx, r, ask)
	}
	sc, reached := r.n.Scope(ask.In, false)
	if !reached {
		return nil, nil
	}
	ask.In = sc
	hits, err := g.Grep(ctx, ask)
	return mapped(hits, func(h storage.GrepHit) storage.GrepHit { h.Slug = r.n.Rel(h.Slug); return h }), r.n.err(err)
}

// Head: the store's newest version, as the store writes it.
func (r *renamed) Head(ctx context.Context) (storage.Version, error) {
	v, err := r.st.Head(ctx)
	return v, r.n.err(err)
}

// Stamp: the store's stamp, as the store gives it.
func (r *renamed) Stamp(ctx context.Context) (storage.Stamp, error) {
	s, err := r.st.Stamp(ctx)
	return s, r.n.err(err)
}

// Log: the store's changes for ask, their names the wiki's; a path or scope outside the store has none.
func (r *renamed) Log(ctx context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	rel, in, ok := r.n.picks(ask.Rel, ask.In, ask.Fold)
	if !ok {
		return nil
	}
	ask.Rel, ask.In = rel, in
	return r.n.err(r.st.Log(ctx, ask, func(c storage.Change) bool { return see(r.n.change(c)) }))
}

// Change: one change of the store, its names the wiki's.
func (r *renamed) Change(ctx context.Context, v storage.Version) (storage.Change, error) {
	c, err := r.st.Change(ctx, v)
	return r.n.change(c), r.n.err(err)
}

// Changes: the store's changes of ids, their names the wiki's.
func (r *renamed) Changes(ctx context.Context, ids []storage.Version, ask storage.ChangesAsk, see func(storage.Change) bool) error {
	return r.n.err(r.st.Changes(ctx, ids, ask, func(c storage.Change) bool { return see(r.n.change(c)) }))
}

// TextAt: a file's text at v; a name outside the store is not there.
func (r *renamed) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	inner, ok := r.n.Inner(rel)
	if !ok {
		return "", r.notThere()
	}
	text, err := r.st.TextAt(ctx, v, inner)
	return text, r.n.err(err)
}

// TextsAt: the texts of files at their versions, each handed on at its
// place in ask; a name outside the store is not there, in its turn.
func (r *renamed) TextsAt(ctx context.Context, ask []storage.At, see func(i int, text string, err error) bool) error {
	var inner []storage.At
	var places []int // of each of inner, in ask
	for i, a := range ask {
		if rel, ok := r.n.Inner(a.Rel); ok {
			inner, places = append(inner, storage.At{Version: a.Version, Rel: rel}), append(places, i)
		}
	}
	next, more := 0, true
	outside := func(upto int) {
		for ; more && next < upto; next++ {
			more = see(next, "", r.notThere())
		}
	}
	err := r.st.TextsAt(ctx, inner, func(i int, text string, err error) bool {
		if outside(places[i]); more {
			next, more = places[i]+1, see(places[i], text, r.n.err(err))
		}
		return more
	})
	if err != nil {
		return r.n.err(err)
	}
	outside(len(ask))
	return nil
}

// OpenAt: a file at v to read; a name outside the store is not there.
func (r *renamed) OpenAt(ctx context.Context, v storage.Version, rel string) (io.ReadCloser, error) {
	inner, ok := r.n.Inner(rel)
	if !ok {
		return nil, r.notThere()
	}
	rc, err := r.st.OpenAt(ctx, v, inner)
	return rc, r.n.err(err)
}

// CopyAt: copies a file at v to w; a name outside the store is not there.
func (r *renamed) CopyAt(ctx context.Context, v storage.Version, rel string, w io.Writer) error {
	inner, ok := r.n.Inner(rel)
	if !ok {
		return r.notThere()
	}
	return r.n.err(r.st.CopyAt(ctx, v, inner, w))
}

// SizeAt: a file's size at v; a name outside the store is not there.
func (r *renamed) SizeAt(ctx context.Context, v storage.Version, rel string) (int64, error) {
	inner, ok := r.n.Inner(rel)
	if !ok {
		return 0, r.notThere()
	}
	n, err := r.st.SizeAt(ctx, v, inner)
	return n, r.n.err(err)
}

// SameAt: whether a file at v is as it is now; a name outside the store is not there.
func (r *renamed) SameAt(ctx context.Context, v storage.Version, rel string) (bool, error) {
	inner, ok := r.n.Inner(rel)
	if !ok {
		return false, r.notThere()
	}
	same, err := r.st.SameAt(ctx, v, inner)
	return same, r.n.err(err)
}

// Diff: its text as the store wrote it (headers of its own rels).
func (r *renamed) Diff(ctx context.Context, ask storage.DiffAsk) (string, error) {
	from, ok := r.n.Inner(ask.FromRel)
	to, toOK := ask.ToRel, true
	if to != "" {
		to, toOK = r.n.Inner(to)
	}
	if !ok || !toOK {
		return "", r.notThere()
	}
	ask.FromRel, ask.ToRel = from, to
	d, err := r.st.Diff(ctx, ask)
	return d, r.n.err(err)
}

// Deleted: the store's removed files for ask, their names the wiki's; a scope that doesn't reach the store sees none.
func (r *renamed) Deleted(ctx context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	rel, in, ok := r.n.picks(ask.Rel, ask.In, false)
	if !ok {
		return nil
	}
	ask.Rel, ask.In = rel, in
	return r.n.err(r.st.Deleted(ctx, ask, func(m storage.Removal) bool {
		m.Rel = r.n.Rel(m.Rel)
		if m.To != "" {
			m.To = r.n.Rel(m.To)
		}
		return see(m)
	}))
}

// Unversioned: the store's files changed outside a landing, their names the wiki's; a scope that doesn't reach the store has none.
func (r *renamed) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	rel, in, ok := r.n.picks(ask.Rel, ask.In, false)
	if !ok {
		return nil, nil
	}
	ask.Rel, ask.In = rel, in
	un, err := r.st.Unversioned(ctx, ask)
	return mapped(un, func(u storage.Unversioned) storage.Unversioned { u.Rel = r.n.Rel(u.Rel); return u }), r.n.err(err)
}

// VersionForm: whether v is written as the store writes a version.
func (r *renamed) VersionForm(v string) bool { return r.st.VersionForm(v) }

// Files: the store's files, their names the wiki's.
func (r *renamed) Files() storage.Files { return renamedFiles{r} }

// renamedFiles: a renamed store's files.
type renamedFiles struct{ r *renamed }

// Open: a file to read; a name outside the store is not there.
func (f renamedFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	inner, ok := f.r.n.Inner(rel)
	if !ok {
		return nil, f.r.notThere()
	}
	file, err := f.r.st.Files().Open(ctx, inner)
	if err != nil {
		return nil, f.r.n.err(err)
	}
	return renamedFile{file, f.r.n}, nil
}

// Stat: a file's facts, its name the wiki's; a name outside the store is not there.
func (f renamedFiles) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	inner, ok := f.r.n.Inner(rel)
	if !ok {
		return storage.FileInfo{}, f.r.notThere()
	}
	fi, err := f.r.st.Files().Stat(ctx, inner)
	if err != nil {
		return storage.FileInfo{}, f.r.n.err(err)
	}
	fi.Rel = f.r.n.Rel(fi.Rel)
	return fi, nil
}

// List: none where folder isn't the store's.
func (f renamedFiles) List(ctx context.Context, folder string) ([]storage.FileInfo, error) {
	inner, ok := f.r.n.Folder(folder)
	if !ok {
		return nil, nil
	}
	got, err := f.r.st.Files().List(ctx, inner)
	return mapped(got, func(fi storage.FileInfo) storage.FileInfo { fi.Rel = f.r.n.Rel(fi.Rel); return fi }), f.r.n.err(err)
}

// Entries: the store's files and folders within in, their names the wiki's; a scope that doesn't reach the store sees none.
func (f renamedFiles) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	sc, ok := f.r.n.Scope(in, false)
	if !ok {
		return nil
	}
	return f.r.n.err(f.r.st.Files().Entries(ctx, sc, func(e storage.Entry) bool { e.Rel = f.r.n.Rel(e.Rel); return see(e) }))
}

// renamedFile: a file of a renamed store, its Info seen with its names;
// its reads' errors as they are (io.EOF among them).
type renamedFile struct {
	storage.File
	n Names
}

// Info: the file's facts, its name the wiki's.
func (f renamedFile) Info() storage.FileInfo {
	fi := f.File.Info()
	fi.Rel = f.n.Rel(fi.Rel)
	return fi
}
