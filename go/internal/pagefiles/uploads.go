// Upload names, their media types and links, and how a folder of files
// moves or mends into another (moveFilesInto); where uploads are kept and
// who may write them is package wiki's uploads.go.

package pagefiles

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
)

// UnsavedFile: an upload folder of a task not yet saved: who uploaded to
// it (By) and when (At), as unsaved-files.json keeps it.
type UnsavedFile struct {
	By string `json:"by"`
	At string `json:"at"`
}

// UnsavedKept: how long a folder stays its uploader's without a task.
const UnsavedKept = 30 * 24 * time.Hour

// MoveInto moves the files of the folder src into dest: each copied there
// first (over one of that name: while a file is in src, src's is the one
// that counts), and only once all are, taken away from src, its emptied
// folders with them; a copy that fails takes back the copies made, so the
// files stay whole where they were. A kill on the way leaves every file
// whole in src, and the next move ends it. Not a link (a symlink made on
// the host, which could lead to another's file): it stays, and is said in
// the error.
func MoveInto(src, dest string) error { return moveFilesInto(src, dest, false) }

// MendInto: MoveInto, but where dest has a file of that name, dest's
// stays as it is (MendTaskFiles: the task's own, which may be newer, an
// upload made after a carry was cut off): src's is copied beside it under
// the first free name (report-2.txt, report-3.txt …: mendTarget), unless
// that file already holds the same bytes, so no file is lost and each is
// committed where it lies then.
func MendInto(src, dest string) error { return moveFilesInto(src, dest, true) }

// moveFilesInto: MoveInto, with MendInto's rule where keepDest.
func moveFilesInto(src, dest string, keepDest bool) error {
	if filepath.Clean(src) == filepath.Clean(dest) {
		return nil
	}
	var dirs, files, left, made []string
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			dirs = append(dirs, p)
		case d.Type().IsRegular():
			files = append(files, p)
		default:
			rel, _ := filepath.Rel(src, p)
			left = append(left, filepath.ToSlash(rel))
		}
		return nil
	})
	for _, p := range files {
		if err != nil {
			break
		}
		rel, _ := filepath.Rel(src, p)
		to, copies := filepath.Join(dest, rel), true
		if keepDest {
			to, copies = mendTarget(p, to)
		}
		if !copies {
			continue
		}
		_, there := os.Lstat(to)
		if err = copyFile(p, to); err == nil && there != nil {
			made = append(made, to)
		}
	}
	if err != nil {
		for _, p := range made {
			_ = os.Remove(p)
		}
		return err
	}
	for _, p := range files {
		if err := os.Remove(p); err != nil {
			return err
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i]) // fails where something is left
	}
	if len(left) > 0 {
		return fmt.Errorf("%s holds what is no file: %s", src, strings.Join(left, ", "))
	}
	return nil
}

// mendTarget: where MendInto copies the file p whose name in dest is to:
// to itself where nothing is there; nowhere (copies false) where a file
// there holds the same bytes; else the first name beside it (report-2.txt,
// report-3.txt …) that is free or holds those bytes (a mend cut off
// half-way copied it there already).
func mendTarget(p, to string) (string, bool) {
	ext := Suffix(filepath.Base(to))
	stem := strings.TrimSuffix(to, ext)
	for n := 1; ; n++ {
		at := to
		if n > 1 {
			at = stem + "-" + strconv.Itoa(n) + ext
		}
		st, err := os.Lstat(at)
		if err != nil {
			return at, true
		}
		if st.Mode().IsRegular() && SameBytes(p, at) {
			return at, false
		}
	}
}

// SameBytes: the files a and b hold the same bytes (false where either
// can't be read), read side by side a piece at a time, neither held whole:
// a task's files taken along, a page's uploads (uploadCopyOf).
func SameBytes(a, b string) bool {
	sa, errA := os.Stat(a)
	sb, errB := os.Stat(b)
	if errA != nil || errB != nil || sa.Size() != sb.Size() {
		return false
	}
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer func() { _ = fa.Close() }()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer func() { _ = fb.Close() }()
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, errA := io.ReadFull(fa, ba)
		nb, errB := io.ReadFull(fb, bb)
		if na != nb || !bytes.Equal(ba[:na], bb[:nb]) {
			return false
		}
		endA := errA == io.EOF || errA == io.ErrUnexpectedEOF
		endB := errB == io.EOF || errB == io.ErrUnexpectedEOF
		if errA != nil || errB != nil {
			return endA && endB
		}
	}
}

// copyFile copies the file src to dest (its folders made), over a file
// there.
func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dest), 0o777); err != nil {
		return err
	}
	if st, err := os.Lstat(dest); err == nil && !st.Mode().IsRegular() {
		return fmt.Errorf("%s is there and no file", dest)
	}
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	return errors.Join(err, out.Close())
}

// UploadRel: file in a place's uploads, as its path in the wiki
// ("spaces/dev/_assets/a.png"), and as its address: a task's files' at the
// wiki's top whichever space keeps them (keptRel says where); "" for no
// one's, which keeps none.
func UploadRel(p place.Place, file string) string {
	folder, ok := p.Uploads()
	if !ok {
		return "" // no one's: it keeps no uploads
	}
	return folder + "/" + file
}

// UploadURL: the URL of file in a place's uploads, as a markdown link takes
// it: percent-encoded (mdtext.PathURL), since a space in a link's target ends the
// link and a bracket may ("My Deck (v2).pdf"); a personal space's by its
// name (/spaces/~alice/_assets/…, AddressFolder), where it is kept in
// spaces/~/alice/_assets/. "" for no one's, which keeps none.
func UploadURL(p place.Place, file string) string {
	if UploadRel(p, file) == "" {
		return "" // no one's: it keeps no uploads
	}
	if p.Shared() {
		return mdtext.PathURL("_assets", file)
	}
	return mdtext.PathURL(append(strings.Split(p.AddressFolder(), "/"), "_assets", file)...)
}

// EncodeUploadLinks: text with the links to uploads that are written with
// the file's name as it is, spaces and all (SpacedUploadRE), percent-encoded,
// so they are links (code aside). The text on disk stays as written.
func EncodeUploadLinks(text string) string {
	if !strings.Contains(text, "_assets/") {
		return text
	}
	masked, stash := mdtext.MaskCode(text)
	fixed := place.SpacedUploadRE.ReplaceAllStringFunc(masked, func(m string) string {
		g := place.SpacedUploadRE.FindStringSubmatch(m)
		if !strings.Contains(g[2], " ") {
			return m
		}
		target, err := url.PathUnescape(g[2]) // what is encoded already stays so
		if err != nil {
			target = g[2]
		}
		return g[1] + mdtext.PathURL(target)[1:] + g[3]
	})
	if fixed == masked {
		return text
	}
	return mdtext.UnmaskCode(fixed, stash)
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
// and friends), no end in '.' or ' ' and no device's name (plainPart). A ':'
// stays: screenshots are named by the time, and Zonewiki runs on no system
// that minds.
func UploadNamed(name string) bool {
	return name != "" && !strings.ContainsAny(name, "/\\\x00") && !strings.ContainsFunc(name, mdtext.BadNameRune) &&
		!strings.HasPrefix(name, ".") && plainPart(name)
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
