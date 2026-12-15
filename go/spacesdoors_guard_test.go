package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"
)

// spacesForDoors: the names declared at package spaces' top that the doors
// (web, mcp, main, wikitest, and every other package but the wiki and
// spaces itself) may name as spaces.X. They are the 38 names the wiki
// forwarded to them as wiki.X (spacesnames.go, gone since Wiki holds its
// Spaces as a named field), each used by a door: the types a door is
// handed or shows, the settings file's edits the admin page and the
// commands make, a transfer's file names and the limits a page says.
// Spaces' methods and fields aren't listed: a door reaches them on the
// wiki's own Spaces (wk.Spaces.X), as it reached them as wk.X before.
var spacesForDoors = []string{
	// Types a door is handed by the wiki's operations, or shows.
	"ListedSpace", "MemberNames", "SettingsRefused", "ShareTarget", "ShownAsk", "SpaceChange", "SpaceShown", "WelcomeLink",
	// An error a door tells apart, constants a door spells (a log's file,
	// a space's folder, what ending a space does with its pages, a limit).
	"ErrTooManySignups", "LinksPerHour", "SpaceFilesFolder", "SpacePagesDelete", "SpacesLogFile",
	// Pure functions of the settings and their file a door reads or edits
	// with (the admin page, the commands, sign-up and the reset mail).
	"DomainAllowed", "DropOwner", "GroupLine", "LeftGroup", "OrList", "ParseSpaceEntries", "ResetTarget",
	"SetGroups", "SetIncludes", "SetOwners", "SetUserDisabled", "SetUserRole", "SettingsOf", "SignupWho",
	"SpaceEntriesText", "SpaceNameOf",
	// A link's name, check and address (the commands and the links' page).
	"LinkFor", "LinkHolds", "LinkURL",
	// A transfer's spaces' files (transferstate.go).
	"ImportedPrivateSpaceFile", "ImportedSpaceFile", "ImportedSpacesLog", "IsPrivateSpaceFile",
	"IsPrivateSpacesFolder", "IsSpaceFile",
}

// spacesNotForDoors: the rest of package spaces' exported top-level names,
// which only the wiki (and spaces' own code and tests) may name.
var spacesNotForDoors = []string{
	// The constructor and the type: a door that made a Spaces of its own
	// (spaces.New, or &spaces.Spaces{}) would have fresh hourly caps on
	// sign-ups, resets and links and its own links' and removed users'
	// locks, so it could pass the limits and the locks the wiki's Spaces
	// holds. A door uses the wiki's, wk.Spaces, without naming its type.
	"New", "Spaces",
	// Exported for the wiki's tests, or by spaces for its own: no door
	// names them, and a door asks the wiki's operation that does.
	"CheckSpaceEntries", "EndSpaceChoice", "MadeByAdmin", "RenameGroupInFile", "ResetMailable", "SpacePagesMove",
}

// TestOnlyTheWikiMakesSpaces: no package of go/ but the wiki
// (go/internal/wiki), spaces itself (go/internal/spaces) and the layers
// below spaces (which spaces imports, so they can't import it: their import
// guards hold their tests to that too), tests included, names a name declared at package spaces' top that
// spacesForDoors doesn't list. Each package is type-checked with its tests
// and a use is matched by the object it names, so a name of a door's own
// spelled the same doesn't count. What it doesn't see: a forwarder the wiki
// might declare again (var X = spaces.New), which the doors would name as
// wiki.X; TestEverySpacesNameIsOnAList holds the lists themselves.
func TestOnlyTheWikiMakesSpaces(t *testing.T) {
	readTypedSource(t)
	shared := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(shared.pkgs), std: shared.std,
		s: &source{fset: shared.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	sps := im.pkgs["zonewiki/internal/spaces"]
	if sps == nil {
		t.Fatal("package spaces wasn't read: the guard would pass whatever the source says")
	}
	allowed := map[types.Object]bool{}
	for _, name := range spacesForDoors {
		allowed[sps.Scope().Lookup(name)] = true
	}
	found, uses := map[string][]string{}, 0
	var checked []string
	for _, dir := range goFolders(t) {
		if dir == "internal/wiki" || dir == "internal/spaces" || dir == "internal/content" || dir == "internal/shared" || dir == "internal/pages" ||
			dir == "internal/tasks" || dir == "internal/news" || dir == "internal/access" { // not search: spaces doesn't import it
			continue
		}
		info := checkLayerFolderWithTests(t, im, dir)
		checked, uses = append(checked, dir), uses+len(info.Uses)
		for id, obj := range info.Uses {
			if f, ok := obj.(*types.Func); ok {
				obj = f.Origin()
			}
			if obj.Pkg() != sps || obj.Parent() != sps.Scope() || !obj.Exported() || allowed[obj] {
				continue
			}
			at := im.s.fset.Position(id.Pos())
			found[obj.Name()] = append(found[obj.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if uses == 0 {
		t.Fatal("no name was found used in the packages checked: the guard would pass whatever the source says")
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		t.Errorf("spaces.%s is named outside the wiki (%s): only the wiki makes and holds the Spaces, and a door names "+
			"of package spaces only what spacesForDoors lists (spacesdoors_guard_test.go). Use the wiki's (wk.Spaces), "+
			"or, if a door needs the name and it can't pass a limit or a lock, put it on spacesForDoors with why.",
			name, strings.Join(found[name], ", "))
	}
}

// TestEverySpacesNameIsOnAList: each exported name at package spaces' top
// is on spacesForDoors or on spacesNotForDoors, not on both, and each name
// of the two is still declared there. Without it a name exported later
// would be open to the doors, or a renamed one would drop out of the
// guard unseen.
func TestEverySpacesNameIsOnAList(t *testing.T) {
	readTypedSource(t)
	sps := typedSource.im.pkgs["zonewiki/internal/spaces"]
	if sps == nil {
		t.Fatal("package spaces wasn't read: the guard would pass whatever the source says")
	}
	listed := map[string]string{}
	for list, names := range map[string][]string{"spacesForDoors": spacesForDoors, "spacesNotForDoors": spacesNotForDoors} {
		for _, name := range names {
			if other, ok := listed[name]; ok {
				t.Errorf("%s is on %s and on %s: it is on one list once.", name, other, list)
			}
			if obj := sps.Scope().Lookup(name); obj == nil || !obj.Exported() {
				t.Errorf("%s lists %s, which package spaces doesn't declare (exported): take it out, or name what it is now.", list, name)
			}
			listed[name] = list
		}
	}
	for _, name := range sps.Scope().Names() {
		if _, ok := listed[name]; ast.IsExported(name) && !ok {
			t.Errorf("package spaces exports %s, which is on neither spacesForDoors nor spacesNotForDoors: put it on "+
				"spacesNotForDoors (only the wiki may name it), or, if a door needs it, on spacesForDoors with why.", name)
		}
	}
}
