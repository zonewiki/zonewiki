package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// accessExports: the names of the access layer (package access) that
// the wiki's layers above it use, exported for them in step 4.3-M0 while
// still in package wiki: "Type.Member" for a method or field of the
// wiki's type (Access, OwnerHeld, PastSeer), else a name declared at the
// package's top.
// They are access's inner questions and steps (SettingsUnder, SeesIn,
// TakeSpaces …), which the wiki's own operations wrap:
// the web, the tools and main ask the operations, never these, or they
// would ask a raw question an operation answers with what it checks
// beside. Being unexported kept them inside the wiki; the list keeps them
// there now that they are exported. Step 4.3-M1 moved them to package
// internal/access (Access.ChangeGrants … Access.UnsavedFiles after
// Access.WriteSpaceFile were exported then, for the wiki's tests); a name
// declared at the top is denied as package access declares it and as any
// forwarder the wiki might declare again. AuthCodes,
// exported before and written by the web, isn't one of them. Written out,
// so that a later rename fails the guard (each name must still be there)
// instead of emptying it.
var accessExports = []string{
	"Access.AddressedPlace", "Access.AdminAt", "Access.AppendSpaceLog", "Access.ByParts", "Access.CapRefused", "Access.CarriedWith",
	"Access.ChangeSpaceFile", "Access.DropUnsaved", "Access.EditHeldSpaceFile", "Access.WriteHeldSpaceFile",
	"Access.EndGoneUsersGrants", "Access.EveryPart", "Access.EveryPrivateSpace", "Access.FileStore", "Access.EveryReaderAsk", "Access.FolderHasHistory", "Access.HistoryHas", "Access.LogOfStores",
	"Access.HistoryOfRel", "Access.HistoryIn", "Access.HistoryKeys", "Access.HistoryMarks", "Access.HistoryOfVersion", "Access.HistoriesIn",
	"Access.FolderLabel", "Access.FolderLies", "Access.FolderUse",
	"Access.ForgetGuideReadings", "Access.GuidePullRefused", "Access.GuidePullsRefused", "Access.GuideAtTopNow", "Access.GuideRefused",
	"Access.HasPrivate", "Access.HeldSpaceFile", "Access.HideCommitNames", "Access.HideSourceNames", "Access.IsGroupHome",
	"Access.IsPrivateHome", "Access.IterPagesStrict", "Access.KeepUnsaved", "Access.KeptFolder", "Access.KeptNowhere", "Access.ListPeople", "Access.ListsOwnerAt",
	"Access.LockSpaceFile", "Access.Losers", "Access.MainSpaceFileThere",
	"Access.MayRestore", "Access.MayWriteTaskFiles", "Access.Members", "Access.MovePullsRefused",
	"Access.OfferedTitle", "Access.OwnerHolds", "Access.OwnersWritten", "Access.PagesAround", "Access.PartPages", "PartUnlisted", "PartUnlisted.Error", "PartUnlisted.Err", "PartUnlisted.Folder", "PartUnlisted.Unwrap", "Access.PastSeer", "Access.PinOwners",
	"Access.PlaceLeftRefused", "Access.PlaceOnDisk", "Access.PlacePeople", "Access.ReachesLess", "Access.ReadersAmong", "Access.RegroupGrants",
	"Access.RoleChanges",
	"Access.SeenFiles", "Access.SeenFolders", "Access.SeenPartsScope", "Access.PastFolders", "Access.SeenScope", "Access.SeersAmong", "Access.SeesFile",
	"Access.SeesIn", "Access.SeesTaskFiles", "Access.SeesTasksAt", "Access.SettingsUnder", "Access.SpaceFileCutOff",
	"Access.PagesUnopened", "Access.SpaceListNames", "Access.SpaceFileNow", "Access.SpaceWords", "Access.RemoveHeldSpaceFile", "Access.LogSpaceDeleted", "Access.TakeSpaces", "Access.TakeSpacesNow", "Access.TaskFilesFolders",
	"Access.TaskFolderAnywhere", "Access.TaskFolderHolds", "Access.TaskPrivateSpaces", "Access.TaskSpaces", "Access.UnderBoth", "Access.UnderOneSet",
	"Unlisted", "Unlisted.Failed", "Unlisted.FailedParts", "Unlisted.Has", "Unlisted.SeenBy", "Access.UnsavedBy", "Access.UnseenAtTop", "Access.WalkMainPages",
	"Access.WalkPages",
	"Access.WikiGuidePulls", "Access.WikiRoot", "Access.WriteMainSpaceAtStart", "Access.WriteMainSpaceUntaken",
	"Access.WritesIn", "Access.WriteSpaceFile", "Access.WriteTombstone",
	// The old layout's reading free of an Access, for the format (internal/reformat, design-6c settled 13.17 D),
	// and the connections' limits renamed by its --rename.
	"OneStorePlaceOf", "OneStoreTaskFolderOwner", "SpacesKept", "SpaceFilesUnread", "GrantsRenamed",
	// The new layout's reading and a place's readers free of an Access, for the format's readers check (reformat/readers.go).
	"SpaceStoresPlaceOf", "PlaceReadersIn",
	// The spaces' files read for spaces' operations (spacefileread.go).
	"Access.HasPrivateSpaceFiles", "Access.ReadSpace", "Access.ReadSpaceFile", "Access.SpaceFileNames", "Access.SpaceFileThere", "Access.SpacesLog", "Access.WithSpaceFiles",
	// Operations listed for the doors once, which no door calls now:
	// content, the wiki and their tests ask them (HideNames and PlaceWho
	// only tests).
	"Access.CanSeeInHistory", "Access.CanSeeInHistoryAt", "Access.ClaimUnsaved", "Access.EndedPlaces",
	"Access.HistoryPlaceOf", "Access.SpaceTopByName", "Access.OwnPrivateTop", "Access.MainSpace", "Access.HideNames", "Access.OnePast", "Access.OwnPrivate", "Access.PlaceWho", "Access.PrivateHomeSlug",
	"Access.ChangeGrants", "Access.Closed", "Access.ClosedTo", "Access.EditSpaceFile", "Access.GrantsPath", "Access.GuidePage",
	"Access.GuidePulls", "Access.KeepsUnsaved", "Access.LoadUnsaved", "Access.Member",
	"Access.NamesListUnseen", "Access.PlaceMark", "Access.ReadGuidePulls", "Access.SpaceLists", "Access.UnsavedFiles",
	"Access.WriteUnsaved", "PastSeer.Ac", "PastSeer.At", "PastSeer.ReadsStore", "PastSeer.Seer",
	"AccountGone", "Deref", "EntryWords", "ErrReadOnly", "GroupSpaceEntries", "HomeText",
	"ListWords", "MemberChoicesOf", "MemberWords", "NamesAnd", "NamesOr", "NewAccess", "OwnerHeld",
	"PastSeer", "PlaceSign", "Prefixed", "PrivateHomeText", "PrivateSpaceHomeText", "SpacePlace", "SpacesFolderKey",
	"UnreadableTasks", "UploadedBy", "UsersNamed",
	// The rest that no door uses (4.4): the type and its embedded store,
	// Place's former methods the doors didn't call (Finds, Own,
	// RestoredBy), the wiki's helpers and the messages of its refusals, which
	// the doors get from its operations.
	"Access", "Access.Store", "Access.Finds", "Access.Own", "Access.OwnUnsaved", "Access.RestoredBy", "GroupHomeText", "ImportDepth",
	"MsgGroupNameKept", "MsgGroupNotUser", "MsgGuide", "MsgListChangedHidden",
	"MsgListGroupNotMember", "MsgListNoPrivateSpace", "MsgNoPage", "MsgNoPrivate", "MsgPrivateGoing", "Access.PrivateRefused", "MsgPlaceWhoNobody",
	"MsgSpaceEndedClosed", "MsgSpaceEndedPrivate", "MsgSpaceGuide", "MsgSpaceName", "MsgSpaceReadsOnly",
	"MsgSpaceNameTaken", "MsgSpaceTitleBad", "MsgVisitor", "NamesList", "PlaceName", "PullsNearestFirst", "ReplaceName", "SaysListCameTo",
	"WritersOf",
	// The fields of WritersOf.
	"WritersOf.Names", "WritersOf.Readers",
	// Listed for the doors once and never forwarded to them: only pages and
	// spaces use them (a guide's place at the top, the guides' file names,
	// a pull's target), and a door that imports package access would
	// otherwise reach them, GuideFiles' entries too.
	"GuideAtTop", "GuideFiles", "PullTarget",
}

// accessForDoors: the exported names of package access that web, mcp, main
// and wikitest may use, in accessExports' form. With it every exported
// method of a type of package access (bar those promoted onto Access from
// the store, which TestTheStoreIsReachedThroughTheWiki holds), every
// exported field of one (promoted ones too) and every exported name at package access's top
// is on one list or the other
// (TestEveryAccessNameIsOnAList): one exported later fails until it is put
// on one. Nothing goes here that a door doesn't need.
var accessForDoors = []string{
	// The wiki's own operations, exported methods and fields of Wiki at
	// 49b92dcc and moved onto Access in 4.3, which the doors called as wk.X.
	"Access.AdminWrites", "Access.AuthCodes", "Access.CanFind", "Access.CanManageList", "Access.CanSee",
	"Access.CanSeeList", "Access.CanSeePath", "Access.CanSeeTask",
	"Access.CanWrite", "Access.CanWriteList", "Access.ChangesNothing",
	"Access.EndGrantOf", "Access.FolderTargets", "Access.GrantOf", "Access.GroupHomeSlug", "Access.GroupKept",
	"Access.GroupOffered", "Access.GroupPlace", "Access.GuideWhose",
	"Access.HomeGoing", // why an assistant's user has no private folder: it is being deleted
	"Access.InQuicknote", "Access.IsQuicknote", "Access.IterPages", "Access.LacksPrivate", "Access.ListMembers",
	"Access.ListedAround", // the pages a tool judges a link by, and what of them the asker sees that could not be listed
	"Access.ListSeenBy", "Access.ListSpaceSaid", "Access.ListSpacesReached", "Access.MainLabel",
	"Access.MarkLabel", "Access.MayLeave", "Access.MayMakeGroup", "Access.MayMakePageIn", "Access.MayPutAt",
	"Access.MayWriteTasks", "Access.MayWriteTasksAt", "Access.MenuSpaces", "Access.NewGrant", "Access.NewListSpaces",
	"Access.OwnerPlace", "Access.OwnsTasksAt", "Access.PageMark",
	"Access.PageSeenBy", "Access.PageStore", "Access.PageWalks", "Access.PlaceAt", "Access.PlaceCrumb", "Access.PlaceIn", "Access.PlaceOf",
	"Access.PlaceSeers", "Access.PrivateFolder", "Access.PrivatePlaces",
	"Access.PrivateSpaceHome", "Access.PrivateSpaceTitle", "Access.PrivateSpaces", "Access.PrivateWhere",
	"Access.PublicMode", "Access.PublicModeIn", "Access.ReachGrant", "Access.ReachSaid", "Access.ReadGrants", "Access.ReadOnly",
	"Access.ReadOnlyWhy", "Access.RefreshGrant", "Access.RevokeGrants", "Access.RevokeGrantsOf", "Access.SafePath", "Access.SafeSlug", "Access.SeenPagesStrict",
	"Access.SetSpaceMembers", "Access.SetSpaceTitle", "Access.SharedNewOffer", "Access.SortedPages", "Access.Space",
	"Access.SpaceGuidesReading", "Access.SpaceLabel", "Access.SpaceNames", "Access.SpaceOrder", "Access.SpacePlaces",
	"Access.SpaceTitle", "Access.SpaceTop", "Access.SpacesFor", "Access.SpacesWritten", "Access.StartWalk", "Access.StrayMarks",
	"Access.StrayMarksLine", "Access.StrayPrivate", "Access.StraySpaces", "Access.TaskFiles", "Access.UserGrant",
	"Access.VisiblePages", "Access.VisibleSlugs", "Access.WhoOpens", "Access.WhoSees", "Access.WikiGuideReading",
	"Access.WritablePagesStrict", "Access.WriteGroupSpaces", "Access.WriteMainSpace", "Access.WriteRefused", "Access.WritersSaid",
	// The admin page's notice of open sequences (design-4, open point 8
	// (b)): the store's list narrowed to what the admin reads, refused to
	// anyone else.
	"Access.OpenSequencesSeen",
	// Where a space's home is opened (6e-reds C: the home a private
	// space's link leads to is the layout's, so asked of Access, not of
	// the place alone): the switcher's menu of private spaces.
	"Access.HomeURL",
	// The rules a space's store is held to under SpaceStores, by which zonewiki
	// space adopt's report judges the paths a space would never show (design-8 4.6).
	"Access.SpaceStoreRules",
	// Methods of place.Place and people.Settings at 49b92dcc moved onto
	// Access in 4.3, which the doors called as p.Sees(wk, u) and now as
	// wk.Sees(p, u).
	"Access.IsViewer", "Access.ManagesGroup", "Access.OwnedBy", "Access.Sees", "Access.Theirs", "Access.Within",
	"Access.Writes",
	// The names the wiki forwarded as wiki.X (accessnames.go, gone since
	// Wiki holds its Access as a field: the doors name them access.X), each
	// used above the wiki; MsgReadOnly and MsgReadOnlyConnection, which
	// messages.go still forwards as wiki.X with the catalog's keys (held by
	// TestMessagesAreTheCatalogs), and the doors name so.
	// A door reads the variables among them and never assigns one
	// (TestOnlyTheWikiAsksTheAccessLayer).
	"AccessLifetime", "AsUser", "Asker", "AuthCode", "Choice", "Crumb", "ErrGrantChanged", "ErrNoGrant", "FolderTarget",
	"Grant", "GrantTokens", "GroupHomeURL", "GroupNameTaken", "GroupTakenMsg", "GroupsNamed",
	"GuideReading", "GuideSlug", "ImportRE", "KnownGroups", "Less", "LinkMark",
	"Mark", "MarkedAs", "MsgReadOnly", "MsgReadOnlyConnection", "NewFrom", "NewFromRE", "OneGroupName", "Owner",
	"SameHash", "SpaceKey", "Task",
	// A place's sign as a character: the folder view's window title, which
	// is text alone (foldersweb.go folderPage).
	"SignedText",
	// The words of who sees a space, in web's New list… as in Move folder….
	"WhoSeesText",
	// Methods of the types wiki forwards, exported in wiki at 49b92dcc: a
	// grant's or a narrowing's asker and comparison (Grant has Less's), and
	// a guide reading's answers; UnmarshalJSON, which encoding/json calls.
	"Grant.Asker", "Grant.Beyond", "Grant.UnmarshalJSON", "GuideReading.Counts", "GuideReading.Pulls",
	"GuideReading.Reads", "Less.Asker", "Less.Beyond",
	// The fields of the types wiki forwards: data the doors are handed and
	// fill (a grant's, a code's, a mark's), Grant's own and its Less's.
	"AuthCode.Again", "AuthCode.Challenge", "AuthCode.Client", "AuthCode.ClientHash", "AuthCode.Expires", "AuthCode.Grant",
	"AuthCode.Less", "AuthCode.RedirectHost", "AuthCode.RedirectURI", "AuthCode.Stamp", "AuthCode.Taken", "AuthCode.User",
	"Choice.Label", "Choice.Value", "Crumb.Folder", "Crumb.Href", "Crumb.Label", "Crumb.Sign", "FolderTarget.Folder", "FolderTarget.Title", "Grant.Access",
	"Grant.AccessExpires", "Grant.Client", "Grant.ClientHash", "Grant.ID", "Grant.Less", "Grant.Made", "Grant.NoPrivate",
	"Grant.PrevRefresh", "Grant.ReadOnly", "Grant.Redirect", "Grant.Refresh", "Grant.RefreshExpires", "Grant.Spaces",
	"Grant.Used", "Grant.User", "GrantTokens.Access", "GrantTokens.Refresh", "Less.NoPrivate", "Less.ReadOnly", "Less.Spaces",
	"Mark.Href", "Mark.Label", "Mark.Tip", "Mark.Title",
	// The routes' gate by a page's name that asks no file of a store that
	// keeps none (B6.8c1a): the web's, where SafePath was asked for a name.
	// And the key a page's name has there (B6.8c3a: moved from content, so
	// access's guide checks and the writes name a page alike): the web's
	// history and mcp's write tools name a page by it.
	"Access.PageNamed", "Access.PagePathKey",
	// The one gate of a typed name for its asker (6e-probe): the name
	// rules, then whether they see its place, then the store, so a place
	// they can't see answers as one that isn't there; the MCP and web
	// doors ask it before the store of a name they're handed.
	"Access.FolderNameFor", "Access.NameFor", "Naming", "NameRefused", "NameUnseen", "NameUnkept", "NameUnjudged", "NameKept",
	// Where an address from before the wiki's format leads, one rule for
	// the doors: said only of a page, or a folder with one, the asker sees.
	"Access.OldFolder", "Access.OldSlug",
	// Who has My tasks, one rule for the tasks' seed and the doors that
	// draw My tasks, its links and its views (a viewer has none).
	"Access.HasMyTasks",
	// The space whose home a page is, in the words the import form takes:
	// a new space's home offers an import into it (wiki.SpaceImport).
	"Access.HomeFor",
	// The place and file an address of an upload names, in any of its
	// forms (6a2): the routes of uploads, and read_file's and a page's
	// Files' UploadFile, ask it before Sees.
	"Access.UploadAt",
	// A clone of a space's history (step 9): the door to /git/ asks once
	// per request, the judge and the store's run in one call, and answers
	// by its verdict, the words of a closed one in git's ERR line.
	"Access.Clone", "CloneAnswer", "CloneAnswer.Verdict",
	"CloneVerdict", "CloneNotThere", "Clones",
}

// TestOnlyTheWikiAsksTheAccessLayer: no package of go/ but go/internal/wiki
// (with its layers content, search, news and spaces) and go/internal/access
// (their tests, internal/wiki/wikitest, web, mcp, main and the rest, test
// files included) uses a name of accessExports. Each package is type-checked
// with its tests against readTypedSource's packages, and a use is matched by
// the object it names, so wk.Access.SeesIn, or search's sr.SeesIn promoted
// through its Content's Shared, counts and a name of the web's own spelled the same
// doesn't; an interface method of the package's own named as one of Access's
// counts too, since a *wiki.Wiki held as that interface would answer it.
// Of the wiki's layers (content, shared, pages, tasks, search, news,
// spaces) and their tests, only shared names access.NewAccess
// (accessMaker): a second Access would have a task store of its own.
// What it doesn't see: a call by reflection (MethodByName), an interface
// declared in a file not built on linux (checkLayerFolderWithTests skips one
// that imports nothing of Zonewiki's), in package wiki or in the standard
// library, and interfaces naming a method of OwnerHeld or PastSeer. And no
// package but access itself, the wiki and its layers included, names a
// variable of package access's top other than as an argument of errors.Is
// or as accessVarReads lists (a regexp's match, an entry read, a refusal
// returned, each where it is used today), parentheses looked through:
// access.NewFromRE decides what a private place's link makes,
// access.ErrNoGrant is what its grants' check returns, and the doors name
// them since Wiki holds its Access as a field (they had the wiki's copies
// before, of the same pointers). errors.Is is told by the function it
// names, in the wiki's tests (untyped) by a file that imports errors by its
// own name and names errors no other way (accessErrorsIsIn). Not seen: a
// change through reflection or unsafe, by errors.Is's err (an Is method of
// its own is handed the variable: access's errors have no field it could
// set), or by a caller of spaces' group operation through the refusal it
// returned (ErrReadOnly).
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
	found, named, uses, varUses := map[string][]string{}, map[string][]string{}, 0, 0
	newAccess, made := im.pkgs["zonewiki/internal/access"].Scope().Lookup("NewAccess"), []string(nil)
	if newAccess == nil {
		t.Fatal("package access declares no NewAccess: the guard can't tell who makes an Access")
	}
	var checked []string
	for _, dir := range goFolders(t) {
		// internal/search: a layer of the wiki's own, as content is (Wiki
		// holds it as a field): which places' docs an asker finds is its index's.
		// internal/news: the same (Wiki holds it as a field): who reads a page,
		// asked for each person it tells. internal/spaces: the same (Wiki
		// holds it as a field): it asks the access layer for every operation.
		if dir == "internal/access" {
			continue
		}
		if dir == "internal/wiki" { // its tests import wikitest, which imports it: read apart (accessVarUsesInTheWiki)
			varUses += accessVarUsesInTheWiki(t, im.pkgs["zonewiki/internal/access"], named)
			continue
		}
		if dir == "internal/content" || dir == "internal/shared" || dir == "internal/pages" || dir == "internal/tasks" || dir == "internal/search" || dir == "internal/news" || dir == "internal/spaces" {
			info := checkLayerFolderWithTests(t, im, dir, "faultpoints") // content's and the wiki's fault points' tests too
			varUses += accessVarUses(im.s.fset, im.s.files, dir, accessObjOf(info), named)
			if dir != accessMaker {
				accessMadeIn(im.s.fset, info, newAccess, &made)
			}
			continue
		}
		info := checkLayerFolderWithTests(t, im, dir)
		varUses += accessVarUses(im.s.fset, im.s.files, dir, accessObjOf(info), named)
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
			if name, ok := denied[obj]; ok && !(dir == "internal/reformat" && slices.Contains(accessForReformat, name)) {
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
	if varUses == 0 {
		t.Fatal("no variable of package access was seen named in the packages checked: the guard would pass whatever they do with one")
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		t.Errorf("%s is used outside the wiki (%s): it is the access layer's, which only the wiki's own layers ask. "+
			"Call the wiki's operation that asks it instead.", name, strings.Join(found[name], ", "))
	}
	if len(made) > 0 {
		slices.Sort(made)
		t.Errorf("access.NewAccess is named in a layer of the wiki (%s): only %s makes the wiki's one Access (the "+
			"one its Shared embeds), and a second would have its own task store and codes beside it. Use the Access the layer holds.",
			strings.Join(made, ", "), accessMaker)
	}
	for _, name := range slices.Sorted(maps.Keys(named)) {
		slices.Sort(named[name])
		t.Errorf("%s is named outside package access other than as accessVarReads lets its folder (%s): it is access's own, "+
			"which its decisions read; read it only so (or list a new read-only form with why), and never change it.", name, strings.Join(named[name], ", "))
	}
}

// accessForReformat: the names of accessExports the format's pure parts
// (internal/reformat) use besides the wiki (design-6c settled 13.17 D):
// the old layout's reading of a path and of a task folder, the new
// layout's of a path and a place's readers (the readers check), the spaces the settings keep,
// free of an Access, so that the format reads a stopped wiki as a running
// one does, and the connections' limits a --rename renames. They answer
// with no asker; the doors stay refused them.
var accessForReformat = []string{"OneStorePlaceOf", "OneStoreTaskFolderOwner", "SpacesKept", "SpaceFilesUnread", "GrantsRenamed", "SpaceStoresPlaceOf", "PlaceReadersIn"}

// accessMaker: the one layer of the wiki that names access.NewAccess
// (shared.New makes the Access its Shared embeds, which the wiki holds as
// wk.Access). Beside it only access itself and the wiki (its code, and
// accessstruct_test.go, which checks NewAccess refuses a nil hook) name
// it, and the doors are refused it as every name of accessExports.
const accessMaker = "internal/shared"

// accessMadeIn: appends to made the place of each use of newAccess in info.
func accessMadeIn(fset *token.FileSet, info *types.Info, newAccess types.Object, made *[]string) {
	for id, obj := range info.Uses {
		if obj == newAccess {
			at := fset.Position(id.Pos())
			*made = append(*made, fmt.Sprintf("%s:%d", at.Filename, at.Line))
		}
	}
}

// accessVarReads: the only ways a variable of package access's top may be
// named outside access (TestOnlyTheWikiAsksTheAccessLayer), each with the
// folders that may (nil: any): "X.M" the variable as the receiver of a call
// of its method M; "X[]" an entry of the map X, whose entries are of a
// basic type, read: not on an assignment's left, ++ or --, a range's key or
// value, a unary operator's operand; "X return" the variable as one of a
// return's results. Parentheses are looked through on every side, so
// (access.GuideFiles[k]) = true is the write it is. Every other appearance
// is reported, whatever it does: taken into a local, passed, converted,
// its address taken or dereferenced, deleted from, ranged over, an index of
// another, a method value, any other method; so a way to change access's
// own variables (*access.NewFromRE = …, access.ImportRE.Longest(),
// delete(access.GuideFiles, …)) can't pass unlisted. errors.Is(err,
// access.ErrX) reads a variable anywhere.
var accessVarReads = map[string][]string{
	// A regexp's read-only matches: the web's ?from= of a new page's link
	// (routes.go), the tools' guide import lines (mcpguides.go).
	"NewFromRE.MatchString":       nil,
	"ImportRE.FindStringSubmatch": nil,
	// An entry read (not written) of the guides' names: pages' guide
	// names and import, spaces' share of a folder's guides.
	"GuideFiles[]": {"internal/pages", "internal/spaces"},
	// The refusal returned as it is: spaces' group operation on a viewer.
	"ErrReadOnly return": {"internal/spaces"},
}

// accessVarUses: adds to found, under "access.X", each place where a file of
// dir among files names a variable X of package access's top other than as
// accessVarReads lets dir; obj answers the object an identifier or a
// selector names (nil for none). It answers how many such names it read, so
// that a guard that reads none fails.
func accessVarUses(fset *token.FileSet, files map[string]*ast.File, dir string, obj func(ast.Expr) types.Object, found map[string][]string) int {
	allowed := func(form string) bool {
		dirs, ok := accessVarReads[form]
		return ok && (dirs == nil || slices.Contains(dirs, dir))
	}
	// read: whether v, named by e, is read as listed. Parentheses are looked
	// through on every side: parent is the nearest node above e that is no
	// ParenExpr and grand the nearest above parent, and e and p stand for
	// what they hold as their child, parentheses included, so a write
	// spelled (access.GuideFiles[k]) = true is the write it is.
	read := func(v *types.Var, e ast.Expr, parent ast.Node, p ast.Expr, grand ast.Node) bool {
		switch par := parent.(type) {
		case *ast.CallExpr:
			f, _ := obj(ast.Unparen(par.Fun)).(*types.Func)
			return slices.Contains(par.Args, e) && f != nil && f.Pkg() != nil && f.Pkg().Path() == "errors" && f.Name() == "Is"
		case *ast.SelectorExpr:
			call, ok := grand.(*ast.CallExpr)
			return ok && call.Fun == p && allowed(v.Name()+"."+par.Sel.Name)
		case *ast.IndexExpr:
			// An entry of a map of a basic type is a value no one can
			// change but by writing the entry: a map of anything else, or
			// a slice (whose entry has an address), isn't read so.
			if m, ok := v.Type().Underlying().(*types.Map); !ok {
				return false
			} else if _, ok := m.Elem().Underlying().(*types.Basic); !ok {
				return false
			}
			switch g := grand.(type) {
			case *ast.AssignStmt:
				if slices.Contains(g.Lhs, p) {
					return false
				}
			case *ast.IncDecStmt, *ast.UnaryExpr:
				return false
			case *ast.RangeStmt:
				if g.Key == p || g.Value == p {
					return false
				}
			}
			return allowed(v.Name() + "[]")
		case *ast.ReturnStmt:
			return allowed(v.Name() + " return")
		}
		return false
	}
	seen := 0
	for name, f := range files {
		if path.Dir(filepath.ToSlash(name)) != dir {
			continue
		}
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return false
			}
			if e, ok := n.(ast.Expr); ok {
				if v, ok := obj(e).(*types.Var); ok && v.Pkg() != nil && v.Pkg().Path() == "zonewiki/internal/access" && v.Parent() == v.Pkg().Scope() {
					seen++
					// Up from e past its parentheses to parent, then from
					// parent past its own to grand.
					i, child := len(stack)-1, e
					for ; i >= 0; i-- {
						if _, ok := stack[i].(*ast.ParenExpr); !ok {
							break
						}
						child = stack[i].(ast.Expr)
					}
					var parent, grand ast.Node
					var p ast.Expr
					if i >= 0 {
						parent, p = stack[i], nil
						if pe, ok := parent.(ast.Expr); ok {
							p = pe
						}
						for i--; i >= 0; i-- {
							if _, ok := stack[i].(*ast.ParenExpr); !ok {
								break
							}
							p = stack[i].(ast.Expr)
						}
						if i >= 0 {
							grand = stack[i]
						}
					}
					if !read(v, child, parent, p, grand) {
						at := fset.Position(e.Pos())
						found["access."+v.Name()] = append(found["access."+v.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
					}
					return false
				}
			}
			stack = append(stack, n)
			return true
		})
	}
	return seen
}

// accessObjOf: obj for accessVarUses by info, the type-checked uses: what
// an identifier, or a selector's name, names.
func accessObjOf(info *types.Info) func(ast.Expr) types.Object {
	return func(e ast.Expr) types.Object {
		if sel, ok := e.(*ast.SelectorExpr); ok {
			e = sel.Sel
		}
		if id, ok := e.(*ast.Ident); ok {
			return info.Uses[id]
		}
		return nil
	}
}

// accessVarUsesInTheWiki: accessVarUses for the wiki (go/internal/wiki),
// whose tests can't be type-checked beside the packages read once
// (doorsNamedInTheWiki): its code by readTypedSource's uses, its tests by
// each selector X on their import of package access (its variable X) and
// errors.Is where accessErrorsIsIn finds it the package's. An import of
// either under another name is reported.
func accessVarUsesInTheWiki(t *testing.T, access *types.Package, found map[string][]string) int {
	t.Helper()
	s := readTypedSource(t)
	seen := accessVarUses(s.fset, s.files, "internal/wiki", accessObjOf(s.info), found)
	tests, err := filepath.Glob("internal/wiki/*_test.go")
	if err != nil || len(tests) == 0 {
		t.Fatalf("the wiki's tests weren't found (%v): the guard would pass whatever they name", err)
	}
	fset, files := token.NewFileSet(), map[string]*ast.File{}
	isErrorsIs := map[*ast.SelectorExpr]bool{}
	for _, file := range tests {
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatalf("%s: %v: the guard can't tell what it names", file, err)
		}
		files[file] = f
		importsErrors := false
		for _, imp := range f.Imports {
			if (imp.Path.Value == strconv.Quote(access.Path()) || imp.Path.Value == `"errors"`) && imp.Name != nil {
				t.Errorf("%s imports %s as %s, so the guard can't tell its names: import it by its own name.", file, imp.Path.Value, imp.Name.Name)
			}
			importsErrors = importsErrors || imp.Path.Value == `"errors"` && imp.Name == nil
		}
		for sel, ok := range accessErrorsIsIn(f) {
			isErrorsIs[sel] = ok && importsErrors
		}
	}
	errorsIs := types.NewFunc(token.NoPos, types.NewPackage("errors", "errors"), "Is", nil)
	return seen + accessVarUses(fset, files, "internal/wiki", func(e ast.Expr) types.Object {
		if sel, ok := e.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "access" {
				return access.Scope().Lookup(sel.Sel.Name)
			} else if isErrorsIs[sel] {
				return errorsIs
			}
		}
		return nil
	}, found)
}

// accessErrorsIsIn: each selector errors.Is of f, untyped, with whether it
// is the package's: so only when f names errors nowhere but as a
// selector's package (a declaration of its own, a parameter, a field, a
// key, x.errors all name it so), since a package's name can be used no
// other way. A file that also imports errors by that name (the caller's
// part) keeps the package from declaring errors in any of its files: Go
// refuses a name declared in a file's block and its package's both.
func accessErrorsIsIn(f *ast.File) map[*ast.SelectorExpr]bool {
	sels, asPackage, other := map[*ast.SelectorExpr]bool{}, map[*ast.Ident]bool{}, false
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "errors" {
				asPackage[x] = true
				if sel.Sel.Name == "Is" {
					sels[sel] = true
				}
			}
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "errors" && !asPackage[id] {
			other = true
		}
		return true
	})
	for sel := range sels {
		sels[sel] = !other
	}
	return sels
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

// TestEveryAccessNameIsOnAList: each exported method package access declares
// for one of its types and each exported field of one (promoted from an
// embedded type too) and each exported name at its top is on accessExports or
// on accessForDoors, not on both, and each name of accessForDoors is still
// declared, as TestOnlyTheWikiAsksWhoIsInWhat holds package people. Without
// it accessExports would be a list of names denied, and a name exported
// later would be open to the doors as wk.X.
func TestEveryAccessNameIsOnAList(t *testing.T) {
	readTypedSource(t)
	access := typedSource.im.pkgs["zonewiki/internal/access"]
	if access == nil {
		t.Fatal("package access wasn't read: the guard would pass whatever the source says")
	}
	if _, ok := access.Scope().Lookup("Access").(*types.TypeName); !ok {
		t.Fatal("package access declares no type Access: name what it is now")
	}
	exported := map[string]bool{}
	for _, name := range access.Scope().Names() {
		if ast.IsExported(name) {
			exported[name] = true
		}
	}
	// Every method package access declares that a value of one of its types
	// answers, promoted from an embedded type at any depth too (a method
	// of an unexported type embedded in Access is wk.X as much as one of
	// Access's own), as "Type.Method"; the store's promoted ones are package
	// store's, which TestTheStoreIsReachedThroughTheWiki holds.
	for _, name := range access.Scope().Names() {
		named, ok := access.Scope().Lookup(name).(*types.TypeName)
		if !ok || named.IsAlias() {
			continue
		}
		var recv types.Type = types.NewPointer(named.Type())
		if types.IsInterface(named.Type()) {
			recv = named.Type()
		}
		for sel := range types.NewMethodSet(recv).Methods() {
			if m := sel.Obj(); m.Exported() && m.Pkg() == access {
				exported[name+"."+m.Name()] = true
			}
		}
	}
	// Every exported field of a type of package access, promoted from a
	// struct embedded at any depth too (a type of access's, an alias of an
	// anonymous struct, a pointer to either, an instance of a generic one),
	// as "Type.Field": a field the doors are handed is read or called as
	// v.X as much as a method is. The store's promoted ones are package
	// store's, as above.
	for _, name := range access.Scope().Names() {
		if named, ok := access.Scope().Lookup(name).(*types.TypeName); ok && !named.IsAlias() {
			for _, field := range accessFieldsOf(named.Type(), access, map[*types.Struct]bool{}) {
				exported[name+"."+field] = true
			}
		}
	}
	listed := map[string]bool{}
	for _, name := range accessExports {
		listed[name] = true
	}
	for _, name := range accessForDoors {
		switch {
		case listed[name]:
			t.Errorf("%s is on accessExports and on accessForDoors: it is one or the other.", name)
		case !exported[name]:
			t.Errorf("accessForDoors lists %s, which package access doesn't declare (exported): take it out, or name what it is now.", name)
		}
		listed[name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(exported)) {
		if !listed[name] {
			t.Errorf("package access exports %s, which is on neither accessExports nor accessForDoors: put it on accessExports "+
				"(only the wiki may use it), or, if a door needs it, on accessForDoors with the reason.", name)
		}
	}
}

// accessFieldsOf: the names of the exported fields of typ's struct (none
// if it is no struct), and of those of each struct embedded in it at any
// depth, looked at by its structure (types.Unalias, pointer, Underlying)
// rather than its spelling, so that no way of embedding one hides it; one
// of a named type of another package is that package's, and left out.
func accessFieldsOf(typ types.Type, access *types.Package, seen map[*types.Struct]bool) []string {
	typ = types.Unalias(typ)
	if p, ok := typ.Underlying().(*types.Pointer); ok {
		typ = types.Unalias(p.Elem())
	}
	if n, ok := typ.(*types.Named); ok && n.Obj().Pkg() != access {
		return nil
	}
	st, ok := typ.Underlying().(*types.Struct)
	if !ok || seen[st] {
		return nil
	}
	seen[st] = true
	var names []string
	for f := range st.Fields() {
		if f.Exported() {
			names = append(names, f.Name())
		}
		if f.Embedded() {
			names = append(names, accessFieldsOf(f.Type(), access, seen)...)
		}
	}
	return names
}
