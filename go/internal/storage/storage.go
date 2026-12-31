// The storage interface: what the wiki holds, as every store keeps it
// (the git store in internal/gitstore, a database later), and what a store
// answers: the page reads (Pages), the stamps, the errors that keep "not
// there" apart from "failed". A leaf: it imports nothing of Zonewiki.

package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"syscall"
	"time"
)

// Stamp: what a thing was when it was looked at. Two stamps of the same
// thing from the same store that are equal say it did not change between
// the looks, as far as the store can tell (each store says how it tells).
// Nothing else may be asked of one: no order, no time. The zero Stamp is
// "not there", and no store hands it out for a thing that is there. A
// stamp can be written down (String, ParseStamp) so an index on disk can
// keep it; one from another store or another kind of store never equals.
type Stamp struct{ a, b, c int64 }

// MakeStamp: a store's stamp from its three numbers, which only the store
// that makes it reads meaning into (FileStamp makes one from a file's
// facts). A store makes sure that one of them is not zero for a thing
// that is there (IsZero is "not there").
func MakeStamp(a, b, c int64) Stamp { return Stamp{a, b, c} }

// noInode: the bit a file's stamp has in place of an inode where the
// system gives none, so that it is never the zero Stamp.
const noInode = 1 << 62

// FileStamp: the stamp of the file whose facts are st (FileStampNumbers):
// what the git store stamps its files with, and what a cache of a file
// outside the stores keys by. Never the zero Stamp.
func FileStamp(st fs.FileInfo) Stamp {
	a, b, c := FileStampNumbers(st)
	if c == 0 {
		c = noInode
	}
	return Stamp{a, b, c}
}

// IsZero: the stamp is the zero Stamp, "not there".
func (s Stamp) IsZero() bool { return s == Stamp{} }

// String: the stamp written down, for an index on disk; ParseStamp reads
// it back.
func (s Stamp) String() string {
	return fmt.Sprintf("s1.%x.%x.%x", uint64(s.a), uint64(s.b), uint64(s.c))
}

// ParseStamp: a stamp String wrote; an error for anything else, never a
// zero Stamp taken for one.
func ParseStamp(text string) (Stamp, error) {
	var a, b, c uint64
	if n, err := fmt.Sscanf(text, "s1.%x.%x.%x", &a, &b, &c); err != nil || n != 3 {
		return Stamp{}, fmt.Errorf("not a stamp: %q", text)
	}
	s := Stamp{int64(a), int64(b), int64(c)}
	if s.String() != text {
		return Stamp{}, fmt.Errorf("not a stamp: %q", text)
	}
	return s, nil
}

// Version: a landed change, as the store names it. Opaque: shown and
// handed back, never parsed or compared but for equality. "" is none.
type Version string

// StoreKey: one of the stores a wiki is kept in, named by its folder
// under the wiki's data folder, as written ("dev", "main",
// "~/alice/home"); "" is the one store of a wiki kept whole. Printed
// after a version's hash and an "@" where a list names versions of
// several stores (version form D), so a key holds no "@", whitespace
// or ","; a space's folder never does.
type StoreKey string

// PageInfo: a page without its text: its slug, its stamp, and the times
// and size the views show and sort by.
type PageInfo struct {
	Slug     string
	At       Stamp
	Modified time.Time // shown and sorted by, never compared to see a change (At is)
	Created  time.Time // zero where the store does not know
	Size     int64
}

// The errors every store answers with, each tested with errors.Is.
var (
	// ErrNotExist: the thing is not there, and nothing else is meant by it:
	// a failed read is never this.
	ErrNotExist = fs.ErrNotExist
	// ErrBadScope: a scope no caller may build (Under(""), a folder the
	// name rules refuse): a mistake in the code, to be logged.
	ErrBadScope = errors.New("a scope no store reads")
	// ErrNoFile: the store keeps no page as a file on disk (the SQLite
	// store): the answer where a page's file is asked for (PagePath), a
	// read or write by a file refused, nothing read or written. It says
	// nothing of the page's name or whether the page is there.
	ErrNoFile = errors.New("this wiki's store keeps no page as a file on disk: refused, nothing read or written")
)

// Skipped: the error of a listing that went past entries it couldn't read
// (a page's name on something that is no file, a folder below the top it
// may not list) and handed out every other page in its scope: a list
// shown to someone keeps what it was handed and logs this; a decision
// that needs the whole (a folder's move, "is it empty") refuses, as for
// any error. Told by OnlySkipped.
type Skipped struct {
	Entries []string // each skipped entry, its path in the wiki and why
	// Folders: of those, the folders it couldn't go into, by their paths
	// in the wiki: what they hold wasn't handed out. The other entries
	// are pages that can't be read.
	Folders []string
	// Pages: of those, a listing of pages' (Names, List, Texts): the
	// pages it couldn't read, by their slugs; with Folders every entry.
	Pages []string
	// Unread: of Pages, those whose file is a page's but couldn't be read
	// (its mode, a disk's fault), not something that is no file: a text
	// that is there and wasn't handed out (UnreadPages).
	Unread []string
	// Files: of those, a listing of entries' (Files.Entries) in a store
	// without folders, and what is unversioned (Unversioned, Strict): the
	// entries it couldn't read or look at, by their rels.
	Files []string
}

// Error: the skipped entries.
func (e *Skipped) Error() string {
	return fmt.Sprintf("skipped %d entries it couldn't read: %v", len(e.Entries), e.Entries)
}

// OnlySkipped: err is a listing's Skipped (and so all else was handed
// out), not a failure of the whole: wrapped or not, alone or joined with
// other skips, never joined with another failure (errors.As would find
// the skip in it and take the failure for one).
func OnlySkipped(err error) bool {
	switch e := err.(type) {
	case *Skipped:
		return true
	case interface{ Unwrap() []error }:
		errs := e.Unwrap()
		for _, one := range errs {
			if !OnlySkipped(one) {
				return false
			}
		}
		return len(errs) > 0
	case interface{ Unwrap() error }:
		return OnlySkipped(e.Unwrap())
	}
	return false
}

// SkippedOf: err's Skipped where err is one, wrapped or not (the
// router names its store before each error); a join of skips alone
// (the router's fan-out joins each store's), however nested, as one
// Skipped of all their lists, in order; false for any other error and
// for a join that holds one, or holds nothing: what was handed out with
// a failure isn't all else.
func SkippedOf(err error) (*Skipped, bool) {
	switch e := err.(type) {
	case *Skipped:
		return e, true
	case interface{ Unwrap() []error }:
		errs := e.Unwrap()
		all := &Skipped{}
		for _, one := range errs {
			sk, ok := SkippedOf(one)
			if !ok {
				return nil, false
			}
			all.Entries = append(all.Entries, sk.Entries...)
			all.Folders = append(all.Folders, sk.Folders...)
			all.Pages = append(all.Pages, sk.Pages...)
			all.Unread = append(all.Unread, sk.Unread...)
			all.Files = append(all.Files, sk.Files...)
		}
		return all, len(errs) > 0
	case interface{ Unwrap() error }:
		return SkippedOf(e.Unwrap())
	}
	return nil, false
}

// OnlyPagesSkipped: err is a listing's Skipped of pages alone (a page's
// name on something that is no file, one that couldn't be read), so no
// folder's pages are missing unsaid from what was handed out: what may go
// on past a page that isn't there to read, but not past a folder. One
// with an entry it doesn't name isn't. What reads the texts asks
// UnreadPages too, which tells a text left out from no text.
func OnlyPagesSkipped(err error) bool {
	sk, ok := SkippedOf(err)
	return ok && len(sk.Folders) == 0 && len(sk.Pages) == len(sk.Entries)
}

// UnreadPages: err is a listing's Skipped that left out a page whose text
// is there but couldn't be read (Skipped's Unread): what answers from the
// texts says so.
func UnreadPages(err error) bool {
	sk, ok := SkippedOf(err)
	return ok && len(sk.Unread) > 0
}

// Pages: the page texts, by slug. A slug the store's NameRules refuse is
// no page to any method. Every method takes a context and answers "not
// there" by ErrNotExist alone; any other error means the store could not
// say, and a listing that returns one was not whole: what it handed out
// is to be dropped, but for a Skipped error (OnlySkipped), whose
// listing handed out all it could read.
type Pages interface {
	// Read: the page's text, its line ends as "\n", and what it was.
	Read(ctx context.Context, slug string) (text string, at Stamp, err error)
	// Stat: the page without its text.
	Stat(ctx context.Context, slug string) (PageInfo, error)
	// Names: the slug of every page in the scope, each handed to see until
	// it answers false; in no promised order. The zero Scope sees nothing
	// and returns nil. The store looks at no page for it.
	Names(ctx context.Context, in Scope, see func(slug string) bool) error
	// List: Names, each page with its stamp, times and size.
	List(ctx context.Context, in Scope, see func(PageInfo) bool) error
	// Texts: List, each page with its text, for what reads them all (the
	// meta cache's first fill, an index's build).
	Texts(ctx context.Context, in Scope, see func(PageInfo, string) bool) error
	// Folders: the folders directly in the folder under ("" the top) that
	// hold a page or a file somewhere below, each as its rel ("spaces/garden"
	// under "spaces"), in no promised order; none, and no error, where
	// under is not there.
	Folders(ctx context.Context, under string) ([]string, error)
}

// NoPageFile: err, a store's read's, says the path can be no page's
// file, so no page is there and none can be written there: a folder in
// its place, a name longer than a file's may be, a file on the way. A
// guide's line naming one stays as written (anyone may write such a line
// in their own guide; read as a failure, it would guard every page of its
// place).
func NoPageFile(err error) bool {
	return errors.Is(err, syscall.EISDIR) || errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, syscall.ENOTDIR)
}

// Exists: whether the page slug is there, the error kept: false with nil
// is "not there", any error is "could not say", never false alone.
func Exists(ctx context.Context, p Pages, slug string) (bool, error) {
	_, err := p.Stat(ctx, slug)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, ErrNotExist):
		return false, nil
	}
	return false, err
}
