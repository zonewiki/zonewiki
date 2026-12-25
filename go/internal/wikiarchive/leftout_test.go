package wikiarchive

import (
	"archive/tar"
	"bytes"
	"testing"
)

// Read notes the list of what an export left out and writes it nowhere;
// only a file of its very name and place is one.
func TestReadPassesTheListOfWhatWasLeftOutBy(t *testing.T) {
	for _, tc := range []struct {
		at   entry
		want bool
	}{
		{entry{name: "wiki/" + LeftOutName, body: "x"}, true},
		{entry{name: "wiki/main/" + LeftOutName, body: "x"}, false},
		{entry{name: "wiki/.zone/" + LeftOutName, body: "x"}, false},
		{entry{name: "wiki/" + LeftOutName, kind: tar.TypeSymlink, link: "/etc/passwd"}, false},
	} {
		dir := t.TempDir()
		found, err := Read(bytes.NewReader(archive(t, append(repo(), tc.at)...)), dir, 0)
		if err != nil || found.LeftOut != tc.want {
			t.Errorf("%s: LeftOut %v, %v, want %v", tc.at.name, found.LeftOut, err, tc.want)
		}
		if got := files(t, dir); len(got) != 3 {
			t.Errorf("%s: read %v", tc.at.name, got)
		}
	}
	// Beside wiki/ it is as strange as anything else there.
	if _, err := Read(bytes.NewReader(archive(t, append(repo(), entry{name: LeftOutName, body: "x"})...)), t.TempDir(), 0); err == nil {
		t.Error("taken beside wiki/")
	}
}
