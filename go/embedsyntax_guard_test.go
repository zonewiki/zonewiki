package main

import (
	"fmt"
	"go/types"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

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
