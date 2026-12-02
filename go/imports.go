// Importing pages in the browser (Importing pages in docs/spec/editor.md):
// a zip of a folder of markdown notes, an Obsidian vault for one, is
// uploaded (importsweb.go), unpacked into .zone/imports/<id>/ and
// converted to a plan, which the report shows; Import writes it
// (importOp), Cancel drops it. The zip itself is deleted as soon as it is
// unpacked; what was unpacked waits for its uploader alone, an hour at
// most, and nothing of it is in git or shown by any route.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"zonewiki/internal/mdimport"
	"zonewiki/internal/mdtext"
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

// importFormMax: the most the form's fields take besides the zip, in
// POST /import's body, whose cap is upload-max plus this (checks).
const importFormMax = 64 << 10

// importLeftOut: the folders of a vault an import never unpacks, with
// all in them (the converter leaves them out too: skippedDirs), and
// __MACOSX, the resource forks a Mac's zip puts beside the files.
var importLeftOut = map[string]bool{".obsidian": true, ".trash": true, ".git": true}

// waitingImport: an upload unpacked, waiting in .zone/imports/<id>/: its
// file import.json, beside the folder notes/ that holds what was unpacked.
type waitingImport struct {
	User     string    `json:"user"`     // who uploaded it, and the only one who sees it (uploadedBy)
	Folder   string    `json:"folder"`   // the folder the pages go into, checked at the upload, again at Import
	Name     string    `json:"name"`     // what was imported (the zip's one folder, else the zip): the index's title
	Root     string    `json:"root"`     // the notes' folder in notes/: "" or the zip's one folder
	Obsidian bool      `json:"obsidian"` // .obsidian/ was there, and left out
	At       time.Time `json:"at"`       // when it was uploaded
	id       string
}

var waitingIDRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (wk *Wiki) importsDir() string { return wk.statePath(importsDirName) }

func (wi waitingImport) dir(wk *Wiki) string { return filepath.Join(wk.importsDir(), wi.id) }
func (wi waitingImport) notes(wk *Wiki) string {
	return filepath.Join(wi.dir(wk), "notes", filepath.FromSlash(wi.Root))
}

// clearImports: everything under .zone/imports/, at a start: what waited
// when Zonewiki stopped or crashed is gone.
func (wk *Wiki) clearImports() {
	if err := os.RemoveAll(wk.importsDir()); err != nil {
		logf("removing the waiting imports: %v", err)
	}
}

// readWaiting: the import with that id, if it is there, whole, and not
// past its hour.
func (wk *Wiki) readWaiting(id string) (waitingImport, bool) {
	if !waitingIDRE.MatchString(id) {
		return waitingImport{}, false
	}
	b, err := os.ReadFile(filepath.Join(wk.importsDir(), id, "import.json"))
	if err != nil {
		return waitingImport{}, false
	}
	var wi waitingImport
	if json.Unmarshal(b, &wi) != nil || wk.now().Sub(wi.At) > importWait {
		return waitingImport{}, false
	}
	wi.id = id
	return wi, true
}

// sweepImports removes the imports past their hour, and folders without
// an import.json (an upload under way) older than that, but not those
// being imported. Every import route runs it first: there is no timer of
// its own.
func (wk *Wiki) sweepImports() {
	wk.importsMu.Lock()
	defer wk.importsMu.Unlock()
	entries, _ := os.ReadDir(wk.importsDir())
	for _, e := range entries {
		id := e.Name()
		if wk.importsMu.busy[id] {
			continue
		}
		if _, ok := wk.readWaiting(id); ok {
			continue
		}
		dir := filepath.Join(wk.importsDir(), id)
		_, err := os.Stat(filepath.Join(dir, "import.json"))
		if info, ierr := e.Info(); errors.Is(err, os.ErrNotExist) && ierr == nil && wk.now().Sub(info.ModTime()) <= importWait {
			continue // an upload being unpacked
		}
		_ = os.RemoveAll(dir)
	}
}

// dropImportsOf removes the user's waiting imports but keep: one waits
// per user, the last uploaded.
func (wk *Wiki) dropImportsOf(user asker, keep string) {
	wk.importsMu.Lock()
	defer wk.importsMu.Unlock()
	entries, _ := os.ReadDir(wk.importsDir())
	for _, e := range entries {
		if wi, ok := wk.readWaiting(e.Name()); ok && wi.id != keep && !wk.importsMu.busy[wi.id] && uploadedBy(user, wi.User) {
			_ = os.RemoveAll(wi.dir(wk))
		}
	}
}

// userImport: the import id names, if it waits and is user's; another's
// answers as one that isn't there.
func (wk *Wiki) userImport(user asker, id string) (waitingImport, bool) {
	wi, ok := wk.readWaiting(id)
	if !ok || !uploadedBy(user, wi.User) {
		return waitingImport{}, false
	}
	return wi, true
}

// importFor: what For says, from the form or the query (as /new takes
// it: for=private, for=group:<name>, private=1), "" for anything the
// user can't choose.
func (wk *Wiki) importFor(user asker, who, private string) string {
	if private == "1" && who == "" {
		who = "private"
	}
	if who == "private" && wk.privateFolder(user) != "" {
		return who
	}
	if _, _, ok := wk.groupOffered(user, who); ok {
		return who
	}
	return ""
}

// importFolder: the folder an import goes into: the one typed, else one
// named after the zip, as a slug, in the place For says (as /new puts a
// page there), "" when there is no name to make one of.
func (wk *Wiki) importFolder(user asker, who, typed, zip string) string {
	folder := mdtext.ToSlug(typed)
	if folder == "" {
		folder = mdtext.ToSlug(strings.TrimSuffix(baseName(zip), filepath.Ext(zip)))
	}
	if folder == "" {
		folder = "imported-notes"
	}
	switch g, isGroup := strings.CutPrefix(who, "group:"); {
	case who == "private":
		if own := wk.privateFolder(user); !strings.HasPrefix(folder+"/", own+"/") {
			folder = own + "/" + folder
		}
	case isGroup:
		if own := groupFolder(g); !strings.HasPrefix(folder+"/", own+"/") {
			folder = own + "/" + folder
		}
	}
	return folder
}

func newImportID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// unpackImport unpacks the zip into wi's notes/ (wikiarchive.Unpack,
// every name checked): the notes and files, not the folders a vault
// keeps for itself (importLeftOut, though whether .obsidian/ was there is
// noted) nor links; at most importMaxEntries entries and importUnpackRate
// times upload-max, or what the wiki has room for when that is less (what
// waits isn't counted in storage-max, so it is held to it here). A zip
// holding one folder (a vault zipped as its folder) is that folder's
// notes, named after it; else named zipName.
func (wk *Wiki) unpackImport(wi *waitingImport, zip string, size int64, zipName string) error {
	f, err := os.Open(zip)
	if err != nil {
		return err
	}
	defer f.Close()
	max, full := wk.settings().uploadMax()*importUnpackRate, false
	if s := wk.settings(); s.StorageMax > 0 {
		if room := s.StorageMax - wk.usedBytes(true); room < max {
			max, full = room, true
		}
	}
	if max <= 0 {
		return wk.checkRoom(1) // the wiki is full: its words
	}
	obsidian := map[string]bool{}
	notes := filepath.Join(wi.dir(wk), "notes")
	if err := os.Mkdir(notes, 0o700); err != nil {
		return err
	}
	_, err = wikiarchive.Unpack(wikiarchive.Zip(f, size), notes, wikiarchive.Rules{
		Not: "not a zip of notes",
		Keep: func(name []string, kind wikiarchive.Kind) (wikiarchive.Take, error) {
			if name[0] == "__MACOSX" || kind == wikiarchive.Other {
				return wikiarchive.Take{}, nil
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
		},
		MaxBytes:   max,
		MaxEntries: importMaxEntries,
	})
	var tooMany *wikiarchive.TooManyError
	switch {
	case errors.As(err, &tooMany):
		// Said so it can be done: an import in parts loses the links
		// between them (each part's notes are all an import resolves).
		return refuseAs(refusedTooLarge, msgImportTooManyFiles, tooMany.Max)
	case errors.Is(err, wikiarchive.ErrTooBig) && full:
		return refuseAs(refusedFull, msgImportNoRoom, formatSize(max))
	case errors.Is(err, wikiarchive.ErrTooBig):
		return refuseAs(refusedTooLarge, msgImportUnpacksTooMuch, formatSize(max))
	case err != nil:
		// Unpack's words: what is wrong with the archive (a name, a
		// link, not a zip at all, cut off).
		return refuse(msgImportZipBroken, err.Error())
	}
	wi.Name = zipName
	if entries, err := os.ReadDir(notes); err == nil && len(entries) == 1 && entries[0].IsDir() {
		wi.Root, wi.Name = entries[0].Name(), entries[0].Name()
	}
	wi.Obsidian = obsidian[wi.Root]
	return nil
}

// convertImport: the plan of wi's notes, made with opts (importOptions).
func (wk *Wiki) convertImport(wi waitingImport, opts mdimport.Options) (*mdimport.Plan, error) {
	opts.Name, opts.Obsidian = wi.Name, wi.Obsidian
	plan, err := mdimport.Convert(os.DirFS(wi.notes(wk)), opts)
	if errors.Is(err, mdimport.ErrNoNotes) {
		return nil, refuse(msgImportNoNotes)
	}
	return plan, err
}

// planSize: the bytes a plan writes, its pages and its files, as
// importOp counts them for room.
func planSize(plan *mdimport.Plan, src fs.FS) int64 {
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
