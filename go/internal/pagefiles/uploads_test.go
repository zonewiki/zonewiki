package pagefiles

import "testing"

func TestUploadNames(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"a/b.png": "b.png", "..": "..", "x/": "x", ".": "", "": ""} {
		if got := BaseName(in); got != want {
			t.Errorf("BaseName(%q) = %q", in, got)
		}
	}
	for in, want := range map[string]string{"a.PNG": ".PNG", ".bashrc": "", "a.": ".", "a.tar.gz": ".gz", "a": ""} {
		if got := Suffix(in); got != want {
			t.Errorf("Suffix(%q) = %q", in, got)
		}
	}
	if UploadExt("image/jpeg") != ".jpg" || UploadExt("image/png") != ".png" || UploadExt("x/unknown") != ".bin" {
		t.Error("UploadExt")
	}
}

// UploadFolderPart: a page folder's name, but none starting "_", "." or
// '"', and none with a rune a name refuses; the empty part is none.
func TestUploadFolderPartIsAPageFoldersName(t *testing.T) {
	t.Parallel()
	for _, part := range []string{"dev", "alice", "0b8e1c2a-77f0-4d1e-9a51-0f3c1b2d4e5f", "my notes"} {
		if !UploadFolderPart(part) {
			t.Errorf("%q refused", part)
		}
	}
	for _, part := range []string{"", "_tasks", ".git", `"q`, "..", "a\\b", "a\x01b", "pic."} {
		if UploadFolderPart(part) {
			t.Errorf("%q taken", part)
		}
	}
}
