// Page operations, a markdown import: its folder, its options, the pages
// and uploads it copies in. The door every write goes through is
// pageops.go.

package content

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// ImportInto: where an import into a folder goes (checkImportFolder): the
// folder, the home page of its place, which gets the line that links the
// folder's index, and the place whose uploads take the files.
type ImportInto struct {
	folder, home string
	Up           place.Place
}

// checkImportFolder: folder is one user may import notes into (the
// markdown import, ImportOp): a folder of pages they may write (the shared
// wiki, their private folder, a group's they are in; a viewer or a
// read-only connection nowhere), inside its place but not the place's own
// folder (spaces/~/alice itself holds her home), whose uploads they may add
// to (UploadPlace), and not there yet, so nothing an import writes clashes
// with what is there. One that isn't theirs answers as missing, as
// RefuseNotWritable does.
func (cn *Content) checkImportFolder(user access.Asker, folder string) (ImportInto, error) {
	for _, part := range strings.Split(folder, "/") {
		if part == "" || part == "." || part == ".." {
			return ImportInto{}, refusal.Refuse(msgImportFolderBadName, folder)
		}
	}
	probe := folder + "/index"
	file := cn.SafePath(probe)
	if file == "" {
		return ImportInto{}, cn.UnsafeRefusal(user, probe, folder, false)
	}
	// Said first, of the folder's place, whether or not they see it: who
	// changes nothing is told so wherever they would import (and a member
	// of an ended space that it has ended).
	if err := cn.CapRefused(user, cn.PlaceOf(probe)); err != nil {
		return ImportInto{}, err
	}
	if !cn.CanWrite(user, probe) {
		return ImportInto{}, cn.RefuseNotWritable(user, probe, msgPageFolderNotYours.With(folder, cn.NotYoursFolder(folder)))
	}
	up, ok := cn.UploadPlace(user, probe)
	if !ok {
		return ImportInto{}, refusal.RefuseAs(refusal.RefusedNotFound, msgPageFolderNotYours, folder, cn.NotYoursFolder(folder))
	}
	to := ImportInto{folder: folder, home: up.Home(), Up: up}
	if strings.EqualFold(folder, up.Folder()) {
		return ImportInto{}, refusal.Refuse(msgImportFolderIsPlace, folder)
	}
	if _, err := os.Lstat(filepath.Dir(file)); !errors.Is(err, os.ErrNotExist) && !isEmptyFolder(filepath.Dir(file)) {
		return ImportInto{}, refusal.RefuseAs(refusal.RefusedExists, msgImportFolderExists, folder)
	}
	return to, nil
}

// isEmptyFolder: dir is a folder (not a link) that holds no file, only
// empty folders if any: what an undone import or deleted pages leave,
// where nothing can clash.
func isEmptyFolder(dir string) bool {
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return false
	}
	empty := true
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			empty = false
			return fs.SkipAll
		}
		return nil
	})
	return empty
}

// ImportOptions: what the converter needs to plan an import into folder
// for user (mdimport.Options), the folder checked first (checkImportFolder):
// a page's part as SafePath takes it (pagefiles.PagePart), a note's name not a
// folder's guide's (AGENTS.md, CLAUDE.md: guidePage), a file's name one an
// upload can have (UploadName) that is free in the place's uploads and not
// given to another file of this import (freeImportName), and its link the
// place's (uploadURL).
func (cn *Content) ImportOptions(user access.Asker, folder string) (mdimport.Options, error) {
	to, err := cn.checkImportFolder(user, folder)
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
		FileName: func(want string) string {
			name := cn.freeImportName(to.Up, pagefiles.UploadName(want), given)
			if name != "" {
				given[strings.ToLower(name)] = true
			}
			return name
		},
		FileURL: func(name string) string { return pagefiles.UploadURL(to.Up, name) },
	}, nil
}

// importNameTries: how many names freeImportName tries for a file.
const importNameTries = 1000

// freeImportName: name, or with a number before its extension (deck-2.pdf,
// deck-3.pdf …), as FreeUploadName gives it: free in the place's uploads
// (UploadPath, no file there) and not given (by its lower case: two names
// that differ only in case are one file where file names ignore it). ""
// for name "" or none found.
func (cn *Content) freeImportName(up place.Place, name string, given map[string]bool) string {
	if name == "" {
		return ""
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
		if p, ok := cn.UploadPath(up, try); ok {
			if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
				return try
			}
		}
	}
	return ""
}

// ImportOp writes an import's plan (the converter's, of the folder src)
// into folder, which isn't there yet (checkImportFolder): the files into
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
// (CheckRoom). Files written for pages WritePagesOp then refuses are
// removed again. Returns how many pages had text kept (the home).
func (cn *Content) ImportOp(user access.Asker, folder string, plan *mdimport.Plan, src fs.FS, from, suffix string) (kept int, err error) {
	to, err := cn.checkImportFolder(user, folder)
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
	// The uploads' lock (after PagesMu and the task files' lock, before
	// CommitMu) from the names' check to the commit: no upload takes one
	// meanwhile.
	cn.UploadMu.Lock()
	defer cn.UploadMu.Unlock()
	var files []importUpload
	names := map[string]bool{}
	for _, f := range plan.Files {
		dest, ok := cn.UploadPath(to.Up, f.Name)
		if !ok || names[strings.ToLower(f.Name)] {
			return 0, refusal.Refuse(msgImportBadUploadName, f.Name)
		}
		names[strings.ToLower(f.Name)] = true
		if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
			return 0, refusal.RefuseAs(refusal.RefusedExists, msgImportUploadedMeanwhile, f.Name)
		}
		if !fs.ValidPath(f.Src) {
			return 0, refusal.Refuse(msgImportNoSuchFile, f.Src)
		}
		st, err := fs.Stat(src, f.Src)
		if err != nil || !st.Mode().IsRegular() {
			return 0, refusal.Refuse(msgImportNoSuchFile, f.Src)
		}
		files = append(files, importUpload{f.Src, dest})
		room += st.Size()
	}
	if err := cn.CheckRoom(room); err != nil {
		return 0, err
	}
	home, homeAt, err := cn.importHome(user, to)
	if err != nil {
		return 0, err
	}
	dir := cn.uploadDir(to.Up)
	madeDir := !pagefiles.Exists(dir)
	written, err := cn.copyNewFiles(src, files)
	removeFiles := func() {
		for _, p := range written {
			_ = os.Remove(p)
		}
		if madeDir {
			_ = os.Remove(dir) // only when empty: nothing else was put there
		}
		cn.ForgetUsage()
	}
	if err != nil {
		removeFiles()
		return 0, err
	}
	pages = append(pages, PageWrite{Slug: to.home, Text: WithLineAdded(home, ImportLine(folder, plan.Index.Slug, from)), At: homeAt})
	if from == "" {
		from = pagefiles.BaseName(folder)
	}
	message := history.Counted(len(plan.Pages), "page", "pages")
	if len(files) > 0 {
		message += " and " + history.Counted(len(files), "file", "files")
	}
	kept, err = cn.WritePagesOp(user, PagesWrite{Pages: pages, Message: commitwords.PagesImported.Say(message, from) + suffix, What: to.home, also: written, quiet: true, door: doorImport})
	if err != nil && !pagefiles.WrittenAnyway(err) {
		removeFiles()
	}
	return kept, err
}

// importHome: the text of the import's home page, made first when it
// isn't there, as a visit makes it (EnsurePrivateHome, groupRoute,
// ensureHomePage), in its own commit "Create <slug>"; and the stamp of
// the read it came from, which the home's write rests on (PageWrite.At):
// an edit made while the uploads are copied is not written over.
func (cn *Content) importHome(user access.Asker, to ImportInto) (string, storage.Stamp, error) {
	file := cn.SafePath(to.home)
	if file == "" || !cn.CanWrite(user, to.home) {
		return "", storage.Stamp{}, cn.RefuseNotWritable(user, to.home, msgNoPage.With(to.home))
	}
	there, err := cn.pageThere(context.Background(), to.home)
	if err != nil {
		return "", storage.Stamp{}, err
	}
	if !there {
		text := access.HomeText(to.Up)
		if err := cn.WriteFile(user, file, &text, nil); err != nil {
			return "", storage.Stamp{}, err
		}
		cn.Added(int64(len(text)))
		if _, err := cn.Land(store.Landing{User: user.Name, Message: commitwords.PageCreated.Say(to.home), Paths: []string{file}}); err != nil {
			return "", storage.Stamp{}, pagefiles.NotCommitted(err)
		}
	}
	text, at, err := cn.PageStore().Read(context.Background(), path.Clean(to.home))
	if errors.Is(err, storage.ErrNotExist) {
		return "", storage.Stamp{}, errors.New(to.home + " is gone")
	}
	return text, at, err
}

// importLine: the line on the home page that links an import's index
// ("- [[my-vault/index|My Vault]]"): its words what was imported (from),
// without what would end the link, or else the folder's name.
func ImportLine(folder, index, from string) string {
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
	return "- [[" + index + "|" + label + "]]"
}

// WithLineAdded: text with line added at its end: a list's next item after a
// list, after a blank line after anything else.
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

// importUpload: a file an import copies: its name in the source, and
// where it goes.
type importUpload struct{ src, dest string }

// copyNewFiles copies each of files from src to its dest, which must not
// be there (an upload is never overwritten), each whole before it is
// named: first all of them into temp files beside their dests, synced to
// disk where ZONE_SYNC is on, many at a time (atomicfile.StageNew), then
// each named in turn, so that an import waits for the disk about once,
// not once a file, and a crash of the host never leaves a name on bytes
// not on disk. Returns the dests named, those named before a failure too
// (err), for the caller to take away; no temp file is left.
func (cn *Content) copyNewFiles(src fs.FS, files []importUpload) (written []string, err error) {
	paths := make([]string, len(files))
	for i, f := range files {
		if err := os.MkdirAll(filepath.Dir(f.dest), 0o777); err != nil {
			return nil, err
		}
		paths[i] = f.dest
	}
	staged, errs := atomicfile.StageNew(paths, func(i int) (io.ReadCloser, error) { return src.Open(files[i].src) }, cn.Cfg.Sync)
	for i, s := range staged {
		err = cmp.Or(err, errs[i])
		switch {
		case s == nil:
		case err != nil:
			s.Drop()
		default:
			if err = s.Place(); err == nil {
				written = append(written, paths[i])
				cn.Added(s.Size)
			}
		}
	}
	return written, err
}
