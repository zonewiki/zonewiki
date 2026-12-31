// Package mdimport turns a folder of markdown notes (an Obsidian vault for
// one) into pages and files for a wiki: what each page's text becomes and
// where each file goes, and a report of what changed on the way. It reads
// the folder and writes nothing, and knows nothing of users: Convert makes
// a Plan, and the server's ImportOp writes it (the import in
// docs/spec/editor.md).
package mdimport

// Options: what Convert needs to know of the wiki it plans for. The
// callbacks are the server's own rules, so a page's and a file's name is
// decided in one place.
type Options struct {
	// Folder: the slug of the folder the pages go into, which isn't there
	// yet ("my-vault", "~/alice/home/my-vault", "dev/my-vault").
	Folder string
	// Name: the folder's name as its owner knows it (the vault's, the
	// archive's), the index page's title; "" for one from Folder.
	Name string
	// Obsidian: the folder is an Obsidian vault, though its .obsidian/
	// isn't in fsys (an unpacking that left it out says so). A folder
	// with .obsidian/ is one anyway.
	Obsidian bool
	// Attic: the folder is a DokuWiki that has its pages' older versions,
	// though they aren't in fsys (Look.Attic).
	Attic bool
	// Progress, if any, is told as the pages are converted how many of how
	// many are done; an error ends Convert with it (a cancelled import's).
	Progress func(done, total int) error
	// PagePart: whether a slug's part is one a page's path may have (the
	// server's pagePart); a part it refuses gets a "-" suffix.
	PagePart func(part string) bool
	// NoteRefused: why a note's own name (the last part of its slug, one
	// PagePart takes) isn't one an imported page may have, "" when it is:
	// a name that would make the page something else (the server's: a
	// folder's guide, AGENTS.md). The part gets a "-" suffix, reported
	// with the reason. Nil: every name PagePart takes.
	NoteRefused func(part string) string
	// FileName: the name a file the notes link to gets in the place's
	// uploads, from the name it has (want, its base name in the vault):
	// one an upload can have, free in the place's _assets/ and not given
	// to another file of this import (FreeUploadName, UploadNamed). ""
	// when there is none: the file is left out and reported. An error
	// where it can't tell (a folder it can't look at): Convert fails with
	// it, never leaving the file out as nameless.
	FileName func(want string) (string, error)
	// FileURL: the URL a link to an upload of that name takes in a page
	// (uploadURL: percent-encoded, the place's _assets/).
	FileURL func(name string) string
	// Link: the page part a wikilink in the imported pages takes to the
	// page of that full slug (one under Folder): the server's
	// place.LinkFor from the space imported into, so a link resolves
	// there under any layout; false where it can write none, and Convert
	// fails. Convert refuses to plan without it.
	Link func(slug string) (string, bool)
}

// Plan: what an import writes. Every page is new; Index is the folder's
// index page, which links every imported page and keeps the report.
type Plan struct {
	Pages  []Page
	Index  Page
	Files  []File
	Report Report
}

// Page: a page to write, by its full slug (under Options.Folder), and the
// text it is to hold.
type Page struct {
	Slug, Text string
}

// File: a file to copy into the place's uploads: Src its path in the
// folder converted (slash-separated, as fs.FS names it), Name its name in
// _assets/ (Options.FileName).
type File struct {
	Src, Name string
}

// Source: the kind of folder an import read, which decides what of its
// text is converted.
type Source string

// The kinds of folder: markdown notes, an Obsidian vault (it has
// .obsidian/, or Options.Obsidian says so), a DokuWiki (its pages/).
const (
	Markdown Source = "markdown"
	Obsidian Source = "obsidian"
	DokuWiki Source = "dokuwiki"
)

// Phrase: the kind as the report says it ("an Obsidian vault").
func (s Source) Phrase() string {
	switch s {
	case Obsidian:
		return "an Obsidian vault"
	case DokuWiki:
		return "a DokuWiki"
	}
	return "a folder of markdown notes"
}

// Report: what changed on the way, shown before anything is written and
// kept on the folder's index page. Each list holds lines a person reads,
// in markdown with the names in code spans
// ("`日記.md` → `my-vault/note` (no letter a page's name keeps)"),
// sorted, so in the order of the folder's paths, which start them.
type Report struct {
	Source    Source   // what kind of folder it was, whose own syntax was converted
	Renamed   []string // a note or folder whose slug isn't its name slugified (an empty part, a clash, a part refused)
	Ambiguous []string // a link with several targets, and the one chosen
	Missing   []string // a link to no note or file, left as written
	Lost      []string // what has no equivalent: block references, embedded notes, Dataview and Tasks-plugin syntax
	LeftOut   []string // files no note links to, files with no name an upload can have, .canvas, .base, Excalidraw
}
