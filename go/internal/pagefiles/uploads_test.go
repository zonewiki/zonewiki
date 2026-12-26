package pagefiles

import (
	"strings"
	"testing"
)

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

// A name the stores keep for themselves (.git, .zone, as any file system
// reads them: in any case, with a code point one ignores, as an 8.3 short
// name) is neither an upload's nor a page's or folder's name, as the
// stores' rules have it (storage.NameRules.CleanRel); a name that merely
// looks like one is.
func TestStoresOwnNamesAreNoNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"GIT~1", "git~12", "ZONE~1", "Zone~3", "\u200c.git", "\ufeff.git",
		"gi\u200ct~1", "\u200bGIT~1", "GIT~1\u200b"} {
		if UploadNamed(name) {
			t.Errorf("UploadNamed(%q) takes it", name)
		}
		if PagePart(name) {
			t.Errorf("PagePart(%q) takes it", name)
		}
	}
	for _, name := range []string{".git", ".zone", ".GIT"} {
		if PagePart(name) {
			t.Errorf("PagePart(%q) takes it", name)
		}
	}
	for _, name := range []string{"git~1.png", "git~", "git~x", "gitignore"} {
		if !UploadNamed(name) || !PagePart(name) {
			t.Errorf("%q refused: upload %v, page %v", name, UploadNamed(name), PagePart(name))
		}
	}
}

// A plain slug holds no device's name in any part, whatever its case or
// what follows the first dot; a part that only starts like one is plain.
func TestAPlainSlugNamesNoDevice(t *testing.T) {
	t.Parallel()
	for slug, want := range map[string]bool{
		"notes/page-1": true, "contents/com10": true, "console": true, "a/nulls.md": true,
		"git": true, "a/zone": true, "x.lock": true, strings.Repeat("n", 256): true,
		"nul": false, "a/CON": false, "aux.tar/x": false, "a/com1.md/b": false, "a/.x": false, "": false,
	} {
		if got := PlainSlug(slug); got != want {
			t.Errorf("PlainSlug(%q) = %v", slug, got)
		}
		for part := range strings.SplitSeq(slug, "/") {
			if want && !PagePart(part) {
				t.Errorf("%q is plain, but PagePart(%q) refuses it", slug, part)
			}
		}
	}
}
