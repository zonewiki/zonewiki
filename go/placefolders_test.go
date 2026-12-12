package main

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// What is done to a place's folder (placefolders.go, spacefolders.go) is
// the Groups page's to call (groups.go and its operations' groupops.go: a
// group renamed, its folder moved; a group ended, its pages moved or
// deleted), never the other way round: the folder's operations take the
// folder and the words for what is done. The test holds one part of that:
// neither folder file names anything groups.go or groupops.go declares, no
// function, type, constant, variable, field or method of them. Read with
// go/types (readSource), so a name is told by what it denotes, not by how
// it is spelled: a field or method selected, a struct literal's key and a
// name used as a value count as well as a call. It doesn't see what is
// never named in those files: a value of a groups.go type, a method called
// through an interface, a field reached through an imported generic, a
// function groups.go hands it (homeAnew), anything reached through a
// third file, a string or a comment. Nor what another file declares
// about groups (users.go's isGroup, ManagesGroup): that the folder files
// ask none of it is kept by reading.
func TestAPlacesFolderNeedsNoGroupsPage(t *testing.T) {
	folders := []string{"internal/access/placefolders.go", "internal/spaces/spacefolders.go"}
	groupFiles := []string{"internal/access/groups.go", "internal/spaces/groupops.go"}
	people := strings.Join(groupFiles, " or ")
	s := readSource(t)
	for _, name := range append(slices.Concat(folders, groupFiles), "internal/wiki/accessnames.go") {
		if s.files[name] == nil {
			t.Fatalf("%s isn't there: the test names the files", name)
		}
	}
	// The wiki's names for groups.go's that the layers above read
	// (accessnames.go: KnownGroups, OneGroupName …) are declared in package
	// wiki, not in groups.go: one of them counts as groups.go's name. The
	// wiki's own code names package access, so a name of groups.go it uses
	// is groups.go's.
	declared := map[string]bool{}
	for id, obj := range s.info.Defs {
		if obj != nil && topOrMethod(obj) && s.fset.Position(id.Pos()).Filename == "internal/access/groups.go" {
			declared[obj.Name()] = true
		}
	}
	if len(declared) == 0 {
		t.Fatal("no package-level name of internal/access/groups.go was read: the guard would pass whatever the folder files use")
	}
	var found []string
	for _, folder := range folders {
		ast.Inspect(s.files[folder], func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			obj := s.info.Uses[id]
			if obj == nil || !obj.Pos().IsValid() {
				return true
			}
			file := s.fset.Position(obj.Pos()).Filename
			if slices.Contains(groupFiles, file) || file == "internal/wiki/accessnames.go" && declared[obj.Name()] {
				at := s.fset.Position(id.Pos())
				found = append(found, id.Name+" ("+at.Filename+":"+wiki.Itoa(at.Line)+")")
			}
			return true
		})
	}
	slices.Sort(found)
	if len(found) > 0 {
		t.Errorf("%s uses what %s declares: %s.\n"+
			"A place's folder knows nothing of the Groups page: hand the function what it needs (the folder, the words for what is done) "+
			"from %s, or move what both need out of %s.", strings.Join(folders, " or "), people, strings.Join(found, ", "), people, people)
	}
}

// topOrMethod: obj is declared at its package's top or is a method.
func topOrMethod(obj types.Object) bool {
	if f, ok := obj.(*types.Func); ok && f.Type().(*types.Signature).Recv() != nil {
		return true
	}
	return obj.Pkg() != nil && obj.Parent() == obj.Pkg().Scope()
}
