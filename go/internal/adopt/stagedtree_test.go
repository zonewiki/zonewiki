package adopt

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/store"
)

// TestAdoptTreeRefusals: each row of the staged head's listing refused
// with its paths (a gitlink, a symlink, a name kept at the top, paths
// one where case is folded, a folder's too), plain entries not; the
// .gitattributes blobs handed on.
func TestAdoptTreeRefusals(t *testing.T) {
	entries := []store.TreeEntry{
		{Mode: "100644", Type: "blob", ID: "a", Path: "page.md"},
		{Mode: "100644", Type: "blob", ID: "a", Path: "docs/.gitattributes"},
		{Mode: "160000", Type: "commit", ID: "b", Path: "vendor/lib"},
		{Mode: "120000", Type: "blob", ID: "c", Path: "link.md"},
		{Mode: "100644", Type: "blob", ID: "d", Path: "_tasks/x.md"},
		{Mode: "100644", Type: "blob", ID: "e", Path: ".zone-format"},
		{Mode: "100644", Type: "blob", ID: "f", Path: "Notes/a.md"},
		{Mode: "100644", Type: "blob", ID: "f", Path: "notes/b.md"},
		{Mode: "100644", Type: "blob", ID: "f", Path: "README.md"},
		{Mode: "100644", Type: "blob", ID: "f", Path: "readme.md"},
	}
	refused, attributes := TreeRefusals(entries)
	if got := adoptWords(refused); !slices.Equal(got, []string{"collision", "special", "submodules", "tree"}) {
		t.Errorf("rows %v", got)
	}
	for _, want := range []string{"vendor/lib", "link.md", "_tasks/x.md", ".zone-format", "Notes and notes", "README.md and readme.md"} {
		if !strings.Contains(refused.Error(), want) {
			t.Errorf("no %q in %v", want, refused)
		}
	}
	if len(attributes) != 1 || attributes[0].Path != "docs/.gitattributes" {
		t.Errorf("attributes %v", attributes)
	}
	if refused, _ := TreeRefusals(entries[:2]); len(refused) > 0 {
		t.Errorf("plain entries refused: %v", refused)
	}
}

// TestAdoptAttributesRefuse: a filter, an encoding, ident, text, git's
// older crlf or an eol set, in any .gitattributes, refused with the
// file's name; diff, -text, -crlf, unset text and comments not.
func TestAdoptAttributesRefuse(t *testing.T) {
	for _, line := range []string{"*.bin filter=lfs", "*.txt working-tree-encoding=UTF-16", "*.c ident", "* text=auto", "* text", "*.sh eol=lf", "* -text eol", "*.md crlf=input", "* crlf"} {
		if refused := AttributesRefuse(map[string][]byte{"a/.gitattributes": []byte("*.md diff\n" + line + "\n")}); !slices.Equal(adoptWords(refused), []string{"filters"}) || !strings.Contains(refused.Error(), "a/.gitattributes") {
			t.Errorf("%q: %v", line, refused)
		}
	}
	plain := "# * filter=lfs\n*.md diff=markdown\n*.png -text binary\n* !text\n\n*.c -ident\n*.bat -crlf\n"
	if refused := AttributesRefuse(map[string][]byte{".gitattributes": []byte(plain)}); len(refused) > 0 {
		t.Errorf("plain attributes refused: %v", refused)
	}
}

// TestAdoptMakeSkeleton: the skeleton holds HEAD on the branch, the
// branch's ref at the head, the folder's objects copied, never linked (packs too, the
// top info/ left out) and nothing else of its .git: no config, hooks or
// info; a bad branch or head is an error (a pipe among
// the objects: TestAdoptMakeSkeletonRefusesPipe).
func TestAdoptMakeSkeleton(t *testing.T) {
	f := newAdoptFolder(t)
	head := adoptCommit
	f.write(t, ".git/objects/ab/"+strings.Repeat("c", 38), "loose")
	f.write(t, ".git/objects/pack/p.pack", "pack")
	f.write(t, ".git/objects/info/alternates", "/elsewhere\n")
	for _, rel := range []string{"config", "config.worktree", "hooks/pre-commit", "info/attributes"} {
		f.write(t, ".git/"+rel, "not taken\n")
	}
	skel := filepath.Join(t.TempDir(), "skeleton")
	found := f.found(t)
	if err := MakeSkeleton(found, skel); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"HEAD": "ref: refs/heads/main\n", "refs/heads/main": head + "\n",
		"objects/ab/" + strings.Repeat("c", 38): "loose", "objects/pack/p.pack": "pack"} {
		if b, err := os.ReadFile(filepath.Join(skel, rel)); err != nil || string(b) != want {
			t.Errorf("%s: %q %v, want %q", rel, b, err, want)
		}
	}
	from, ferr := os.Stat(f.path(".git/objects/pack/p.pack"))
	to, terr := os.Stat(filepath.Join(skel, "objects/pack/p.pack"))
	if ferr != nil || terr != nil || os.SameFile(from, to) {
		t.Errorf("the pack is linked (%v, %v), want copied: a link changes the source's file", ferr, terr)
	}
	var top []string
	es, err := os.ReadDir(skel)
	for _, e := range es {
		top = append(top, e.Name())
	}
	if err != nil || strings.Join(top, " ") != "HEAD objects refs" {
		t.Errorf("the skeleton holds %v (%v), want HEAD, objects and refs alone", top, err)
	}
	if _, err := os.Lstat(filepath.Join(skel, "objects/info")); err == nil {
		t.Error("the skeleton holds objects/info")
	}
	for name, c := range map[string][2]string{"a branch": {"a..b", head}, "a head": {"main", "HEAD"}} {
		if err := MakeSkeleton(Found{Branch: c[0], Head: c[1], git: found.git}, filepath.Join(t.TempDir(), "s")); err == nil {
			t.Errorf("%s bad: no error", name)
		}
	}
}
