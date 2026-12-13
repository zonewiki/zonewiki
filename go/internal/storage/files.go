// The files a store holds beside the pages, by their rels (Files): the
// uploads and every other file the name rules' File rule takes, read
// (Open), looked at (Stat), listed a folder at a time (List), and every
// rel of a scope, whatever it is (Entries).

package storage

import (
	"context"
	"io"
	"time"
)

// FileInfo: a file without its bytes: its rel, its stamp, and the time
// and size shown.
type FileInfo struct {
	Rel      string
	At       Stamp
	Modified time.Time // shown and sorted by, never compared to see a change (At is)
	Size     int64
}

// Kind: what an Entry is.
type Kind int

const (
	// KindPage: a page's file (a slug the Page rule takes, and ".md").
	KindPage Kind = iota + 1
	// KindUpload: a file in an _assets folder (not a task's: KindTask).
	KindUpload
	// KindTask: a file in a _tasks folder (a task's list, registry or
	// file, uploads in it too).
	KindTask
	// KindOther: what no rule knows: a file put in a folder by hand.
	KindOther
	// KindLink: a symlink (a store on a disk only): no store reads
	// through one, and none is a file of any other kind.
	KindLink
)

// KindOf: the kind of the file at rel (not a link), by its name alone:
// in a _tasks folder a task file, in an _assets folder an upload, a ".md"
// whose slug the Page rule takes a page, else other. Every store tells
// kinds so.
func KindOf(rules NameRules, rel string) Kind {
	switch {
	case inFolderNamed(rel, "_tasks"):
		return KindTask
	case inFolderNamed(rel, "_assets"):
		return KindUpload
	case len(rel) > 3 && rel[len(rel)-3:] == ".md" && rules.PageOK(rel[:len(rel)-3]):
		return KindPage
	}
	return KindOther
}

// inFolderNamed: a folder on the way to rel is named name.
func inFolderNamed(rel, name string) bool {
	for i := 0; i+len(name) < len(rel); i++ {
		if (i == 0 || rel[i-1] == '/') && rel[i:i+len(name)] == name && rel[i+len(name)] == '/' {
			return true
		}
	}
	return false
}

// Entry: a rel Entries handed out, with its kind and size (0 for a link)
// and its stamp, so that a removal can expect it without a second look.
type Entry struct {
	Rel  string
	Kind Kind
	Size int64
	At   Stamp
}

// File: an open file: its bytes, read and sought (ranges are served from
// it), and what it was when opened.
type File interface {
	io.ReadSeekCloser
	Info() FileInfo
}

// Files: the files a store holds, by rel. A rel the store's File rule (or
// CleanRel) refuses is not there to Open, Stat and List; a link on the
// way to a rel, or at its place, is an error, never "not there", and so
// is a folder at its name (one wrapping syscall.EISDIR) and anything the
// store couldn't look at.
type Files interface {
	// Open: the regular file at rel, to read.
	Open(ctx context.Context, rel string) (File, error)
	// Stat: the regular file at rel, without its bytes. A rel that isn't
	// there under a link on the way is an error, not ErrNotExist: no one
	// may write there by its path.
	Stat(ctx context.Context, rel string) (FileInfo, error)
	// List: the files directly in the folder that the File rule takes, in
	// no promised order; none, and no error, where nothing lies in it.
	// ErrBadScope for a folder no such file can lie in.
	List(ctx context.Context, folder string) ([]FileInfo, error)
	// Entries: every rel in the scope (a Scope of AnyFile), whatever it
	// is and whatever the rules say of it (but never one CleanRel
	// refuses), each handed to see until it answers false, in no promised
	// order; a link handed out as one and not followed. err != nil: not
	// all were seen (a Skipped: those it names weren't, a folder among
	// them, a link on the way to the scope's folder or at it, and one in
	// the scope that CleanRel refuses below the top, an inner repository's
	// .git, a .zone, a "git~1": its files are never named).
	Entries(ctx context.Context, in Scope, see func(Entry) bool) error
}
