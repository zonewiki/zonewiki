package wikiarchive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// zipEntry: one entry of a hand-made zip.
type zipEntry struct {
	name, body string
	mode       fs.FileMode // 0: a file (a name ending in / is a folder)
	says       int         // the size its header says, when it lies (0: the truth)
	unix       uint32      // the Unix mode its header says, raw (0: mode's)
	at         int64       // where the list says it lies, when it lies (0: the truth)
}

func zipArchive(t *testing.T, entries ...zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Store}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		if e.unix != 0 {
			h.CreatorVersion, h.ExternalAttrs = 3<<8, e.unix<<16 // made on Unix, with this mode
		}
		if e.says != 0 {
			// Written raw, so the header says what it is told.
			h.CRC32 = crc32.ChecksumIEEE([]byte(e.body))
			h.CompressedSize64, h.UncompressedSize64 = uint64(len(e.body)), uint64(e.says)
			w, err := zw.CreateRaw(h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(w, e.body); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if e.at != 0 {
			h.Extra = binary.LittleEndian.AppendUint64([]byte{1, 0, 8, 0}, uint64(e.at)) // zip64's
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, e.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	list := 0
	for _, e := range entries {
		list += bytes.Index(b[list:], []byte("PK\x01\x02"))
		if e.at != 0 {
			copy(b[list+42:], "\xff\xff\xff\xff") // its place: zip64's
		}
		list += 4
	}
	return b
}

// hostile: an archive a source refuses, as one of tar's entries and one of
// zip's; one of the two left out is a trap the other format hasn't.
type hostile struct {
	tar  []entry
	zip  []zipEntry
	want string // in the refusal; "" for any
}

func file(name string) (entry, zipEntry) {
	return entry{name: name, body: "x"}, zipEntry{name: name, body: "x"}
}

func badName(name string) hostile {
	te, ze := file(name)
	return hostile{tar: []entry{te}, zip: []zipEntry{ze}, want: "the name"}
}

func hostiles() map[string]hostile {
	big := strings.Repeat("x", 4096)
	return map[string]hostile{
		"a name that leads out":       badName("../x"),
		"a name that leads out later": badName("notes/../../x"),
		"a name from the root":        badName("/etc/passwd"),
		"a backslash":                 badName(`notes\..\x`),
		"a control character":         badName("a\x07b"),
		"a delete character":          badName("a\x7fb"),
		"an empty part":               badName("notes//x"),
		"a dot":                       badName("notes/./x"),
		"a symlink": {
			tar:  []entry{{name: "link", kind: tar.TypeSymlink, link: "/etc/passwd"}},
			zip:  []zipEntry{{name: "link", body: "/etc/passwd", mode: fs.ModeSymlink | 0o777}},
			want: "a link or a device"},
		"a symlink named as a folder": {
			zip:  []zipEntry{{name: "link/", unix: 0o120777}}, // S_IFLNK
			want: "a link or a device"},
		"a hard link": {
			tar:  []entry{{name: "a", body: "x"}, {name: "b", kind: tar.TypeLink, link: "a"}},
			want: "a link or a device"},
		"a device": {
			tar:  []entry{{name: "dev", kind: tar.TypeChar}},
			zip:  []zipEntry{{name: "dev", mode: fs.ModeDevice | fs.ModeCharDevice | 0o666}},
			want: "a link or a device"},
		"a pipe": {
			tar:  []entry{{name: "fifo", kind: tar.TypeFifo}},
			zip:  []zipEntry{{name: "fifo", mode: fs.ModeNamedPipe | 0o666}},
			want: "a link or a device"},
		"a file twice": {
			tar:  []entry{{name: "a", body: "x"}, {name: "a", body: "y"}},
			zip:  []zipEntry{{name: "a", body: "x"}, {name: "a", body: "y"}},
			want: "twice"},
		"a file, then a folder of its name": {
			tar:  []entry{{name: "a", body: "x"}, {name: "a/", kind: tar.TypeDir}},
			zip:  []zipEntry{{name: "a", body: "x"}, {name: "a/"}},
			want: "both a file and a folder"},
		"a folder, then a file of its name": {
			tar:  []entry{{name: "a/", kind: tar.TypeDir}, {name: "a", body: "x"}},
			zip:  []zipEntry{{name: "a/"}, {name: "a", body: "x"}},
			want: "both a file and a folder"},
		"a path through a file": {
			tar:  []entry{{name: "a", body: "x"}, {name: "a/b", body: "x"}},
			zip:  []zipEntry{{name: "a", body: "x"}, {name: "a/b", body: "x"}},
			want: "both a file and a folder"},
		"a name longer than a file's may be": {
			tar:  []entry{{name: "n/" + big[:300], body: "x"}},
			zip:  []zipEntry{{name: "n/" + big[:300], body: "x"}},
			want: `"n/` + big[:198] + `…" in it can't be written here: `},
		"a folder with a name too long": {
			tar:  []entry{{name: big[:300] + "/", kind: tar.TypeDir}},
			zip:  []zipEntry{{name: big[:300] + "/"}},
			want: `"` + big[:200] + `…" in it can't be written here: `},
		"a name that turns the text, twice": {
			tar:  []entry{{name: "a\u202e\u0645\u06cc\u200c", body: "x"}, {name: "a\u202e\u0645\u06cc\u200c", body: "y"}},
			zip:  []zipEntry{{name: "a\u202e\u0645\u06cc\u200c", body: "x"}, {name: "a\u202e\u0645\u06cc\u200c", body: "y"}},
			want: `it holds "a\u202e` + "\u0645\u06cc\u200c\" twice"}, // Persian and its joiner stay
		"a name that breaks the line": {
			tar:  []entry{{name: "a\n\tb", body: "x"}},
			zip:  []zipEntry{{name: "a\n\tb", body: "x"}},
			want: `the name "a\n\tb" in it`},
		"a link whose name turns the text": {
			tar:  []entry{{name: "a\u202eb", kind: tar.TypeSymlink, link: "/etc"}},
			zip:  []zipEntry{{name: "a\u202eb", body: "/etc", mode: fs.ModeSymlink | 0o777}},
			want: `"a\u202eb" is a link or a device`},
		"past the budget": {
			tar:  []entry{{name: "a", body: big}},
			zip:  []zipEntry{{name: "a", body: big}},
			want: ErrTooBig.Error()},
		"past the budget in two files": {
			tar:  []entry{{name: "a", body: big[:600]}, {name: "b", body: big[:600]}},
			zip:  []zipEntry{{name: "a", body: big[:600]}, {name: "b", body: big[:600]}},
			want: ErrTooBig.Error()},
		"a size its header understates": {
			zip:  []zipEntry{{name: "a", body: big, says: 10}},
			want: "can't be unpacked"},
		"a place before the archive": {
			zip:  []zipEntry{{name: "a", body: "x", at: -5}},
			want: "can't be unpacked"},
		"a place past the archive": {
			zip:  []zipEntry{{name: "a", body: "x", at: math.MaxInt64}},
			want: "can't be unpacked"},
		"a name that isn't UTF-8": {
			zip:  []zipEntry{{name: "caf\xe9.md", body: "x"}},
			want: "isn't UTF-8"},
	}
}

func everything(name []string, kind Kind) (Take, error) { return Take{Keep: true}, nil }

func TestUnpackRefuses(t *testing.T) {
	for name, h := range hostiles() {
		for _, source := range []string{"tar", "zip"} {
			var src Source
			switch {
			case source == "tar" && h.tar != nil:
				src = Tar(bytes.NewReader(archive(t, h.tar...)))
			case source == "zip" && h.zip != nil:
				b := zipArchive(t, h.zip...)
				path := filepath.Join(t.TempDir(), "a.zip") // a file, whose errors have its path
				if err := os.WriteFile(path, b, 0o600); err != nil {
					t.Fatal(err)
				}
				f, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				src = Zip(f, int64(len(b)), 0)
			default:
				continue
			}
			parent := t.TempDir()
			dir := filepath.Join(parent, "in")
			n, err := Unpack(src, dir, Rules{Not: "not an archive of notes", Keep: everything, MaxBytes: 1024})
			if err == nil || !strings.Contains(err.Error(), h.want) {
				t.Errorf("%s, %s: err = %v, want one with %q", name, source, err, h.want)
				continue
			}
			if strings.Contains(err.Error(), parent) {
				t.Errorf("%s, %s: the refusal %q tells where it is unpacked", name, source, err)
			}
			if fault := (*fs.PathError)(nil); errors.As(err, &fault) {
				t.Errorf("%s, %s: the refusal %q is the disk's fault", name, source, err)
			}
			if !errors.Is(err, ErrTooBig) && !strings.Contains(err.Error(), "can't be unpacked") && !strings.Contains(err.Error(), "can't be written") && !strings.HasPrefix(err.Error(), "not an archive of notes: ") {
				t.Errorf("%s, %s: the refusal %q isn't in the caller's words", name, source, err)
			}
			if n > 1025 {
				t.Errorf("%s, %s: wrote %d bytes past the budget", name, source, n)
			}
			// Nothing was written outside dir, and no link anywhere.
			filepath.WalkDir(parent, func(path string, d fs.DirEntry, err error) error {
				if err == nil && path != parent && path != dir && !strings.HasPrefix(path, dir+string(filepath.Separator)) {
					t.Errorf("%s, %s: wrote %s", name, source, path)
				}
				if err == nil && d.Type()&^fs.ModeDir != 0 {
					t.Errorf("%s, %s: wrote %s, a %v", name, source, path, d.Type())
				}
				return nil
			})
		}
	}
}

func TestUnpackZipKeepsWhatItIsTold(t *testing.T) {
	// A vault's zip: its notes and files are kept, its settings, trash and
	// repository passed by, a link among them too.
	b := zipArchive(t,
		zipEntry{name: "vault/"},
		zipEntry{name: "vault/Home.md", body: "# Home\n"},
		zipEntry{name: "vault/Garden/Roses.md", body: "# Roses\n"},
		zipEntry{name: "vault/Garden/rose.png", body: "png"},
		zipEntry{name: "vault/.obsidian/app.json", body: "{}"},
		zipEntry{name: "vault/.obsidian/plugins", body: "/etc", mode: fs.ModeSymlink | 0o777},
		zipEntry{name: "vault/.trash/Old.md", body: "old"},
		zipEntry{name: "vault/.git/config", body: "[core]\n"},
	)
	dir := t.TempDir()
	keep := func(name []string, kind Kind) (Take, error) {
		for _, p := range name {
			if p == ".obsidian" || p == ".trash" || p == ".git" {
				return Take{}, nil
			}
		}
		return Take{Keep: true}, nil
	}
	n, err := Unpack(Zip(bytes.NewReader(b), int64(len(b)), 0), dir, Rules{Not: "not a zip of notes", Keep: keep, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"vault/Home.md":         "# Home\n",
		"vault/Garden/Roses.md": "# Roses\n",
		"vault/Garden/rose.png": "png",
	}
	got := files(t, dir)
	if len(got) != len(want) || n != int64(len("# Home\n# Roses\npng")) {
		t.Errorf("unpacked %v (%d bytes), want %v", got, n, want)
	}
	for name, body := range want {
		if got[name] != body {
			t.Errorf("%s = %q, want %q", name, got[name], body)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "vault", ".obsidian")); err == nil {
		t.Error(".obsidian/ was written")
	}
}

func TestUnpackSaysWhatIsNoZip(t *testing.T) {
	b := []byte("# Home\n\nJust some notes.\n")
	_, err := Unpack(Zip(bytes.NewReader(b), int64(len(b)), 0), t.TempDir(), Rules{Not: "not a zip of notes", Keep: everything})
	if err == nil || !strings.HasPrefix(err.Error(), "not a zip of notes (a zip): ") {
		t.Errorf("err = %v", err)
	}
}

func TestUnpackTarTakesWhatZipRefuses(t *testing.T) {
	// A tar's names are bytes, as git's are: one that isn't UTF-8 is no
	// refusal there, so zonewiki import reads what it read before.
	dir := t.TempDir()
	if _, err := Unpack(Tar(bytes.NewReader(archive(t, entry{name: "caf\xe9", body: "x"}))), dir, Rules{Not: "not a test", Keep: everything}); err != nil {
		t.Fatal(err)
	}
}

func TestReadKeepsTheSizeAfterTheSettingsFile(t *testing.T) {
	// The settings file has a limit of its own, but what it takes counts:
	// past the size with it, the next file of the history is too much, not
	// one of any size.
	entries := append(repo(),
		entry{name: "wiki/.zone/config", body: strings.Repeat("#", 2048)},
		entry{name: "wiki/.git/objects/pack/p.pack", body: strings.Repeat("x", 4096)},
	)
	if _, err := Read(bytes.NewReader(archive(t, entries...)), t.TempDir(), 1024); !errors.Is(err, ErrTooBig) {
		t.Errorf("err = %v, want ErrTooBig", err)
	}
}

// A zip's list is read into memory: no more of it than Zip is told, however
// many entries it holds; one within that is read, and again after Rewind.
func TestZipReadsNoMoreOfItsListThanItIsTold(t *testing.T) {
	var entries []zipEntry
	for i := range 5000 {
		entries = append(entries, zipEntry{name: fmt.Sprintf("cache/%0100d", i)})
	}
	b := zipArchive(t, entries...)
	see := func(n *int) func([]string, Kind) error { return func([]string, Kind) error { *n++; return nil } }
	var n int
	if err := Look(Zip(bytes.NewReader(b), int64(len(b)), 1000), "no zip", see(&n)); !errors.Is(err, ErrListTooLong) || n != 0 {
		t.Errorf("a list too long: %v, %d entries; want ErrListTooLong, none", err, n)
	}
	src := Zip(bytes.NewReader(b), int64(len(b)), 1<<20)
	for range 2 {
		n = 0
		if err := Look(src, "no zip", see(&n)); err != nil || n != len(entries) {
			t.Errorf("%v, %d entries; want %d", err, n, len(entries))
		}
		src.Rewind()
	}
}

// failingFile: a zip's file of which nothing from the byte from on can be
// read, said as the system says it, with the file's path.
type failingFile struct {
	*bytes.Reader
	from int64
}

func (f *failingFile) ReadAt(p []byte, off int64) (int, error) {
	if off+int64(len(p)) > f.from {
		return 0, &fs.PathError{Op: "read", Path: "/data/v.zip", Err: errors.New("input/output error")}
	}
	return f.Reader.ReadAt(p, off)
}

// A zip that can't be read, or a file that can't be written, for the disk's
// fault is the system's error, its path in it, never a word on the archive's
// names alone.
func TestUnpackGivesTheDisksErrorWhole(t *testing.T) {
	b := zipArchive(t, zipEntry{name: "a.md", body: strings.Repeat("x", 4096)})
	for what, c := range map[string]struct {
		listed bool // its list is read before
		from   int64
	}{"its list": {false, 0}, "a file's header": {true, 0}, "a file's bytes": {true, 34}} {
		f := &failingFile{bytes.NewReader(b), int64(len(b))}
		src := Zip(f, int64(len(b)), 0)
		if c.listed {
			if err := Look(src, "no zip", func([]string, Kind) error { return nil }); err != nil {
				t.Fatal(err)
			}
			src.Rewind()
		}
		f.from = c.from
		_, err := Unpack(src, t.TempDir(), Rules{Not: "no zip", Keep: everything})
		var fault *fs.PathError
		if !errors.As(err, &fault) || !strings.Contains(err.Error(), "read /data/v.zip: input/output error") {
			t.Errorf("%s: %v; want the system's error with the path", what, err)
		}
	}
	_, err := Unpack(Zip(bytes.NewReader(b), int64(len(b)), 0), "/proc/nowhere", Rules{Not: "no zip", Keep: everything})
	var fault *fs.PathError
	if !errors.As(err, &fault) || !strings.Contains(err.Error(), "/proc/nowhere") {
		t.Errorf("no folder to write to: %v; want the system's error with the path", err)
	}
}
