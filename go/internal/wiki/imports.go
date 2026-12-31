// Importing pages in the browser (Importing pages in docs/spec/editor.md):
// a zip of a folder of markdown notes (an Obsidian vault for one) or of a
// DokuWiki is uploaded (importsweb.go), unpacked into .zone/imports/<id>/ and
// converted to a plan (importjobs.go), which the report shows; Import writes it
// (ImportOp), Cancel drops it. The zip itself is deleted as soon as it is
// unpacked; what was unpacked waits for its uploader alone, an hour at
// most, and nothing of it is in git or shown by any route.

package wiki

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"

	"zonewiki/internal/mdimport"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/wikiarchive"
)

// importsDirName: the waiting imports, in .zone/.
const importsDirName = "imports"

// importWait: how long an import waits for Import or Cancel.
var importWait = time.Hour

// What an upload may unpack to: files and folders, those left out of the
// zip not counted, and bytes, as so many times upload-max. Measured
// (tests/bench_import.py): an import of 20,000 entries takes some 30 s and
// 350 MB on a desktop, several times longer on a NAS; fewer would split big
// vaults, whose links between the parts an import can't keep. Pictures
// unpack to 1.2 times the zip, a vault of text alone to 3 or 4: four times
// holds that and stops a zip bomb. importMaxList: the bytes of the zip's own
// list of all it holds, left out or not, which is read into memory: over
// 200,000 files of a DokuWiki's cache. The folders to make are counted apart
// (importMaxEntries too), as a file's name alone makes all it lies in, and a
// zip needn't list them. importMaxDepth: how many folders a file may lie in,
// one in another, far more than notes do.
const (
	importMaxEntries = 20000
	importMaxDepth   = 100
	importUnpackRate = 4
	importMaxList    = 32 << 20
)

// ImportFormMax: the most the form's fields take besides the zip, in
// POST /import's body, whose cap is upload-max plus this (checks).
const ImportFormMax = 64 << 10

// importLeftOut: the folders of a vault an import never unpacks, with
// all in them (the converter leaves them out too: skippedDirs), and
// __MACOSX, the resource forks a Mac's zip puts beside the files.
var importLeftOut = map[string]bool{".obsidian": true, ".trash": true, ".git": true}

// WaitingImport: an upload unpacked, waiting in .zone/imports/<id>/: its
// file import.json, beside the folder notes/ that holds what was unpacked.
type WaitingImport struct {
	User     string    `json:"user"`     // who uploaded it, and the only one who sees it (UploadedBy)
	Folder   string    `json:"folder"`   // the folder the pages go into, checked at the upload, again at Import
	Name     string    `json:"name"`     // what was imported (the zip's one folder, else the zip): the index's title
	Root     string    `json:"root"`     // the notes' folder in notes/: "" or the zip's one folder
	Obsidian bool      `json:"obsidian"` // .obsidian/ was there, and left out
	Attic    bool      `json:"attic"`    // a DokuWiki's old versions were there, and left out
	At       time.Time `json:"at"`       // when it was uploaded
	ID       string    `json:"-"`        // its folder's name, which import.json doesn't hold

	// What the upload's conversion found, for its report (GET /import?id=)
	// without converting again; Import converts again all the same.
	Pages  int             `json:"pages"`
	Files  int             `json:"files"`
	Report mdimport.Report `json:"report"`
}

var waitingIDRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (wk *Wiki) importsDir() string { return wk.Store.StatePath(importsDirName) }

// Dir: the import's folder in Zonewiki's, .zone/imports/<id>, which holds
// import.json and what was unpacked.
func (wi WaitingImport) Dir(wk *Wiki) string { return filepath.Join(wk.importsDir(), wi.ID) }

// Notes: the folder of the notes to import: notes/ in Dir, or the zip's one
// folder in it (Root).
func (wi WaitingImport) Notes(wk *Wiki) string {
	return filepath.Join(wi.Dir(wk), "notes", filepath.FromSlash(wi.Root))
}

// clearImports: everything under .zone/imports/, at a start: what waited
// when Zonewiki stopped or crashed is gone.
func (wk *Wiki) clearImports() {
	if err := os.RemoveAll(wk.importsDir()); err != nil {
		oplog.Logf("removing the waiting imports: %v", err)
	}
}

// readWaiting: the import with that id, if it is there, whole, and not
// past its hour; else, where its import.json is there but can't be read,
// that error (none for one not there, broken or past its hour). Who asks
// for an import takes the error for none (refused); the sweep keeps the
// folder for its hour.
func (wk *Wiki) readWaiting(id string) (WaitingImport, bool, error) {
	if !waitingIDRE.MatchString(id) {
		return WaitingImport{}, false, nil
	}
	b, err := os.ReadFile(filepath.Join(wk.importsDir(), id, "import.json"))
	if errors.Is(err, os.ErrNotExist) {
		return WaitingImport{}, false, nil
	}
	if err != nil {
		return WaitingImport{}, false, err
	}
	var wi WaitingImport
	if json.Unmarshal(b, &wi) != nil || wk.Store.Now().Sub(wi.At) > importWait {
		return WaitingImport{}, false, nil
	}
	wi.ID = id
	return wi, true, nil
}

// SweepImports removes the imports past their hour, and folders without
// an import.json (an upload under way) older than that, but not those
// being imported or worked on (importjobs.go). A folder whose import.json is there but can't be read
// (readWaiting's error, or a look at it that failed) goes by the folder's
// own age too, as an upload under way: kept within the hour, said in the
// log, never taken for one past it. Every import route runs it first:
// there is no timer of its own.
func (wk *Wiki) SweepImports() {
	wk.ImportsMu.Lock()
	defer wk.ImportsMu.Unlock()
	wk.sweepImportWork()
	entries, _ := os.ReadDir(wk.importsDir())
	var unread []string
	for _, e := range entries {
		id := e.Name()
		if wk.ImportsMu.Busy[id] || wk.ImportsMu.jobs[id].running() {
			continue
		}
		_, ok, rerr := wk.readWaiting(id)
		if ok {
			continue
		}
		dir := filepath.Join(wk.importsDir(), id)
		_, err := os.Stat(filepath.Join(dir, "import.json"))
		info, ierr := e.Info()
		switch young := ierr == nil && wk.Store.Now().Sub(info.ModTime()) <= importWait; {
		case young && errors.Is(err, os.ErrNotExist):
			continue // an upload being unpacked
		case young && (rerr != nil || err != nil):
			unread = append(unread, id)
			continue
		}
		_ = os.RemoveAll(dir)
	}
	if len(unread) > 0 {
		oplog.Logf("waiting imports kept for their hour, their import.json can't be read: %s", strings.Join(unread, ", "))
	}
}

// dropImportsOf removes the user's waiting imports: one waits per user, the
// last uploaded. ImportsMu is held.
func (wk *Wiki) dropImportsOf(user access.Asker) {
	entries, _ := os.ReadDir(wk.importsDir())
	for _, e := range entries {
		if wi, ok, _ := wk.readWaiting(e.Name()); ok && !wk.ImportsMu.Busy[wi.ID] && access.UploadedBy(user, wi.User) {
			_ = os.RemoveAll(wi.Dir(wk))
		}
	}
}

// UserImport: the import id names, if it waits and is user's; another's
// answers as one that isn't there.
func (wk *Wiki) UserImport(user access.Asker, id string) (WaitingImport, bool) {
	wi, ok, _ := wk.readWaiting(id)
	if !ok || !access.UploadedBy(user, wi.User) {
		return WaitingImport{}, false
	}
	return wi, true
}

// ImportFor: what the form's Space says, from the form or the query (as /new takes
// it: for=private, for=group:<name>, private=1; and for=private:<space>,
// a private space of the user's, as New list… names it), "" for anything
// the user can't choose.
func (wk *Wiki) ImportFor(user access.Asker, who, private string) string {
	if private == "1" && who == "" {
		who = "private"
	}
	if who == "private" && wk.Access.PrivateFolder(user) != "" {
		return who
	}
	if space, ok := strings.CutPrefix(who, ImportForPrivate); ok && space != "" && wk.Access.PrivateSpaceHome(user, space) != "" {
		return who
	}
	if _, _, ok := wk.Access.GroupOffered(user, who); ok {
		return who
	}
	return ""
}

// SpaceImport: the import form's address with the space of the page slug
// chosen (/import?for=group:dev, for=private, for=private:journal), while
// slug is the home of a made or private space (the personal one too) that
// holds no page besides it, to who may write there and may choose that
// space on the form (ImportFor), shown on the page
// (view.html); "" elsewhere, and in sharing mode. Pages
// of the user's private spaces don't count as their personal space's: each
// space is asked alone.
func (wk *Wiki) SpaceImport(rq *shared.Req, slug string) string {
	ac := wk.Access
	if rq.Sharing || rq.User.Name == store.Visitor || !ac.CanWrite(rq.User, slug) {
		return ""
	}
	who, p := ac.HomeFor(slug)
	if who == "" || wk.ImportFor(rq.User, who, "") != who {
		return ""
	}
	files, unlisted, err := rq.PagesApart(wk.Shared)
	if err != nil || unlisted.Failed(slug) {
		return "" // a space that couldn't be listed tells nothing: no "no pages yet"
	}
	for _, f := range files {
		if f.Slug != slug && ac.PlaceOf(f.Slug) == p {
			return ""
		}
	}
	return "/import?for=" + url.QueryEscape(who)
}

// ImportSpace: ImportFor of the Space an upload, a new page's form or the
// address of either names, refused where the user can't choose it
// (msgImportSpaceGone: a private space gone since the form, a group left,
// another's) or only reads it (a viewer their private space): never read as
// the main space. Where a file that may say the space is theirs can't be
// read, the error of nothing written (PlacesTold, the same whichever space is
// named).
func (wk *Wiki) ImportSpace(user access.Asker, who, private string) (got string, err error) {
	wk.Access.UnderOneSet(user, func(*people.Settings) {
		got, err = wk.ImportFor(user, who, private), nil
		if group, _, ok := wk.Access.GroupOffered(user, got); ok {
			if p, _ := wk.Access.GroupPlace(group); !wk.Access.Writes(p, user) {
				got, err = "", refusal.RefuseSaid(refusal.RefusedReadOnly, wk.Access.WriteRefused(user, p))
			}
			return
		}
		if space, ok := strings.CutPrefix(got, ImportForPrivate); ok {
			if home := wk.Access.PrivateSpaceHome(user, space); !wk.Access.CanWrite(user, home) {
				got, err = "", refusal.RefuseSaid(refusal.RefusedReadOnly, wk.Access.WriteRefused(user, wk.Access.PlaceOf(home)))
			}
			return
		}
		if got != "" || who == "" && private != "1" {
			return
		}
		err = refusal.Refuse(msgImportSpaceGone)
		if strings.Contains(who, ":") && access.NewFromRE.MatchString(who) {
			if untold := wk.Access.PlacesTold(user); untold != nil {
				err = pagefiles.NothingWritten("the space couldn't be told", untold)
			}
		}
	})
	return got, err
}

// ImportForPrivate starts the Space of a private space of the user's
// besides the personal one ("private:journal").
const ImportForPrivate = "private:"

// importFolderNamed: the folder an import's name says, before its
// place: the one typed, as a slug (place.Slug), else one named
// after the zip, else imported-notes. A typed name that slugs to nothing
// (a "~" that is no private space's, a climb, "!!!") is refused quoting
// it, never the zip's folder instead.
func (wk *Wiki) importFolderNamed(typed, zip string) (string, error) {
	if typed = strings.TrimSpace(typed); typed != "" {
		if folder := place.Slug(typed); folder != "" {
			return folder, nil
		}
		return "", pages.NameUnusable(typed)
	}
	if folder := mdtext.ToSlug(strings.TrimSuffix(pagefiles.BaseName(zip), filepath.Ext(zip))); folder != "" {
		return folder, nil
	}
	return "imported-notes", nil
}

// ImportFolder: the folder an import goes into: the one typed, else one
// named after the zip, as a slug, in the place For says (as /new puts a
// page there); "" for a private space For names that the user hasn't
// (any more), which ImportOptions refuses. A typed name that slugs to
// nothing is refused (importFolderNamed).
func (wk *Wiki) ImportFolder(user access.Asker, who, typed, zip string) (string, error) {
	folder, err := wk.importFolderNamed(typed, zip)
	if err != nil {
		return "", err
	}
	g, isGroup := strings.CutPrefix(who, "group:")
	space, isPrivateSpace := strings.CutPrefix(who, ImportForPrivate)
	switch {
	case who == "":
		if own := place.MainFolder(); !strings.HasPrefix(folder+"/", own+"/") {
			folder = own + "/" + folder
		}
	case who == "private":
		if own := wk.Access.PrivateFolder(user); !strings.HasPrefix(folder+"/", own+"/") {
			folder = own + "/" + folder
		}
	case isPrivateSpace:
		// In its folder as its pages spell it (PrivateSpaceHome). A space
		// of that name gone since the form is no folder at all (""),
		// which the folder's check refuses: never the main space's.
		own := strings.TrimSuffix(wk.Access.PrivateSpaceHome(user, space), "/"+place.IndexPage)
		if space == "" || own == "" {
			return "", nil
		}
		if !strings.HasPrefix(folder+"/", own+"/") {
			folder = own + "/" + folder
		}
	case isGroup:
		if own := place.SpaceFolder(g); !strings.HasPrefix(folder+"/", own+"/") {
			folder = own + "/" + folder
		}
	}
	return folder, nil
}

// NewImportID: a waiting import's id, the name of its folder (Dir): 16
// random bytes in hex. An error only where the system has no randomness to
// give.
func NewImportID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// UnpackImport unpacks the zip into wi's notes/ (wikiarchive.Unpack,
// every name checked): what an import reads of it (importLook), at most
// importMaxEntries files and folders, none past importMaxDepth, counted
// before anything is written (count), and importUnpackRate times
// upload-max, or what the wiki has room for when that is less (what waits
// isn't counted in storage-max, so it is held to it here). A zip holding one
// folder (a vault zipped as its folder) is that folder's notes, named after
// it (importName); else named zipName. progress is told before each file how
// many of how many are written; its error ends the unpacking with it.
func (wk *Wiki) UnpackImport(wi *WaitingImport, zip string, size int64, zipName string, progress func(done, total int) error) error {
	f, err := os.Open(zip)
	if err != nil {
		return err
	}
	defer f.Close()
	max, full := wk.importRoom()
	if err := noImportRoom(max, wk.Store.CheckRoom); err != nil {
		return err
	}
	src := wikiarchive.Zip(f, size, importMaxList)
	look, err := lookIntoImport(src)
	if err != nil {
		return err
	}
	notes := filepath.Join(wi.Dir(wk), "notes")
	if err := os.Mkdir(notes, 0o700); err != nil {
		return err
	}
	src.Rewind()
	done := 0
	var stopped error
	_, err = wikiarchive.Unpack(src, notes, wikiarchive.Rules{
		Not: importNot,
		Keep: func(name []string, kind wikiarchive.Kind) (wikiarchive.Take, error) {
			if !look.takes(name, kind) {
				return wikiarchive.Take{}, nil
			}
			if kind == wikiarchive.File {
				if stopped = progress(done, look.files); stopped != nil {
					return wikiarchive.Take{}, stopped
				}
				done++
			}
			return wikiarchive.Take{Keep: true, Private: true}, nil
		},
		MaxBytes: max,
	})
	switch {
	case stopped != nil:
		return stopped
	case errors.Is(err, wikiarchive.ErrTooBig) && full:
		return refusal.RefuseAs(refusal.RefusedFull, msgImportNoRoom, store.FormatSize(max))
	case errors.Is(err, wikiarchive.ErrTooBig):
		return refusal.RefuseAs(refusal.RefusedTooLarge, msgImportUnpacksTooMuch, store.FormatSize(max))
	case err != nil:
		return zipBroken(err)
	}
	wi.Root, wi.Name = look.root, zipName
	if look.root != "" {
		wi.Name = importName(look.root, zipName, look.of.DokuWiki)
	}
	wi.Obsidian, wi.Attic = look.obsidian, look.of.Attic
	return nil
}

// importNot: what a zip that is refused isn't, in wikiarchive's refusals.
const importNot = "not a zip of notes"

// importLook: what a zip holds, by its names alone.
type importLook struct {
	root     string        // its one folder (oneFolder)
	obsidian bool          // a .obsidian/ is in the notes' folder
	of       mdimport.Look // what an import reads of the notes' folder
	files    int           // how many files are unpacked
}

// lookIntoImport goes through the zip's names, none of its files opened;
// refused where one is wrong, and where an import would unpack too much
// (count). Once for each thing asked of all of them, as what one asks rests
// on the one before, and no name is kept: a zip may hold a great many that
// aren't imported.
func lookIntoImport(src *wikiarchive.ZipSource) (l importLook, err error) {
	if l.root, err = oneFolder(src); err != nil {
		return l, err
	}
	l.of = mdimport.LookAt(func(yield func(string) bool) {
		err = eachName(src, func(name []string, kind wikiarchive.Kind) error {
			i := slices.Index(name, ".obsidian")
			l.obsidian = l.obsidian || i >= 0 && !leftOut(name[:i], kind) && strings.Join(name[:i], "/") == l.root
			if kind == wikiarchive.File && !leftOut(name, kind) && !yield(l.inRoot(name)) {
				return errors.New("the look at a zip's names ended early")
			}
			return nil
		})
	})
	if err != nil {
		return l, err
	}
	l.files, err = l.count(src)
	return l, err
}

// eachName gives see each of the zip's names from the first on, until see's
// error, which it returns; what is wrong with the zip is a refusal
// (zipBroken).
func eachName(src *wikiarchive.ZipSource, see func(name []string, kind wikiarchive.Kind) error) error {
	src.Rewind()
	var stopped error
	err := wikiarchive.Look(src, importNot, func(name []string, kind wikiarchive.Kind) error {
		stopped = see(name, kind)
		return stopped
	})
	switch {
	case stopped != nil:
		return stopped
	case errors.Is(err, wikiarchive.ErrListTooLong):
		return refusal.RefuseAs(refusal.RefusedTooLarge, msgImportListTooLong)
	case err != nil:
		return zipBroken(err)
	}
	return nil
}

// zipBroken: the refusal in wikiarchive's words of what is wrong with a zip
// (a name, a link, not a zip at all, cut off); err itself, with its path for
// the log, where it is the disk's fault and not the zip's.
func zipBroken(err error) error {
	if fault := (*fs.PathError)(nil); errors.As(err, &fault) {
		return err
	}
	return refusal.Refuse(msgImportZipBroken, err.Error())
}

// count: how many files an import unpacks of the zip; refused where it
// would unpack more than importMaxEntries of them, or make more folders than
// that, those only a file's name has too, or one past importMaxDepth.
func (l importLook) count(src *wikiarchive.ZipSource) (files int, err error) {
	taken, folders := 0, map[string]bool{}
	err = eachName(src, func(name []string, kind wikiarchive.Kind) error {
		if !l.takes(name, kind) {
			return nil
		}
		taken++
		in := name
		if kind == wikiarchive.File {
			files++
			in = in[:len(in)-1]
		}
		if len(in) > importMaxDepth {
			return refusal.RefuseAs(refusal.RefusedTooLarge, msgImportTooDeep, oplog.Printable(tasksyntax.CutRunes(strings.Join(name, "/"), 60, "…")), importMaxDepth)
		}
		// Up to the first folder known, so a folder is met once. The names
		// share in's text: the list's bytes bound them (importMaxList).
		for p := strings.Join(in, "/"); p != "" && !folders[p]; p = p[:max(strings.LastIndexByte(p, '/'), 0)] {
			folders[p] = true
		}
		if taken > importMaxEntries || len(folders) > importMaxEntries {
			// Said so it can be done: an import in parts loses the links
			// between them (each part's notes are all an import resolves).
			return refusal.RefuseAs(refusal.RefusedTooLarge, msgImportTooManyFiles, importMaxEntries)
		}
		return nil
	})
	return files, err
}

// oneFolder: the one folder all of the zip is in, what is left out aside;
// "" where there is more than one, or a file beside it.
func oneFolder(src *wikiarchive.ZipSource) (root string, err error) {
	more := false
	err = eachName(src, func(name []string, kind wikiarchive.Kind) error {
		if !leftOut(name, kind) {
			more = more || len(name) == 1 && kind == wikiarchive.File || root != "" && name[0] != root
			root = name[0]
		}
		return nil
	})
	if more {
		root = ""
	}
	return root, err
}

// inRoot: a name's path in the notes' folder.
func (l importLook) inRoot(name []string) string {
	if l.root != "" {
		name = name[1:]
	}
	return strings.Join(name, "/")
}

// takes: whether an import unpacks the entry: not what is left out of any
// zip, nor what of a DokuWiki isn't read.
func (l importLook) takes(name []string, kind wikiarchive.Kind) bool {
	return !leftOut(name, kind) && l.of.Reads(l.inRoot(name))
}

// leftOut: whether the entry is one no import unpacks: a link, a Mac's
// __MACOSX, what is in a folder a vault keeps for itself (importLeftOut).
func leftOut(name []string, kind wikiarchive.Kind) bool {
	return kind == wikiarchive.Other || len(name) > 0 && name[0] == "__MACOSX" ||
		slices.ContainsFunc(name, func(part string) bool { return importLeftOut[part] })
}

// importName: the name of an import whose zip holds the one folder root:
// root's, but a DokuWiki's data/ folder (dokuData) is named after the zip, "DokuWiki" when the zip is called data
// too: "data" says nothing of the wiki.
func importName(root, zipName string, dokuData bool) string {
	switch {
	case root != "data" || !dokuData:
		return root
	case strings.EqualFold(zipName, "data"):
		return "DokuWiki"
	}
	return zipName
}

// ConvertImport: the plan of wi's notes, made with opts (importOptions);
// refused where they are none or a link to one can't be written where
// they are imported (mdimport.NoLinkError).
func (wk *Wiki) ConvertImport(wi WaitingImport, opts mdimport.Options) (*mdimport.Plan, error) {
	opts.Name, opts.Obsidian, opts.Attic = wi.Name, wi.Obsidian, wi.Attic
	plan, err := mdimport.Convert(os.DirFS(wi.Notes(wk)), opts)
	if errors.Is(err, mdimport.ErrNoNotes) {
		return nil, refusal.Refuse(msgImportNoNotes)
	}
	if nl := (*mdimport.NoLinkError)(nil); errors.As(err, &nl) {
		return nil, refusal.Refuse(msgImportNoLink, nl.Slug)
	}
	return plan, err
}

// KeepReport: what the report of wi shows, from its plan.
func (wi *WaitingImport) KeepReport(plan *mdimport.Plan) {
	wi.Pages, wi.Files, wi.Report = len(plan.Pages), len(plan.Files), plan.Report
}

// noImportRoom: why an import with room for max bytes is refused: nil
// where max > 0; where it has none (the wiki full, or its size untold),
// check's words (CheckRoom); and where check then finds room after all
// (room made meanwhile, or a walk that couldn't tell before), that the
// room changed, try again: never a figure of no room, never "unpacked"
// with nothing.
func noImportRoom(max int64, check func(int64) error) error {
	if max > 0 {
		return nil
	}
	if err := check(1); err != nil {
		return err
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgImportRoomChanged)
}

// importRoom: the most an import may unpack, importUnpackRate times
// upload-max or the room storage-max leaves where that is less (full);
// none where the wiki's size can't be told (UsedBytes' error), so
// CheckRoom gives its words and no figure.
func (wk *Wiki) importRoom() (max int64, full bool) {
	max = wk.Store.Settings().UploadLimit() * importUnpackRate
	s := wk.Store.Settings()
	if s.StorageMax <= 0 {
		return max, false
	}
	used, err := wk.Store.UsedBytes(true)
	if err != nil {
		return 0, true
	}
	if room := s.StorageMax - used; room < max {
		return room, true
	}
	return max, false
}

// PlanSize: the bytes a plan writes, its pages and its files, as
// ImportOp counts them for room.
func PlanSize(plan *mdimport.Plan, src fs.FS) int64 {
	n := int64(len(plan.Index.Text))
	for _, p := range plan.Pages {
		n += int64(len(p.Text))
	}
	for _, f := range plan.Files {
		if st, err := fs.Stat(src, f.Src); err == nil {
			n += st.Size()
		}
	}
	return n
}
