// Files served as they are: the browser code in public/ (gzipped, and kept
// by the browser under its stamp), from a folder or the copy built
// into the binary (files.go), and a file sent with its type.

package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/shared"
)

// servePublic serves the browser code (public/): files only, nothing
// outside the folder. The binary's copy goes under its stamp
// (/public/<stamp>/…, shared.PublicStamp: a hash of its files), which every
// page names (publicURL): there the browser keeps it for good without
// asking, as an update or a rollback that changes a file changes the
// stamp. Another stamp (a page opened before an update) or none (an old
// page, anything outside) gets today's file, asked for again each time
// (no-cache), never kept for good, so an old URL isn't remembered with new
// bytes; each answer's ETag is the stamp, so asking again after an update
// or a rollback gets the file, whatever the times say. From a folder
// (PublicDir), whose files change as they are edited, every answer is
// no-cache. An error (404, 500) is never kept.
//
// The vendored libraries' scripts and styles go gzipped to a browser that
// takes it (Mermaid: 5.5 MB, 1.5 MB gzipped). A release binary holds the
// big bundles only gzipped (name.gz, packed by scripts/pack-vendor.sh;
// servePacked), which keeps it small; that copy isn't served by its own
// name.
func servePublic(w http.ResponseWriter, r *http.Request) {
	name, files, current := r.PathValue("path"), shared.PublicFiles(), shared.PublicStamp()
	stamp, rest, _ := strings.Cut(name, "/")
	if isPublicStamp(stamp) {
		name = rest
	}
	w = uncachedErrors{w}
	w.Header().Set("Cache-Control", "no-cache")
	if current != "" {
		w.Header().Set("ETag", `"`+current+`"`)
		if stamp == current {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
	}
	if strings.HasPrefix(name, "vendor/") {
		switch filepath.Ext(name) {
		case ".gz":
			http.NotFound(w, r)
			return
		case ".js", ".css":
			w.Header().Set("Vary", "Accept-Encoding")
			if servePacked(w, r, files, name) || acceptsGzip(r) && serveGzipped(w, r, files, name) {
				return
			}
		}
	}
	serveFS(w, r, files, name, "")
}

// isPublicStamp: s has a stamp's form (12 hex digits, shared.PublicStamp),
// which no folder of public/ has.
func isPublicStamp(s string) bool {
	return len(s) == 12 && strings.Trim(s, "0123456789abcdef") == ""
}

// publicURL: the URL a page names public/'s file at: under the binary's
// stamp (servePublic), plain when served from a folder.
func publicURL(name string) string {
	if stamp := shared.PublicStamp(); stamp != "" {
		return "/public/" + stamp + "/" + name
	}
	return "/public/" + name
}

// uncachedErrors: an answer that is an error (a file not there, one that
// can't be read) goes without servePublic's Cache-Control and ETag, so the
// browser doesn't keep it.
type uncachedErrors struct{ http.ResponseWriter }

func (w uncachedErrors) WriteHeader(code int) {
	if code >= 400 {
		w.Header().Del("Cache-Control")
		w.Header().Del("ETag")
	}
	w.ResponseWriter.WriteHeader(code)
}

// acceptsGzip: the request's Accept-Encoding takes gzip (not with q=0).
func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			q := strings.ReplaceAll(params, " ", "")
			return q != "q=0" && q != "q=0.0" && q != "q=0.00" && q != "q=0.000"
		}
	}
	return false
}

// gzipped: the browser code's files gzipped once, by name, until the file
// changes (its time or size).
var gzipped = struct {
	sync.Mutex
	m map[string]gzipEntry
}{m: map[string]gzipEntry{}}

type gzipEntry struct {
	mtime time.Time
	size  int64
	data  []byte
}

// serveGzipped serves name from files gzipped (as serveFS, a file inside
// them); false when there is no such file, for serveFS to answer.
func serveGzipped(w http.ResponseWriter, r *http.Request, files fs.FS, name string) bool {
	if !validName(name) {
		return false
	}
	st, err := fs.Stat(files, name)
	if err != nil || st.IsDir() {
		return false
	}
	mtime := shared.ModTime(st)
	gzipped.Lock()
	e, ok := gzipped.m[name]
	gzipped.Unlock()
	if !ok || !e.mtime.Equal(mtime) || e.size != st.Size() {
		raw, err := fs.ReadFile(files, name)
		if err != nil {
			return false
		}
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		zw.Write(raw)
		zw.Close()
		e = gzipEntry{mtime, st.Size(), buf.Bytes()}
		gzipped.Lock()
		gzipped.m[name] = e
		gzipped.Unlock()
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(name)))
	w.Header().Set("Content-Encoding", "gzip")
	gzippedETag(w.Header())
	http.ServeContent(w, r, name, e.mtime, bytes.NewReader(e.data))
	return true
}

// gzippedETag gives a gzipped answer an ETag of its own (servePublic's
// with -gzip), other than the plain one's, since its bytes are others: a
// cache holding one is never told by a 304 that it is the other.
func gzippedETag(h http.Header) {
	if etag := h.Get("ETag"); etag != "" {
		h.Set("ETag", strings.TrimSuffix(etag, `"`)+`-gzip"`)
	}
}

// servePacked serves name from its gzipped copy name.gz when files hold
// only that: as stored to a browser that takes gzip, else unpacked (a copy
// that doesn't unpack: 500); false when there is no such copy (or name
// itself is there), for the caller to serve name.
func servePacked(w http.ResponseWriter, r *http.Request, files fs.FS, name string) bool {
	if !validName(name) {
		return false
	}
	if _, err := fs.Stat(files, name); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	f, err := files.Open(name + ".gz")
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		return false
	}
	content, err := readCapped(f)
	if err == nil && !acceptsGzip(r) {
		content, err = gunzip(content)
	} else if err == nil {
		w.Header().Set("Content-Encoding", "gzip")
		gzippedETag(w.Header())
	}
	if err != nil { // not kept (uncachedErrors): the next request may find it mended
		http.Error(w, "unreadable", http.StatusInternalServerError)
		return true
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(name)))
	http.ServeContent(w, r, name, shared.ModTime(st), bytes.NewReader(content))
	return true
}

// maxBundle: the most servePacked reads or unpacks of one bundle (Mermaid:
// 5.5 MB unpacked), so a damaged or crafted name.gz in a folder can't fill
// the memory.
const maxBundle = 32 << 20

// readCapped: all of r, an error past maxBundle.
func readCapped(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBundle+1))
	if err == nil && len(data) > maxBundle {
		err = errors.New("over 32 MB")
	}
	return data, err
}

// gunzip: packed unpacked; an error for one cut short, damaged or
// unpacking past maxBundle.
func gunzip(packed []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	return readCapped(zr)
}

// validName: name (slash-separated) is a path inside a folder: false for
// one that could reach outside it (.., an empty part, a NUL, a '\\', which
// Windows reads as a folder's end).
func validName(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\\x00") {
			return false
		}
	}
	return true
}

// serveFS serves name from files, a folder's (os.DirFS) or the binary's (a
// file, never a folder or anything outside it); a disposition
// ("attachment") makes it a download.
func serveFS(w http.ResponseWriter, r *http.Request, files fs.FS, name, disposition string) {
	if !validName(name) {
		http.NotFound(w, r)
		return
	}
	f, err := files.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	serveOpened(w, r, f, name, disposition, "")
}

// serveOpened serves the open file f by name and closes it (a folder is
// none: 404): a file of the binary or the checkout (serveFS), an upload
// the store opened (serveUploadFile). keptAt: where the file is kept, for an
// address that is another file to another reader, or later ("" for any
// other): it is told by an ETag of that, its time and its size, with no
// Last-Modified. By its time alone a browser would be told that the file it
// keeps, another's, still holds where this one is the older.
func serveOpened(w http.ResponseWriter, r *http.Request, f fs.File, name, disposition, keptAt string) {
	defer f.Close()
	st, err := f.Stat()
	content, seeks := f.(io.ReadSeeker) // a folder's files and the binary's all do
	if err != nil || st.IsDir() || !seeks {
		http.NotFound(w, r)
		return
	}
	if disposition != "" {
		w.Header().Set("Content-Disposition",
			mime.FormatMediaType(disposition, map[string]string{"filename": filepath.Base(name)}))
	}
	modified := shared.ModTime(st)
	if keptAt != "" {
		sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d", keptAt, modified.UnixNano(), st.Size()))
		w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
		modified = time.Time{}
	}
	http.ServeContent(w, r, name, modified, content)
}
