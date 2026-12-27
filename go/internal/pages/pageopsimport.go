// Page operations, a markdown import: its folder, its options, the pages
// and uploads it copies in. The door every write goes through is
// placelanding.go.

package pages

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// ImportInto: where an import into a folder goes (CheckImportFolder): the
// folder, the home page of its place, which gets the line that links the
// folder's index, and the place whose uploads take the files.
// Open to the wiki's tests alone.
//
//zone:door wiki_test
type ImportInto struct {
	folder, home string
	Up           place.Place
}

// checkImportFolder: folder is one user may import notes into (the
// markdown import, ImportOp): a folder of pages they may write (the shared
// wiki, their private folder, a group's they are in; a viewer or a
// read-only connection nowhere), inside its place but not the place's own
// folder (~/alice itself holds her home), whose uploads they may add
// to (UploadPlace), and not there yet, so nothing an import writes clashes
// with what is there. One that isn't theirs answers as missing, as
// RefuseNotWritable does.
func (pg *Pages) checkImportFolder(user access.Asker, folder string) (ImportInto, error) {
	for _, part := range strings.Split(folder, "/") {
		if part == "" || part == "." || part == ".." {
			return ImportInto{}, refusal.Refuse(msgImportFolderBadName, folder)
		}
	}
	// The name judged without a file (FolderNameFor): on a store that keeps
	// none a folder is one too; what is in it the store says (FolderUse).
	// A place user doesn't see answers as one they don't write in.
	probe := place.IndexOf(folder)
	notYours := pg.RefuseNotWritable(user, probe, msgPageFolderNotYours.With(folder, pg.NotYoursFolder(folder)))
	if err := pg.nameRefusal(user, pg.FolderNameFor(user, folder), probe, folder, false, notYours); err != nil {
		return ImportInto{}, err
	}
	// Said first, of the folder's place, whether or not they see it: who
	// changes nothing is told so wherever they would import (and a member
	// of an ended space that it has ended).
	if err := pg.CapRefused(user, pg.PlaceOf(probe)); err != nil {
		return ImportInto{}, err
	}
	if !pg.CanWrite(user, probe) {
		return ImportInto{}, notYours
	}
	up, ok := pg.UploadPlace(user, probe)
	if !ok {
		return ImportInto{}, refusal.RefuseAs(refusal.RefusedNotFound, msgPageFolderNotYours, folder, pg.NotYoursFolder(folder))
	}
	to := ImportInto{folder: folder, home: up.Home(), Up: up}
	if upFolder, ok := up.Folder(); !ok || strings.EqualFold(folder, upFolder) {
		return ImportInto{}, refusal.Refuse(msgImportFolderIsPlace, folder)
	}
	// Only a folder the store holds nothing in is new: one it couldn't
	// see all of is refused as one that is there.
	if held, _, err := pg.FolderUse(folder); err != nil || held {
		if err != nil {
			oplog.Logf("%s couldn't all be looked at, so nothing is imported into it: %v", folder, err)
		}
		return ImportInto{}, refusal.RefuseAs(refusal.RefusedExists, msgImportFolderExists, folder)
	}
	return to, nil
}

// ImportOptions: what the converter needs to plan an import into folder
// for user (mdimport.Options), the folder checked first (CheckImportFolder):
// a page's part as SafePath takes it (pagefiles.PagePart), a note's name not a
// folder's guide's (AGENTS.md, CLAUDE.md: guidePage), a file's name one an
// upload can have (UploadName) that is free in the place's uploads and not
// given to another file of this import (freeImportName), and its link the
// place's (uploadURL).
func (pg *Pages) ImportOptions(user access.Asker, folder string) (mdimport.Options, error) {
	to, err := pg.checkImportFolder(user, folder)
	if err != nil {
		return mdimport.Options{}, err
	}
	into, err := importFrom(folder)
	if err != nil {
		return mdimport.Options{}, err
	}
	given := map[string]bool{}
	return mdimport.Options{
		Folder:   folder,
		PagePart: pagefiles.PagePart,
		// A note named AGENTS.md or CLAUDE.md would become a folder's
		// guide: an admin's, made on purpose, never by an import.
		NoteRefused: func(part string) string {
			if access.GuideFiles[part+".md"] {
				return "a page of that name would be a guide for assistants"
			}
			return ""
		},
		FileName: func(want string) (string, error) {
			name, err := pg.freeImportName(to.Up, pagefiles.UploadName(want), given)
			if name != "" {
				given[strings.ToLower(name)] = true
			}
			return name, err
		},
		FileURL: func(name string) string { return pagefiles.UploadURL(to.Up, name) },
		Link: func(slug string) (string, bool) {
			link := place.LinkFor(into, "", slug)
			return link, link != ""
		},
	}, nil
}

// importFrom: the From an import's pages and their index write their
// links from: the space of the folder imported into
// (place.FromSpace); refused where the folder is in no space's store.
func importFrom(folder string) (place.From, error) {
	key, _, ok := place.StoreOf(folder)
	if !ok {
		return place.From{}, refusal.Refuse(msgImportFolderNoSpace, folder)
	}
	return place.FromSpace(key), nil
}

// importLink: the page part of the home page's line (ImportLine) to the
// import's index, written from the home page; refused where
// either is no one's.
func importLink(home, index string) (string, error) {
	f, ok := place.FromPage(home)
	if link := place.LinkFor(f, "", index); ok && link != "" {
		return link, nil
	}
	return "", refusal.Refuse(msgImportNoHomeLink, home, index)
}

// importNameTries: how many names freeImportName tries for a file.
const importNameTries = 1000

// freeImportName: name, or with a number before its extension (deck-2.pdf,
// deck-3.pdf …), as FreeUploadName gives it: free in the place's uploads
// (SeeUpload: no file there) and not given (by its lower case: two names
// that differ only in case are one file where file names ignore it). ""
// for name "" or none found; an error where the store can't look at a
// name (a link there, a folder it can't read): the import is refused with
// its cause, never the file left out as nameless.
func (pg *Pages) freeImportName(up place.Place, name string, given map[string]bool) (string, error) {
	if name == "" {
		return "", nil
	}
	ext := pagefiles.Suffix(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 1; n <= importNameTries; n++ {
		try := name
		if n > 1 {
			try = stem + "-" + strconv.Itoa(n) + ext
		}
		if given[strings.ToLower(try)] {
			continue
		}
		if _, ok := pg.UploadPath(up, try); !ok {
			return "", nil // no upload's name there: left out, as before
		}
		_, there, err := pg.SeeUpload(up, try)
		switch {
		case err != nil: // logged by SeeUpload
			return "", refusal.Refuse(msgImportUploadUnwritable, try)
		case !there:
			return try, nil
		}
	}
	return "", nil
}

// ImportOp writes an import's plan (the converter's, of the folder src)
// into folder, which isn't there yet (CheckImportFolder): the files into
// the place's uploads, then the pages and the folder's index as new pages,
// and a line on the place's home page that links the index (every new page
// needs a link, and the index links the others), in one commit, "Import
// 214 pages and 87 files from my-vault" (from: what was imported; the
// folder's name if ""). Undo takes it back whole: the pages and files
// away, the line off the home. The home's text not yet in git is
// committed first (WritePagesOp); a home not there yet is made first, in
// its own commit, as a visit makes it, so the import's undo never deletes
// a home (it stays, should WritePagesOp then refuse the pages).
//
// It is refused whole, with nothing written, for a page outside folder, a
// file's name that is no upload's, named twice or taken now (the plan's
// names are in its pages' links, so one uploaded meanwhile refuses the
// import rather than being overwritten or the file renamed), a source that
// is no file, and a wiki without room for the files and the pages together
// (CheckRoom). The files land with the pages, in one landing
// (WritePagesOp's files): all or none. Returns how many pages had text kept (the home).
//
//zone:complex 23
func (pg *Pages) ImportOp(ph shared.PagesHeld, user access.Asker, folder string, plan *mdimport.Plan, src fs.FS, from string, suffix commitwords.Subject) (kept int, err error) {
	if err := pg.CheckHeld(ph, "ImportOp"); err != nil {
		return 0, err
	}
	to, err := pg.checkImportFolder(user, folder)
	if err != nil {
		return 0, err
	}
	if plan == nil || plan.Index.Slug == "" {
		return 0, refusal.Refuse(msgImportNothing)
	}
	var pages []PageWrite
	var room int64
	for _, p := range append(slices.Clone(plan.Pages), plan.Index) {
		if !strings.HasPrefix(p.Slug, folder+"/") {
			return 0, refusal.Refuse(msgImportPageOutside, p.Slug, folder)
		}
		pages = append(pages, PageWrite{Slug: p.Slug, Text: p.Text, IsNew: true})
		room += int64(len(p.Text))
	}
	// Each file new (an Expect of the zero stamp, under the store's lock):
	// one uploaded meanwhile refuses the import, never overwritten.
	var files []shared.FileLand
	names := map[string]bool{}
	for _, f := range plan.Files {
		rel, ok := pg.UploadPath(to.Up, f.Name)
		if !ok || names[strings.ToLower(f.Name)] {
			return 0, refusal.Refuse(msgImportBadUploadName, f.Name)
		}
		names[strings.ToLower(f.Name)] = true
		if _, there, err := pg.SeeUpload(to.Up, f.Name); err != nil { // logged by SeeUpload
			return 0, refusal.Refuse(msgImportUploadUnwritable, f.Name) // a link there, or what can't be looked at
		} else if there {
			return 0, refusal.RefuseAs(refusal.RefusedExists, msgImportUploadedMeanwhile, f.Name)
		}
		if !fs.ValidPath(f.Src) {
			return 0, refusal.Refuse(msgImportNoSuchFile, f.Src)
		}
		st, err := fs.Stat(src, f.Src)
		if err != nil || !st.Mode().IsRegular() {
			return 0, refusal.Refuse(msgImportNoSuchFile, f.Src)
		}
		files = append(files, shared.FileLand{Path: filepath.Join(pg.WikiRoot(), filepath.FromSlash(rel)), Body: importBody(src, f.Src), Size: st.Size()})
		room += st.Size()
	}
	if err := pg.CheckRoom(room); err != nil {
		return 0, err
	}
	// Before importHome, which may commit a new home: a refused link
	// leaves nothing behind.
	link, err := importLink(to.home, plan.Index.Slug)
	if err != nil {
		return 0, err
	}
	home, homeAt, made, err := pg.importHome(ph, user, to)
	if err != nil {
		return 0, err
	}
	pages = append(pages, PageWrite{Slug: to.home, Text: WithLineAdded(home, ImportLine(folder, link, from)), At: homeAt})
	if from == "" {
		from = pagefiles.BaseName(folder)
	}
	message := history.Counted(len(plan.Pages), "page", "pages")
	if len(files) > 0 {
		message += " and " + history.Counted(len(files), "file", "files")
	}
	kept, err = pg.WritePagesOp(ph, user, PagesWrite{Pages: pages, Message: commitwords.PagesImported.Say(message, history.OnOneLine(from, len(from))) + suffix, What: to.home, files: files, quiet: true, door: doorImport})
	if we := (*pagefiles.WriteError)(nil); made && pagefiles.NothingChanged(err) && errors.As(err, &we) {
		err = pagefiles.WriteFailed("the home page is made, and nothing imported", we.Unwrap())
	}
	return kept, err
}

// importBody: the body of an import's file src in the converter's folder
// from (storage.Write's Body): opened each time the store calls it, read
// whole into w, closed.
func importBody(from fs.FS, src string) func(w io.Writer) error {
	return func(w io.Writer) error {
		f, err := from.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(w, f)
		return err
	}
}

// importHome: the text of the import's home page, made first when it
// isn't there, as a visit makes it (EnsurePrivateHome, groupRoute,
// ensureHomePage), in its own commit "Create <slug>"; and the stamp of
// the read it came from, which the home's write rests on (PageWrite.At):
// an edit made while the uploads are copied is not written over. made: the
// home is new, so whatever fails after it changed something.
func (pg *Pages) importHome(ph shared.PagesHeld, user access.Asker, to ImportInto) (text string, at storage.Stamp, made bool, err error) {
	file := pg.PagePathKey(to.home)
	if file == "" || !pg.CanWrite(user, to.home) {
		return "", storage.Stamp{}, false, pg.RefuseNotWritable(user, to.home, msgNoPage.With(to.home))
	}
	if made, err = pg.MakeHomeOp(ph, user, to.home, access.HomeText(to.Up)); err != nil {
		if made { // not committed, and nothing imported: never said as the import saved
			err = pagefiles.MadeInPart("the home page is made, and nothing imported", err)
		}
		return "", storage.Stamp{}, made, err
	}
	text, at, err = pg.PageStore().Read(context.Background(), path.Clean(to.home))
	if errors.Is(err, storage.ErrNotExist) {
		return "", storage.Stamp{}, made, errors.New(to.home + " is gone")
	}
	return text, at, made, err
}

// ImportLine: the line on the home page that links an import's index
// ("- [[my-vault/index|My Vault]]"), by the page part written from the
// home page (importLink): its words what was imported (from), without
// what would end the link, or else the folder's name.
func ImportLine(folder, link, from string) string {
	label := strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case mdtext.LineBreak(r): // NEL, U+2028 and U+2029 too: the label stays on the home page's line
			return ' '
		case strings.ContainsRune("[]|", r) || r < ' ' || r == 0x7f:
			return -1
		}
		return r
	}, from))
	if label == "" {
		label = pagefiles.BaseName(folder)
	}
	return "- [[" + link + "|" + label + "]]"
}

// WithLineAdded: text with line added at its end: a list's next item after a
// list, after a blank line after anything else.
// Open to the wiki as a pure function of a text.
//
//zone:door wiki
func WithLineAdded(text, line string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last != "" && !strings.HasPrefix(last, "- ") && !strings.HasSuffix(text, "\n\n") {
		text += "\n"
	}
	return text + line + "\n"
}
