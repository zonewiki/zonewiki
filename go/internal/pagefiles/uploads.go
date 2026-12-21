// Upload names, their media types and links; where uploads are kept and
// who may write them is package wiki's uploads.go.

package pagefiles

import (
	"mime"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// UnsavedFile: an upload folder of a task not yet saved: who uploaded to
// it (By) and when (At), as unsaved-files.json keeps it.
type UnsavedFile struct {
	By string `json:"by"`
	At string `json:"at"`
}

// UnsavedKept: how long a folder stays its uploader's without a task.
const UnsavedKept = 30 * 24 * time.Hour

// UploadRel: file in a place's uploads under the layout l, as its path
// in the wiki ("spaces/dev/_assets/a.png", under SpaceStores
// "dev/_assets/a.png"), and as its address: a task's files' at the wiki's
// top whichever space keeps them (keptRel says where), under SpaceStores
// none (its files' one rel is their owner's, KeptFolder); "" for no
// one's, which keeps none.
func UploadRel(l place.StoreLayout, p place.Place, file string) string {
	folder, ok := l.Uploads(p)
	if !ok {
		return "" // no one's: it keeps no uploads
	}
	return folder + "/" + file
}

// UploadURL: the URL of file in a place's uploads, as a markdown link takes
// it: percent-encoded (mdtext.PathURL), since a space in a link's target ends the
// link and a bracket may ("My Deck (v2).pdf"); a personal space's by its
// name (/spaces/~alice/_assets/…, AddressFolder), where it is kept in
// spaces/~/alice/_assets/. "" for no one's, which keeps none. It builds
// the older form, which the writers keep until 6c moves them to the
// /uploads/ form (UploadAddressURL).
func UploadURL(p place.Place, file string) string {
	folder, ok := p.AddressFolder()
	if !ok || p.WikiGuide() {
		return "" // no one's: it keeps no uploads; the guide's are the main space's (UploadPlace)
	}
	parts := []string{"_assets", file}
	if folder != "" { // the main space's address: /_assets/…
		parts = append(strings.Split(folder, "/"), parts...)
	}
	return mdtext.PathURL(parts...)
}

// PageUploadURLIn: the link the text of page (a page's slug or rel as the
// layout l keeps it, as UploadHref takes it) is given to file in p's
// uploads, p being where UploadPlace keeps page's uploads: relative from
// the page's file (UploadHref) where page is one of p's, so the space's
// folder read as files shows it too; else UploadURL's address (no page, a
// task's file, a page UploadHref can't write a link from). Built from p
// and the name alone, so it names no other place's file.
func PageUploadURLIn(l place.StoreLayout, p place.Place, page, file string) string {
	if href, ok := UploadHref(l, p, strings.Trim(page, "/"), file); ok {
		return href
	}
	return UploadURL(p, file)
}

// UploadAddressURL: the address file in a place's uploads is served under
// (place.UploadsPrefix), built from the place alone: /uploads/main/<file>
// for the main space and the wiki's guide (whose uploads are the main
// space's, UploadPlace), /uploads/dev/<file>, /uploads/~alice/<file>,
// /uploads/~alice/journal/<file>, a task's /uploads/_tasks/<id>/<file>;
// percent-encoded as UploadURL. "" for no one's, which keeps none.
func UploadAddressURL(p place.Place, file string) string {
	if p.WikiGuide() {
		p = place.Everyone()
	}
	space, ok := p.UploadsSpace()
	if !ok {
		return "" // no one's: it keeps no uploads
	}
	return strings.TrimSuffix(place.UploadsPrefix, "/") + mdtext.PathURL(append(strings.Split(space, "/"), file)...)
}

// EncodeUploadLinks: text with the links to uploads that are written with
// the file's name as it is, spaces and all (place.SpacedUploadLinks: an
// address or a link relative to the page; a name it can't tell from the
// text around it where exists says its file is there), percent-encoded,
// so they are links (code aside). The text on disk stays as written.
func EncodeUploadLinks(text string, exists func(target string) bool) string {
	if !strings.Contains(text, "_assets/") {
		return text
	}
	masked, stash := mdtext.MaskCode(text)
	var b strings.Builder
	at := 0
	for _, l := range place.SpacedUploadLinks(masked, exists) {
		t := masked[l.Start:l.End]
		if !strings.Contains(t, " ") {
			continue
		}
		target, err := url.PathUnescape(t) // what is encoded already stays so
		if err != nil {
			target = t
		}
		b.WriteString(masked[at:l.Start])
		b.WriteString(mdtext.PathURL(target)[1:])
		at = l.End
	}
	if at == 0 {
		return text
	}
	b.WriteString(masked[at:])
	return mdtext.UnmaskCode(b.String(), stash)
}

// MediaType is a file name's media type without parameters
// ("application/octet-stream" when unknown).
func MediaType(name string) string {
	t, _, err := mime.ParseMediaType(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))))
	if err != nil || t == "" {
		return "application/octet-stream"
	}
	return t
}

// Types Go may not know without the system's mime.types (the container has
// none), so uploads of them are shown inline.
func init() {
	for ext, t := range map[string]string{
		".txt": "text/plain; charset=utf-8", ".bmp": "image/bmp", ".ico": "image/vnd.microsoft.icon",
		".tif": "image/tiff", ".tiff": "image/tiff", ".heic": "image/heic",
		".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".ogg": "audio/ogg", ".oga": "audio/ogg",
		".opus": "audio/opus", ".wav": "audio/x-wav", ".flac": "audio/flac", ".aac": "audio/aac",
		".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
		".mkv": "video/x-matroska", ".ogv": "video/ogg", ".md": "text/markdown",
	} {
		_ = mime.AddExtensionType(ext, t)
	}
}

// uploadExts: the extensions of common pasted types, where the system's
// table has several (or none).
var uploadExts = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif",
	"image/webp": ".webp", "image/svg+xml": ".svg", "text/plain": ".txt"}

// UploadExt is the extension for a media type (".bin" when unknown): what
// a pasted file without a name is saved as.
func UploadExt(mimeType string) string {
	t, _, _ := mime.ParseMediaType(mimeType)
	if ext, ok := uploadExts[t]; ok {
		return ext
	}
	if exts, _ := mime.ExtensionsByType(t); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// UploadName: the name an upload is kept under, from the one it came with:
// its last part, if it is a name an upload can have (UploadNamed). "" for
// none.
func UploadName(name string) string {
	if name = BaseName(strings.TrimSpace(name)); !UploadNamed(name) {
		return ""
	}
	return name
}

// UploadFolderPart: part may be what an uploads' folder has for a "*" of
// place.UploadFolderGlobs (a space's, a user's, a task's id, a private
// space's): a name a page's folder may have (PagePart, no refused rune, no
// leading "_", "." or '"'; place.UploadIn refuses a "~" there itself).
// The one check of the wiki's file rule (access's fileOK) and the stores'
// tests' (storagetest.Rules) for such a part.
func UploadFolderPart(part string) bool {
	return part != "" && PagePart(part) && !strings.ContainsFunc(part, mdtext.BadNameRune) &&
		!strings.HasPrefix(part, "_") && !strings.HasPrefix(part, ".") && !strings.HasPrefix(part, `"`)
}

// UploadNamed: name is one an upload can have (UploadPath): one plain
// part, no '/' nor '\\' nor NUL, no line break or other control
// character (as a page's name: SafePath), not a dot file ("..", ".git"
// and friends), no end in '.' or ' ' and no device's name (plainPart),
// and no name a store keeps for itself in a space's folder as any file
// system reads it (storage.NameRules.CleanRel: GIT~1, .git's short name),
// which the store would refuse at its place, a question of it read as
// nothing there. A ':' stays: screenshots are named by the time, and
// Zonewiki runs on no system that minds.
func UploadNamed(name string) bool {
	return name != "" && !strings.ContainsAny(name, "/\\\x00") && !strings.ContainsFunc(name, mdtext.BadNameRune) &&
		!strings.HasPrefix(name, ".") && plainPart(name) && storage.NameRules{BelowTop: true}.CleanRel(name)
}

// BaseName is a slash-separated path's last part ("" for ".").
func BaseName(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	if p == "." {
		return ""
	}
	return p
}

// Suffix is a file name's extension: "" for
// ".bashrc", "." for "name.".
func Suffix(name string) string {
	i := strings.LastIndex(name, ".")
	if i <= 0 || strings.Trim(name, ".") == "" {
		return ""
	}
	return name[i:]
}
