// A source of an archive's entries: a gzipped tar or a zip.

package wikiarchive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"unicode/utf8"
)

// Tar: the entries of a gzipped tar read from r. A tar's folders, files and
// all else are its type flags; global headers are no entries.
func Tar(r io.Reader) Source { return &tarSource{r: r} }

type tarSource struct {
	r       io.Reader
	tr      *tar.Reader
	entries int
}

func (s *tarSource) Next() (Entry, error) {
	if s.tr == nil {
		zr, err := gzip.NewReader(s.r)
		if err != nil {
			return Entry{}, errFormat{"a gzipped tar", err.Error()}
		}
		s.tr = tar.NewReader(zr)
	}
	for {
		h, err := s.tr.Next()
		if err != nil && !errors.Is(err, io.EOF) && s.entries == 0 {
			// Some other file, gzipped: "cut off or damaged" would say to
			// send the same one again.
			return Entry{}, errFormat{"a gzipped tar", fmt.Sprintf("what is gzipped is no tar (%v)", err)}
		}
		if err != nil {
			return Entry{}, err
		}
		s.entries++
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		e := Entry{Name: h.Name, Kind: Other,
			Open: func() (io.ReadCloser, error) { return io.NopCloser(s.tr), nil }}
		switch h.Typeflag {
		case tar.TypeDir:
			e.Kind = Folder
		case tar.TypeReg:
			e.Kind = File
		}
		return e, nil
	}
}

// ErrListTooLong: the list of a zip's entries is longer than Zip was told
// to read.
var ErrListTooLong = errors.New("the zip's list of files is too long")

// Zip: the entries of the zip in r, size bytes long; a zip is read from its
// end, so it needs a file to seek in, not a stream. Its list of entries is
// read whole, into memory, at the first Next: at most maxList bytes of it (0:
// any number), else ErrListTooLong, whatever number of entries it states. A
// zip's links are in its mode bits, which make them Other; a name that isn't
// UTF-8 refuses the archive (a zip may hold names in an old code page, which
// no one could read back). A size its headers state is never trusted: Unpack
// counts what it writes, and a file longer than its header says is an error
// of its reader.
func Zip(r io.ReaderAt, size, maxList int64) *ZipSource {
	return &ZipSource{r: r, size: size, maxList: maxList}
}

// ZipSource: Zip's Source, which can be gone through again (Rewind).
type ZipSource struct {
	r       io.ReaderAt
	size    int64
	maxList int64
	files   []*zip.File
	next    int
	open    bool
}

// Rewind: the next entry is the first again, the list not read again.
func (s *ZipSource) Rewind() { s.next = 0 }

// listReader reads r, size bytes long, at most left bytes while a zip's list
// is read (list). A place outside r, which only the zip can name, is its end,
// not asked of r: a file's error there would read as the disk's fault.
type listReader struct {
	r    io.ReaderAt
	size int64
	list bool
	left int64
}

func (l *listReader) ReadAt(p []byte, off int64) (int, error) {
	if l.list {
		if l.left < int64(len(p)) {
			return 0, ErrListTooLong
		}
		l.left -= int64(len(p))
	}
	if off < 0 || off >= l.size {
		return 0, io.EOF
	}
	return l.r.ReadAt(p, off)
}

// listSlack: what finding a zip's list reads besides it (its end record
// looked for in the last 65 KB, buffers).
const listSlack = 128 << 10

func (s *ZipSource) Next() (Entry, error) {
	if !s.open {
		r := &listReader{r: s.r, size: s.size, list: s.maxList > 0, left: s.maxList + listSlack}
		zr, err := zip.NewReader(r, s.size)
		r.list = false // from here on it reads the files
		if errors.Is(err, ErrListTooLong) {
			return Entry{}, ErrListTooLong
		}
		if err != nil && !errors.Is(err, zip.ErrInsecurePath) { // a name leading out: nameParts says which
			if fault := (*fs.PathError)(nil); errors.As(err, &fault) {
				return Entry{}, err // the disk's, no word on the format
			}
			return Entry{}, errFormat{"a zip", err.Error()}
		}
		s.files, s.open = zr.File, true
	}
	if s.next >= len(s.files) {
		return Entry{}, io.EOF
	}
	f := s.files[s.next]
	s.next++
	if !utf8.ValidString(f.Name) {
		return Entry{}, errRefused(fmt.Sprintf("the name %s in it isn't UTF-8", shown(f.Name)))
	}
	e := Entry{Name: f.Name, Kind: Other, Open: f.Open}
	switch f.Mode().Type() {
	case fs.ModeDir:
		e.Kind = Folder
	case 0:
		e.Kind = File
	}
	return e, nil
}
