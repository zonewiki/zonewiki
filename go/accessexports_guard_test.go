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

// accessExports: the names of the access layer (wikiLayerOf "access") that
// the wiki's layers above it use, exported for them in step 4.3-M0 while
// still in package wiki: "Type.Member" for a method or field of the
// wiki's type (Access, OwnerHeld, PastSeer), else a name declared at the
// package's top.
// They are access's inner questions and steps (SettingsUnder, SeesIn,
// RemovePlaceFolder, TakeSpaces …), which the wiki's own operations wrap:
// the web, the tools and main ask the operations, never these, or they
// would ask a raw question an operation answers with what it checks
// beside. Being unexported kept them inside the wiki; the list keeps them
// there now that they are exported. Step 4.3-M1 moved them to package
// internal/access (Access.ChangeGrants … Access.UnsavedFiles after
// Access.WriteSpaceFile were exported then, for the wiki's tests); a name
// declared at the top is denied as package access declares it and as the
// wiki names it (its alias or forwarder, accessforward.go). AuthCodes,
// exported before and written by the web, isn't one of them. Written out,
// so that a later rename fails the guard (each name must still be there)
// instead of emptying it.
var accessExports = []string{
	"Access.AddressedPlace", "Access.AppendSpaceLog", "Access.CapRefused", "Access.CarriedWith",
	"Access.ChangeSpaceFile", "Access.ClosedTaskFilesPast", "Access.DropUnsaved", "Access.EditHeldSpaceFile",
	"Access.EndGoneUsersGrants", "Access.EveryPrivateSpace", "Access.EveryReaderAsk", "Access.FolderHasHistory",
	"Access.FolderHolds", "Access.FolderLabel", "Access.FolderLies", "Access.FolderMoveRefused",
	"Access.ForgetGuideReadings", "Access.GuidePullRefused", "Access.GuidePullsRefused", "Access.GuideRefused",
	"Access.HasPrivate", "Access.HideCommitNames", "Access.InFormerFolders", "Access.IsGroupHome",
	"Access.IsPrivateHome", "Access.KeptFolder", "Access.KeptNowhere", "Access.ListPeople", "Access.ListsOwnerAt",
	"Access.LockSpaceFile", "Access.LogFinds", "Access.Losers", "Access.MadeSpacesOnDisk", "Access.MainSpaceFileThere",
	"Access.MayRestore", "Access.MayWriteTaskFiles", "Access.Members", "Access.MixedPast", "Access.MovePullsRefused",
	"Access.OfferedTitle", "Access.OwnerHolds", "Access.OwnersWritten", "Access.PastSeer", "Access.PinOwners",
	"Access.PlacePeople", "Access.ReachesLess", "Access.ReadersAmong", "Access.RegroupGrants",
	"Access.RemovePlaceFolder", "Access.RemovePrivateSpaceFile", "Access.RoleChanges", "Access.SeenAtUpgrade",
	"Access.SeenBeforeUpgrade", "Access.SeenFiles", "Access.SeenFolders", "Access.SeersAmong", "Access.SeesFile",
	"Access.SeesIn", "Access.SeesTaskFiles", "Access.SeesTasksAt", "Access.SettingsUnder", "Access.SpaceFileCutOff",
	"Access.SpaceWords", "Access.TakeSpaces", "Access.TakeSpacesNow", "Access.TaskFilesFolders",
	"Access.TaskFolderAnywhere", "Access.TaskPrivateSpaces", "Access.TaskSpaces", "Access.UnderBoth",
	"Access.UnmakeSpace", "Access.UnsavedBy", "Access.UnseenAtTop", "Access.UploadsKept", "Access.WalkPages",
	"Access.WikiGuidePulls", "Access.WikiRoot", "Access.WriteMainSpaceAtStart", "Access.WriteMainSpaceUntaken",
	"Access.WritesIn", "Access.WriteSpaceFile",
	"Access.ChangeGrants", "Access.Closed", "Access.EditSpaceFile", "Access.GrantsPath", "Access.GuidePage",
	"Access.GuidePulls", "Access.InSpace", "Access.KeepsUnsaved", "Access.LoadUnsaved", "Access.Member",
	"Access.MixedTaskPast", "Access.NamesListUnseen", "Access.PlaceMark", "Access.ReadGuideImports",
	"Access.ReadGuidePulls", "Access.SamePlace", "Access.SpaceLists", "Access.UnsavedFiles", "Access.WriteUnsaved",
	"Access.WritesGuide", "OwnerHeld.Any", "OwnerHeld.Lists", "OwnerHeld.Loose",
	"OwnerHeld.OneLoose", "OwnerHeld.Open", "OwnerHeld.Tasks", "PastSeer.Ac", "PastSeer.At", "PastSeer.Seer",
	"AccountGone", "Deref", "EntryWords", "ErrReadOnly", "FolderUser", "GroupSpaceEntries", "HoldsFolders", "HomeText",
	"ListWords", "MemberChoicesOf", "MemberWords", "Missing", "NamesAnd", "NamesOr", "NewAccess", "OwnerHeld",
	"PastSeer", "PlaceIcon", "Prefixed", "PrivateHomeText", "PrivateSpaceHomeText", "SpacePlace", "SpacesFolderKey",
	"SpaceTopByName", "StrictRegistry", "TaskFilesPast", "UnreadableTasks", "UploadedBy", "UsersNamed",
}

// TestOnlyTheWikiAsksTheAccessLayer: no package of go/ but go/internal/wiki
// and go/internal/access (their tests, internal/wiki/wikitest, web, mcp, main and the rest, test
// files included) uses a name of accessExports. Each package is
// type-checked with its tests against readTypedSource's packages, and a use
// is matched by the object it names, so wk.SeesIn promoted from Wiki's
// *Access counts and a name of the web's own spelled the same doesn't; an
// interface method of the package's own named as one of Access's counts
// too, since a *wiki.Wiki held as that interface would answer it. What it
// doesn't see: a call by reflection (MethodByName), an interface declared in
// a file not built on linux (checkLayerFolderWithTests skips one that
// imports nothing of Zonewiki's), in package wiki or in the standard
// library, and interfaces naming a method of OwnerHeld or PastSeer.
func TestOnlyTheWikiAsksTheAccessLayer(t *testing.T) {
	readTypedSource(t)
	shared := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(shared.pkgs), std: shared.std,
		s: &source{fset: shared.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	denied := accessExportObjects(t, im.pkgs["zonewiki/internal/wiki"], im.pkgs["zonewiki/internal/access"])
	deniedMethods := map[string]bool{}
	for _, name := range accessExports {
		if typ, member, ok := strings.Cut(name, "."); ok && typ == "Access" {
			deniedMethods[member] = true
		}
	}
	found, uses := map[string][]string{}, 0
	var checked []string
	for _, dir := range goFolders(t) {
		if dir == "internal/wiki" || dir == "internal/access" {
			continue
		}
		info := checkLayerFolderWithTests(t, im, dir)
		checked, uses = append(checked, dir), uses+len(info.Uses)
		// An interface of the package's own with a method named as one of
		// Access's would let it ask that method through a *wiki.Wiki held
		// as the interface, which info.Uses sees as the interface's method.
		for id, obj := range info.Defs {
			if f, ok := obj.(*types.Func); ok && deniedMethods[f.Name()] {
				if sig := f.Type().(*types.Signature); sig.Recv() != nil && types.IsInterface(sig.Recv().Type()) {
					at := im.s.fset.Position(id.Pos())
					name := "an interface's " + f.Name()
					found[name] = append(found[name], fmt.Sprintf("%s:%d", at.Filename, at.Line))
				}
			}
		}
		for id, obj := range info.Uses {
			if f, ok := obj.(*types.Func); ok {
				obj = f.Origin()
			}
			if name, ok := denied[obj]; ok {
				at := im.s.fset.Position(id.Pos())
				found[name] = append(found[name], fmt.Sprintf("%s:%d", at.Filename, at.Line))
			}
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
		t.Errorf("%s is used outside the wiki (%s): it is the access layer's, which only the wiki's own layers ask. "+
			"Call the wiki's operation that asks it instead.", name, strings.Join(found[name], ", "))
	}
}

// accessExportObjects: each name of accessExports as what package access
// declares under it, to its name; a name declared at the top also as what
// package wiki declares under it (an alias of the type, a function,
// variable or constant forwarding it), which the web would name instead. A
// name package access doesn't declare fails the test: the guard would look
// for nothing.
func accessExportObjects(t *testing.T, wiki, access *types.Package) map[types.Object]string {
	t.Helper()
	if wiki == nil || access == nil {
		t.Fatal("package wiki or access wasn't read: the guard would pass whatever the source says")
	}
	objs := map[types.Object]string{}
	for _, name := range accessExports {
		var obj types.Object
		typ, member, ok := strings.Cut(name, ".")
		if ok {
			if tn, ok := access.Scope().Lookup(typ).(*types.TypeName); ok {
				obj, _, _ = types.LookupFieldOrMethod(tn.Type(), true, access, member)
			}
		} else {
			obj = access.Scope().Lookup(name)
		}
		if obj == nil || obj.Pkg() != access || !obj.Exported() {
			t.Fatalf("accessExports lists %s, which package access doesn't declare (exported): name what it is now", name)
		}
		if _, twice := objs[obj]; twice {
			t.Fatalf("accessExports lists %s twice", name)
		}
		objs[obj] = name
		// A forwarder is found by its name: one under another name in wiki
		// (none today) would go unseen; give it the access name.
		if forward := wiki.Scope().Lookup(name); !ok && forward != nil {
			objs[forward] = "wiki." + name + " (forwarding access." + name + ")"
		}
	}
	return objs
}
