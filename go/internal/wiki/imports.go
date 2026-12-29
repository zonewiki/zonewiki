// Importing pages in the browser (Importing pages in docs/spec/editor.md):
// a zip of a folder of markdown notes (an Obsidian vault for one) or of a
// DokuWiki is uploaded (importsweb.go), unpacked into .zone/imports/<id>/ and
// converted to a plan, which the report shows; Import writes it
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

	"zonewiki/internal/mdimport"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/wikiarchive"
)

// importsDirName: the waiting imports, in .zone/.
const importsDirName = "imports"

// importWait: how long an import waits for Import or Cancel.
var importWait = time.Hour

// What an upload may unpack to: entries, kept or not, and bytes, as so
// many times upload-max. Measured (tests/bench_import.py): an import of
// 20,000 entries takes some 30 s and 350 MB on a desktop, several times
// longer on a NAS, which a proxy's timeout may cut short (the import
// goes on); fewer would split big vaults, whose links between the parts
// an import can't keep. Pictures unpack to 1.2 times the zip, a vault of
// text alone to 3 or 4: four times holds that and stops a zip bomb.
const (
	importMaxEntries = 20000
	importUnpackRate = 4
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
// being imported. A folder whose import.json is there but can't be read
// (readWaiting's error, or a look at it that failed) goes by the folder's
// own age too, as an upload under way: kept within the hour, said in the
// log, never taken for one past it. Every import route runs it first:
// there is no timer of its own.
func (wk *Wiki) SweepImports() {
	wk.ImportsMu.Lock()
	defer wk.ImportsMu.Unlock()
	entries, _ := os.ReadDir(wk.importsDir())
	var unread []string
	for _, e := range entries {
		id := e.Name()
		if wk.ImportsMu.Busy[id] {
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

// DropImportsOf removes the user's waiting imports but keep: one waits
// per user, the last uploaded.
func (wk *Wiki) DropImportsOf(user access.Asker, keep string) {
	wk.ImportsMu.Lock()
	defer wk.ImportsMu.Unlock()
	entries, _ := os.ReadDir(wk.importsDir())
	for _, e := range entries {
		if wi, ok, _ := wk.readWaiting(e.Name()); ok && wi.ID != keep && !wk.ImportsMu.Busy[wi.ID] && access.UploadedBy(user, wi.User) {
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
// every name checked): the notes and files, not the folders a vault
// keeps for itself (importLeftOut, though whether .obsidian/ was there is
// noted) nor links; at most importMaxEntries entries and importUnpackRate
// times upload-max, or what the wiki has room for when that is less (what
// waits isn't counted in storage-max, so it is held to it here). A zip
// holding one folder (a vault zipped as its folder) is that folder's
// notes, named after it (importName); else named zipName.
func (wk *Wiki) UnpackImport(wi *WaitingImport, zip string, size int64, zipName string) error {
	f, err := os.Open(zip)
	if err != nil {
		return err
	}
	defer f.Close()
	max, full := wk.importRoom()
	if err := noImportRoom(max, wk.Store.CheckRoom); err != nil {
		return err
	}
	obsidian, dokuData := map[string]bool{}, map[string]bool{}
	notes := filepath.Join(wi.Dir(wk), "notes")
	if err := os.Mkdir(notes, 0o700); err != nil {
		return err
	}
	_, err = wikiarchive.Unpack(wikiarchive.Zip(f, size), notes, wikiarchive.Rules{
		Not:        "not a zip of notes",
		Keep:       importKeep(obsidian, dokuData),
		MaxBytes:   max,
		MaxEntries: importMaxEntries,
	})
	var tooMany *wikiarchive.TooManyError
	switch {
	case errors.As(err, &tooMany):
		// Said so it can be done: an import in parts loses the links
		// between them (each part's notes are all an import resolves).
		return refusal.RefuseAs(refusal.RefusedTooLarge, msgImportTooManyFiles, tooMany.Max)
	case errors.Is(err, wikiarchive.ErrTooBig) && full:
		return refusal.RefuseAs(refusal.RefusedFull, msgImportNoRoom, store.FormatSize(max))
	case errors.Is(err, wikiarchive.ErrTooBig):
		return refusal.RefuseAs(refusal.RefusedTooLarge, msgImportUnpacksTooMuch, store.FormatSize(max))
	case err != nil:
		// Unpack's words: what is wrong with the archive (a name, a
		// link, not a zip at all, cut off).
		return refusal.Refuse(msgImportZipBroken, err.Error())
	}
	wi.Name = zipName
	if entries, err := os.ReadDir(notes); err == nil && len(entries) == 1 && entries[0].IsDir() {
		wi.Root = entries[0].Name()
		wi.Name = importName(wi.Root, zipName, dokuData[wi.Root])
	}
	wi.Obsidian = obsidian[wi.Root]
	return nil
}

// importKeep: what an import unpacks of a zip: the notes and files, not
// the folders a vault keeps for itself (importLeftOut) nor links. It
// notes the folders a .obsidian/ is in (obsidian) and those holding a
// DokuWiki's pages/ with a .txt page (dokuData).
func importKeep(obsidian, dokuData map[string]bool) func([]string, wikiarchive.Kind) (wikiarchive.Take, error) {
	return func(name []string, kind wikiarchive.Kind) (wikiarchive.Take, error) {
		if name[0] == "__MACOSX" || kind == wikiarchive.Other {
			return wikiarchive.Take{}, nil
		}
		if len(name) > 2 && name[1] == "pages" && strings.HasSuffix(name[len(name)-1], ".txt") {
			dokuData[name[0]] = true
		}
		for i, part := range name {
			if importLeftOut[part] {
				if part == ".obsidian" {
					obsidian[strings.Join(name[:i], "/")] = true
				}
				return wikiarchive.Take{}, nil
			}
		}
		return wikiarchive.Take{Keep: true, Private: true}, nil
	}
}

// importName: the name of an import whose zip holds the one folder root:
// root's, but a DokuWiki's data/ folder (dokuData: a .txt page in its
// pages/) is named after the zip, "DokuWiki" when the zip is called data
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
	opts.Name, opts.Obsidian = wi.Name, wi.Obsidian
	plan, err := mdimport.Convert(os.DirFS(wi.Notes(wk)), opts)
	if errors.Is(err, mdimport.ErrNoNotes) {
		return nil, refusal.Refuse(msgImportNoNotes)
	}
	if nl := (*mdimport.NoLinkError)(nil); errors.As(err, &nl) {
		return nil, refusal.Refuse(msgImportNoLink, nl.Slug)
	}
	return plan, err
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
