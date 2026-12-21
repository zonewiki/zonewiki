package main

import (
	"fmt"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// embedSyntaxNamed: the places above content that still name the task
// embeds' patterns (tasksyntax.TasksRE, TaskRefRE) or write one of their
// own, file → how many, each with why. Everything else of the web, search
// and the tools reaches the embeds through the registry (embeds.Kinds:
// Words, Strip, a view per kind), so that a kind added later is read,
// rendered and dropped there too (boundary step 1, E3). A list that only
// gets shorter: these go to the registry when a second kind needs them
// (the design's section 3, E2 and L3).
var embedSyntaxNamed = map[string]struct {
	n   int
	why string
}{
	"internal/search/searchdocs.go": {3, "a doc's TaskRefs flag, which index it goes into, when it is made again and whether its text may be read: tasks' alone until a second kind's words depend on the reader"},
	"internal/search/semantic.go":   {1, "the semantic index's own TaskRefs flag, as the docs'"},
	"internal/mcp/mcptasks.go":      {1, "read_page's own list of the tasks a page refers to"},
	"internal/web/routes.go":        {1, "the page preview's *(tasks)* placeholder, a line of the web's"},
}

// embedSyntaxRE: a use of the task embeds' patterns, or a pattern of one
// written out.
var embedSyntaxRE = regexp.MustCompile(`tasksyntax\.(TasksRE|TaskRefRE)\b|\\\[\\\[tasks?:`)

// TestTheTaskEmbedsPatternsAreNamedOnlyWhereListed: the web, search and the
// tools name the task embeds' patterns only where embedSyntaxNamed says,
// as often as it says.
func TestTheTaskEmbedsPatternsAreNamedOnlyWhereListed(t *testing.T) {
	found := map[string]int{}
	for _, dir := range []string{"internal/web", "internal/search", "internal/mcp"} {
		var files []string // the package's files and its subpackages'
		err := filepath.WalkDir(dir, func(f string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(f, ".go") {
				files = append(files, f)
			}
			return err
		})
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: no Go files read (%v): the guard would pass whatever it says", dir, err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if n := len(embedSyntaxRE.FindAll(b, -1)); n > 0 {
				found[filepath.ToSlash(f)] = n
			}
		}
	}
	for _, f := range slices.Sorted(maps.Keys(found)) {
		if want, ok := embedSyntaxNamed[f]; !ok || found[f] > want.n {
			t.Errorf("%s names the task embeds' patterns %d times (embedSyntaxNamed: %d): reach the embeds through the registry (embeds.Kinds: Words, Strip, the web's views) instead", f, found[f], want.n)
		}
	}
	for _, f := range slices.Sorted(maps.Keys(embedSyntaxNamed)) {
		if found[f] < embedSyntaxNamed[f].n {
			t.Errorf("%s names the task embeds' patterns %d times, embedSyntaxNamed says %d: lower the entry (or take it out)", f, found[f], embedSyntaxNamed[f].n)
		}
	}
}

// kindsMayName: the methods of the registry (embeds.Kinds) and of a kind
// (embeds.Kind) that the web and the tools may name, each returning no
// task data: the kinds, a kind's name, pattern and place, an embed taken
// out of a text, whether a link is an embed. Words may be named only by search: it reads tasks
// (TasksEveryReaderSees) for any page it is handed, without asking who
// reads, as search's texts, which every reader's search filters, need.
// News, spaces and main name no Words either (TestOnlySearchNamesTheKindsWords).
var kindsMayName = map[string]bool{"All": true, "Strip": true, "Name": true, "Pattern": true, "Inline": true, "ForReaders": true, "IsEmbed": true}

// kindsWordsFolders: the folders above the wiki, by their path from go/
// (a subpackage counts as its folder), that may name none of Kinds' and
// Kind's Words; the web and the tools (kindsMayNameFolders) only what
// kindsMayName lists. Search, which may, is not among them.
var kindsWordsFolders = []string{".", "internal/web", "internal/mcp", "internal/news", "internal/spaces"}

// kindsMayNameFolders: the folders held to kindsMayName.
var kindsMayNameFolders = []string{"internal/web", "internal/mcp"}

// TestOnlySearchNamesTheKindsWords: no file go build takes above the wiki
// but search's names Words of embeds.Kinds or embeds.Kind (Words reads
// tasks for any page without asking), and the web and the tools name
// only kindsMayName of them. A use is matched by the object it names, so
// wk.Pages.Kinds.Words and Kinds.All()[i].Words both count; what it doesn't
// see: tests, reflection.
func TestOnlySearchNamesTheKindsWords(t *testing.T) {
	s := readTypedSource(t)
	embedsPkg := typedSource.im.pkgs["zonewiki/internal/embeds"]
	if embedsPkg == nil || embedsPkg.Scope().Lookup("Kinds") == nil || embedsPkg.Scope().Lookup("Kind") == nil {
		t.Fatal("package embeds (Kinds, Kind) wasn't read: the guard would pass whatever the source says")
	}
	in := func(dir string, folders []string) string {
		for _, f := range folders {
			if dir == f || (f != "." && strings.HasPrefix(dir, f+"/")) {
				return f
			}
		}
		return ""
	}
	var bad []string
	read := map[string]bool{}
	for id, obj := range s.info.Uses {
		at := s.fset.Position(id.Pos())
		dir := path.Dir(filepath.ToSlash(at.Filename))
		folder := in(dir, kindsWordsFolders)
		if folder == "" {
			continue
		}
		read[folder] = true
		fn, ok := obj.(*types.Func)
		if !ok || fn.Pkg() != embedsPkg || fn.Signature().Recv() == nil {
			continue
		}
		recv := fn.Signature().Recv().Type()
		if p, ok := recv.(*types.Pointer); ok {
			recv = p.Elem()
		}
		named, ok := types.Unalias(recv).(*types.Named)
		if !ok || (named.Obj().Name() != "Kinds" && named.Obj().Name() != "Kind") {
			continue
		}
		name := "embeds." + named.Obj().Name() + "." + fn.Name()
		where := fmt.Sprintf("%s:%d", filepath.ToSlash(at.Filename), at.Line)
		switch {
		case fn.Name() == "Words":
			bad = append(bad, where+" names "+name+": only search may (it reads tasks for any page, asking no one)")
		case in(dir, kindsMayNameFolders) != "" && !kindsMayName[fn.Name()]:
			bad = append(bad, where+" names "+name+", which kindsMayName doesn't list for the web and the tools")
		}
	}
	for _, f := range kindsWordsFolders {
		if !read[f] {
			t.Fatalf("no use of a name was read in %s: the guard would pass whatever it says", f)
		}
	}
	slices.Sort(bad)
	for _, b := range bad {
		t.Error(b)
	}
}
