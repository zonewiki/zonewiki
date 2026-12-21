package wikiarchive

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An archive holding wiki/.zone/format, where a wiki's folder says
// its format, has the format it says read (Found.StateFormat), so
// the import judges it rather than pass it by as the rest of .zone.
func TestImp9ReadKeepsAFormatFile(t *testing.T) {
	dir := t.TempDir()
	found, err := Read(bytes.NewReader(archive(t, append(repo(), entry{name: "wiki/.zone/format", body: "4\n"})...)), dir, 0)
	if err != nil || found.StateFormat != 4 {
		t.Fatalf("read: %+v %v, want the format file said", found, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, Top, ".zone", StateFormatName)); err != nil || string(b) != "4\n" {
		t.Errorf("the format file: %q %v", b, err)
	}
	found, err = Read(bytes.NewReader(archive(t, repo()...)), t.TempDir(), 0)
	if err != nil || found.StateFormat != 0 {
		t.Errorf("an archive without it: %+v %v", found, err)
	}
}

// A format file there as a folder, a link, past its size or saying no
// format is refused, never passed by as no format file.
func TestImp9ReadRefusesAFormatFileItCantKeep(t *testing.T) {
	for name, c := range map[string]struct {
		e    entry
		want string
	}{
		"a folder":             {entry{name: "wiki/.zone/format/", kind: tar.TypeDir}, "is a folder"},
		"a folder by its file": {entry{name: "wiki/.zone/format/x", body: "4\n"}, "is a folder"},
		"a link":               {entry{name: "wiki/.zone/format", kind: tar.TypeSymlink, link: "/etc/passwd"}, "a link or a device"},
		"past its max":         {entry{name: "wiki/.zone/format", body: strings.Repeat("4", StateFormatMax+1)}, ErrTooBig.Error()},
		"no number":            {entry{name: "wiki/.zone/format", body: "x\n"}, "wiki/.zone/format, a wiki's format file, can't be read"},
		"zero":                 {entry{name: "wiki/.zone/format", body: "0\n"}, "not a format"},
		"empty":                {entry{name: "wiki/.zone/format", body: ""}, "not a format"},
		"a sign":               {entry{name: "wiki/.zone/format", body: "+4"}, "not a format"},
	} {
		_, err := Read(bytes.NewReader(archive(t, append(repo(), c.e)...)), t.TempDir(), 0)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}
