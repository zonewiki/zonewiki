package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// contentDoors: exported names of the packages below the wiki that content
// was split into (shared, pages, tasks, content), each with why no package
// above them but the wiki may name it: it lands, reads or writes without
// asking the access layer, as its caller has asked (X1's review, M1), or it
// is exported only so that those four reach each other. Wiki's fields
// Shared, Pages, Tasks and Content are exported, so each is reachable from
// *wiki.Wiki (wk.Shared.LandFiles) with nothing in the compiler to stop
// the web, the tools, main, search, news or spaces from calling it. The
// names of package search that hand out docs of every place, or keep them,
// are doors as well, for all but search itself. Beside these, every method
// of Shared, Pages, Tasks, Content or Search named Land… or …Locked is a door too
// (TestNoContentDoorIsNamedAboveIt). A name in "Type.Member" form, found
// in whichever of the five packages declares it.
var contentDoors = map[string]string{
	"Shared.CommitThere": skipsTheAccessQuestion, "Shared.EveryTaskFile": skipsTheAccessQuestion,
	"Shared.LandApart": skipsTheAccessQuestion, "Shared.LandFiles": skipsTheAccessQuestion,
	"Shared.LandPlace": skipsTheAccessQuestion, "Shared.ListFollowsLocked": skipsTheAccessQuestion,
	"Shared.PageFile": skipsTheAccessQuestion, "Shared.ReadPage": skipsTheAccessQuestion,
	"Tasks.CatchUpTasks": skipsTheAccessQuestion, "Tasks.TaskUndoLocked": skipsTheAccessQuestion,
	"Pages.SweepAtStart": skipsTheAccessQuestion, "Pages.CleanLeftDrafts": skipsTheAccessQuestion,
	"Pages.DropStagedCopies": skipsTheAccessQuestion,
	"Tasks.NoteTaskCommit":   skipsTheAccessQuestion, "Tasks.SetUpTasks": skipsTheAccessQuestion, "Tasks.EndTasksMark": skipsTheAccessQuestion,
	"Shared.UploadOf": skipsTheAccessQuestion,
	"Shared.FileBody": skipsTheAccessQuestion, "Shared.KeepPendingPages": skipsTheAccessQuestion,
	"Shared.WatchesMoved": skipsTheAccessQuestion, "Shared.WatchPath": skipsTheAccessQuestion,
	"Content.CommitIdleDraft": skipsTheAccessQuestion, "Content.IdleDrafts": skipsTheAccessQuestion,
	"Pages.LeftDraftsDir": skipsTheAccessQuestion, "Pages.MakeHomeOp": skipsTheAccessQuestion,
	"Tasks.CommitLeftTaskFiles": skipsTheAccessQuestion, "Tasks.SeedMineTabs": skipsTheAccessQuestion,
	"Tasks.SeenPath": skipsTheAccessQuestion,
	"Req.Lists":      acrossTheSplit, "Req.Open": acrossTheSplit, "Req.Recent": acrossTheSplit,
	"Req.Pinned": acrossTheSplit, "Req.Stamp": acrossTheSplit,
	"ErrNoUpload": acrossTheSplit, "FileLand": acrossTheSplit, "FileLand.At": acrossTheSplit,
	"FileLand.Body": acrossTheSplit, "FileLand.From": acrossTheSplit, "FileLand.FromAt": acrossTheSplit,
	"FileLand.MayFail": acrossTheSplit, "FileLand.Path": acrossTheSplit, "FileLand.Size": acrossTheSplit,
	"FileLand.Text": acrossTheSplit, "filesLanded.At": acrossTheSplit, "filesLanded.D": acrossTheSplit,
	"filesLanded.Failed": acrossTheSplit, "filesLanded.Version": acrossTheSplit, "FileWrites": acrossTheSplit,
	"FileWrites.Asked": acrossTheSplit, "FileWrites.First": acrossTheSplit, "FileWrites.Tasks": acrossTheSplit,
	"listFollowIndex.ByList": acrossTheSplit, "listFollowIndex.Unfollowed": acrossTheSplit,
	"MsgListsNotSaved": acrossTheSplit, "MsgPageChangedMeanwhile": acrossTheSplit,
	"MsgPageNoHistory": acrossTheSplit, "MsgRenamePagesUnlisted": acrossTheSplit,
	"MsgRenamePageUnreadable": acrossTheSplit, "MsgTagRenameBadName": acrossTheSplit,
	"MsgTagRenameMerges": acrossTheSplit, "MsgTagRenameNewEmpty": acrossTheSplit,
	"MsgTagRenameNoTag": acrossTheSplit, "MsgTagRenameReadOnly": acrossTheSplit, "MsgTagRenameUnchanged": acrossTheSplit,
	"MsgTagRenameWhich": acrossTheSplit, "MsgTasksChangedMeanwhile": acrossTheSplit,
	"MsgUndoAlreadyPages": acrossTheSplit, "MsgUndoAlreadyPagesAndTasks": acrossTheSplit,
	"MsgUndoChangedSince": acrossTheSplit, "MsgUndoFileUnreadable": acrossTheSplit,
	"MsgUndoHowMany": acrossTheSplit, "Pages.CommitSaid": acrossTheSplit, "Pages.MetaAt": acrossTheSplit,
	"Pages.MetaPages": acrossTheSplit, "Pages.PageStamp": acrossTheSplit, "Pages.PartUnshown": acrossTheSplit, "Pages.UndoLookups": acrossTheSplit,
	"Pages.UndoRefusal": acrossTheSplit, "Pages.UndoStampNow": acrossTheSplit,
	"Pages.UploadsAsLeft": acrossTheSplit, "PendingUnknown": acrossTheSplit, "PinsApart": acrossTheSplit,
	"PlaceFiles": acrossTheSplit, "PlaceFiles.Files": acrossTheSplit, "PlaceFiles.Place": acrossTheSplit,
	"PlaceLanding": acrossTheSplit, "PlaceLanding.At": acrossTheSplit, "PlaceLanding.Place": acrossTheSplit,
	"PlaceLanding.TheirPlace": acrossTheSplit, "ReadWatched": acrossTheSplit, "Renames": acrossTheSplit,
	"Renames.Cn": acrossTheSplit, "Renames.Versions": acrossTheSplit, "Req.Context": acrossTheSplit,
	"Req.Files": acrossTheSplit, "Req.OpenRead": acrossTheSplit,
	"Req.PinnedDone": acrossTheSplit, "Req.RecentRead": acrossTheSplit, "SameUploadBytes": acrossTheSplit,
	"Shared.CatchUpTaskFiles": acrossTheSplit,
	"Shared.CommitAuthorOf":   acrossTheSplit, "Shared.CurrentPageAt": acrossTheSplit,
	"Shared.FollowsInto": acrossTheSplit, "Shared.KeptRel": acrossTheSplit,
	"Shared.LatestVersions": acrossTheSplit, "Shared.LeavesAsked": acrossTheSplit,
	"Shared.Listed": acrossTheSplit, "Shared.ListMoveQuestion": acrossTheSplit,
	"Shared.ListTasksQuestion": acrossTheSplit, "Shared.MayUndoUpload": acrossTheSplit,
	"Shared.PageInStore": acrossTheSplit, "Shared.PathWriter": acrossTheSplit,
	"Shared.PathWriterHeld": acrossTheSplit,
	"Shared.DraftHeld":      acrossTheSplit,
	"Shared.PlaceOfFile":    acrossTheSplit, "Shared.RecentCommits": acrossTheSplit,
	"Shared.RepointedApart": acrossTheSplit, "Shared.TaskFilesRewritten": acrossTheSplit,
	"Shared.TaskMoveAsked": acrossTheSplit, "Shared.UnversionedFiles": acrossTheSplit,
	"Shared.WatchDir": acrossTheSplit, "Shared.Watchers": acrossTheSplit, "SplitSeen": acrossTheSplit, "AsWritten": acrossTheSplit,
	"Tasks.LandTaskDrafts": acrossTheSplit, "Tasks.MayUndoTask": acrossTheSplit,
	"Tasks.TasksOfCommit": acrossTheSplit, "Tasks.TasksOfIDs": acrossTheSplit,
	"Tasks.TaskUndoPlan": acrossTheSplit, "TheirPlace": acrossTheSplit, "TheirPlace.Pages": acrossTheSplit,
	"TheirPlace.Regs": acrossTheSplit, "TheirPlace.Tasks": acrossTheSplit, "UndoAsk": acrossTheSplit,
	"UndoAsk.FilesIn": acrossTheSplit, "UndoAsk.ShasIn": acrossTheSplit, "UndoAsk.Stores": acrossTheSplit, "UndoAsk.Uploads": acrossTheSplit, "undoCommit.Sha": acrossTheSplit,
	"UndoPlan": acrossTheSplit, "UndoPlan.Commits": acrossTheSplit, "UndoPlan.File": acrossTheSplit, "UndoPlan.ReadTexts": acrossTheSplit,
	"UndoPlan.Unread": acrossTheSplit, "undoStep.At": acrossTheSplit, "undoStep.Body": acrossTheSplit,
	"undoStep.Size": acrossTheSplit, "UnlistedTaskFiles": acrossTheSplit, "UploadSeen.At": acrossTheSplit,
	"Watched.Pathspecs": acrossTheSplit,

	"Content.ApplyUndo": usedByTestsAlone, "Content.ChangesSeen": usedByTestsAlone, "Content.PlanUndo": usedByTestsAlone,
	"Content.TagOwners": usedByTestsAlone, "Content.UndoneTogether": usedByTestsAlone,
	"Req.ListedStats": usedByTestsAlone, "Shared.SignedIn": usedByTestsAlone, "Shared.WatchStore.By": usedByTestsAlone,
	"baseList.Texts": usedByTestsAlone, "copyLeftRefusal.Unwrap": usedByTestsAlone, "EditorSave.Path": usedByTestsAlone,
	"ImportInto": usedByTestsAlone, "ImportInto.Up": usedByTestsAlone, "LinksLeft": usedByTestsAlone, "LinksLeft.Unwrap": usedByTestsAlone,
	"Pages.CheckTarget": usedByTestsAlone, "Pages.CommitOthersDraft": usedByTestsAlone, "Pages.CommitOthersDrafts": usedByTestsAlone,
	"Pages.GivenBases": usedByTestsAlone, "Pages.IsNoshare": usedByTestsAlone, "Pages.KeepPending": usedByTestsAlone,
	"Pages.LastCommits.Wiki": usedByTestsAlone, "Pages.ListDeletedPages": usedByTestsAlone, "Pages.MetaCache": usedByTestsAlone,
	"Pages.MetaMu": usedByTestsAlone, "Pages.MovePage": usedByTestsAlone, "Pages.MoveWithLinks": usedByTestsAlone,
	"Pages.NoshareCache": usedByTestsAlone, "Pages.PageLogSeen": usedByTestsAlone, "Pages.PageMetaOf": usedByTestsAlone,
	"Pages.PlanUploads": usedByTestsAlone, "Pages.RebaseLinks": usedByTestsAlone, "Pages.RewritePageLinks": usedByTestsAlone,
	"Pages.TaskReaders": usedByTestsAlone, "Pages.UndoFileRefusal": usedByTestsAlone, "Pages.WrittenBases": usedByTestsAlone,
	"TakenText": usedByTestsAlone, "Uncommitted": usedByTestsAlone, "Uncommitted.Has": usedByTestsAlone, "undoStep.Upload": usedByTestsAlone,
	"uploadCopy.Rel": usedByTestsAlone, "uploadCopy.Src": usedByTestsAlone, "uploadCopy.There": usedByTestsAlone,
	"UploadPlan": usedByTestsAlone, "UploadPlan.Copies": usedByTestsAlone,
	"listRenamePage.Text": usedByTestsAlone, "listRenamePlan.Done": usedByTestsAlone, "listRenamePlan.Pages": usedByTestsAlone,
	"listRenamePlan.Tasks": usedByTestsAlone, "listRenameTasks.Tasks": usedByTestsAlone, "TaskRecord.Path": usedByTestsAlone,
	"Tasks.ApplyAssignee": usedByTestsAlone, "Tasks.ApplyListDelete": usedByTestsAlone, "Tasks.ApplyListRename": usedByTestsAlone,
	"Tasks.ArchiveDocsPath": usedByTestsAlone, "Tasks.Brought": usedByTestsAlone, "Tasks.Brought.By": usedByTestsAlone,
	"Tasks.CountsKept": usedByTestsAlone, "Tasks.CountsKept.Of": usedByTestsAlone, "Tasks.EnsureGeneralLocked": usedByTestsAlone,
	"Tasks.GeneralNameRefused": usedByTestsAlone, "Tasks.Hooks": usedByTestsAlone, "Tasks.ListDeleteAsked": usedByTestsAlone,
	"Tasks.ListRenameAsked": usedByTestsAlone, "Tasks.MarkSeen": usedByTestsAlone, "Tasks.MayDeleteTask": usedByTestsAlone,
	"Tasks.MineOwner": usedByTestsAlone, "Tasks.MoveListTo": usedByTestsAlone, "Tasks.MoveStatus": usedByTestsAlone,
	"Tasks.NewsFor": usedByTestsAlone, "Tasks.PinnedLists": usedByTestsAlone, "Tasks.PlanListDelete": usedByTestsAlone,
	"Tasks.PlanListRename": usedByTestsAlone, "Tasks.SaveArchiveDocs": usedByTestsAlone, "Tasks.SeenDir": usedByTestsAlone,
	"Tasks.TaskFolderElsewhere": usedByTestsAlone, "Tasks.TaskRecs": usedByTestsAlone, "Tasks.TaskRecs.Done": usedByTestsAlone,
	"Tasks.TaskRecs.Files": usedByTestsAlone, "Tasks.TaskRecs.Mu": usedByTestsAlone, "Tasks.TasksCheckedPath": usedByTestsAlone,
	"Tasks.TasksEveryReaderSees": usedByTestsAlone, "Tasks.ParseDay": usedByTestsAlone,
	"Search.DocVisible": usedByTestsAlone, "Search.HiddenDoc": usedByTestsAlone, "Search.PlaceOfDoc": usedByTestsAlone,
	"Search.ResultTarget": usedByTestsAlone, "Search.PageReads": usedByTestsAlone, "Shared.SignedInCopies": usedByTestsAlone,

	"DocIndex.Count": docsOfEveryPlace, "DocIndex.Doc": docsOfEveryPlace, "DocIndex.Ix": docsOfEveryPlace,
	"DocIndex.Own": docsOfEveryPlace, "DocIndex.Search": docsOfEveryPlace, "DocSet.Base": docsOfEveryPlace,
	"DocSet.Dead": docsOfEveryPlace, "DocSet.Delta": docsOfEveryPlace, "DocSet.Load": docsOfEveryPlace,
	"DocSet.Moved": docsOfEveryPlace, "DocSet.Path": docsOfEveryPlace, "DocSet.Reordered": docsOfEveryPlace,
	"IndexCache.File": docsOfEveryPlace, "IndexCache.Get": docsOfEveryPlace, "IndexCache.Mu": docsOfEveryPlace,
	"IndexCache.PlacePath": docsOfEveryPlace, "IndexCache.Places": docsOfEveryPlace, "IndexCache.View": docsOfEveryPlace,
	"PlaceDocs.DocSet": docsOfEveryPlace, "Search.Bm25": docsOfEveryPlace, "Search.ChunkDocCache": docsOfEveryPlace,
	"Search.ChunkDocs": docsOfEveryPlace, "Search.ChunkIndexCache": docsOfEveryPlace, "Search.DocFromMeta": docsOfEveryPlace,
	"Search.DocTexts": docsOfEveryPlace, "Search.NewDocIndex": docsOfEveryPlace, "Search.PageChunks": docsOfEveryPlace,
	"Search.PageSearchDocs": docsOfEveryPlace, "Search.SearchDocCache": docsOfEveryPlace, "Search.SearchDocs": docsOfEveryPlace,
	"Search.SearchIndexCache": docsOfEveryPlace, "Search.SearchText": docsOfEveryPlace, "Search.SemanticSource": docsOfEveryPlace,
	"Search.SemanticText": docsOfEveryPlace, "Search.TaskDocs": docsOfEveryPlace, "Search.TaskDocs.Docs": docsOfEveryPlace,
	"Search.TaskDocs.Done": docsOfEveryPlace, "Search.TaskDocs.Mu": docsOfEveryPlace, "Search.TaskSearchDocs": docsOfEveryPlace,
	"SearchDoc.HasPhrase": docsOfEveryPlace, "SearchDoc.TaskText": docsOfEveryPlace, "SearchDoc.Tk": docsOfEveryPlace,
	"SearchDoc.Tokens": docsOfEveryPlace, "PerPage": docsOfEveryPlace, "Search.SemanticForTest": docsOfEveryPlace,
}

// Why a name is one of contentDoors.
const (
	skipsTheAccessQuestion = "lands, reads or writes without asking the access layer: its caller has asked (content, the wiki)"
	acrossTheSplit         = "exported (X1) only so that shared, pages, tasks and content reach each other; the access question is their caller's"
	usedByTestsAlone       = "exported for tests: it skips the access question or a write's checks, holds what others may not see, or may; or no file outside its package uses it"
	docsOfEveryPlace       = "search's docs of every place, or an index over them, before the reader's are picked: ask Search for a reader's (Retrieve, SearchIndex, TaskDocsFor)"
)

// contentDoorFolders: the folders above the four packages, but the wiki,
// whose files go build takes may name none of contentDoors.
var contentDoorFolders = []string{".", "internal/web", "internal/mcp", "internal/search", "internal/news", "internal/spaces"}

// TestNoContentDoorIsNamedAboveIt: no file go build takes in
// contentDoorFolders (main, the web, the tools, search, news, spaces) names
// a door of shared, pages, tasks, content or (but in search) search: a
// name of contentDoors, or a method of Shared, Pages, Tasks, Content or Search
// named Land… or …Locked (but WithPagesLocked, which takes the page writes' lock itself, as the doors do). A use is matched by the
// object it names, so search's sr.LandFiles, promoted through its
// Content's Shared, counts as wk.Shared.LandFiles does.
// The wiki (go/internal/wiki) may: it is where the access question is
// asked. A method or field of those structs that no file outside its package uses
// (tests don't count, a file of the build with the tag sqlitestore does) is
// on contentDoors too, so one exported for a test alone is no way past.
// What it doesn't see: another exported name that skips the question
// and that nobody put on contentDoors (a type or a function, a method or field
// used outside its package at once: the reviewer's), tests (the wiki's, mcp's, news' tests use
// some for their setup), a call by reflection or through an interface.
func TestNoContentDoorIsNamedAboveIt(t *testing.T) {
	s := readTypedSource(t)
	pkgs := []*types.Package{s.shared, s.pages, s.tasks, s.content, s.search}
	doors := map[types.Object]string{}
	for _, pkg := range pkgs {
		if pkg == nil {
			t.Fatal("package shared, pages, tasks, content or search wasn't read: the guard would pass whatever the source says")
		}
		for obj, name := range contentExportObjects(pkg) {
			fn, isFunc := obj.(*types.Func)
			member := name[strings.LastIndex(name, ".")+1:]
			owner, _, _ := strings.Cut(name, ".")
			switch {
			case contentDoors[name] != "":
				doors[obj] = pkg.Name() + "." + name + " (" + contentDoors[name] + ")"
			case isFunc && fn.Signature().Recv() != nil && contentStructOwners[owner] && name != "Shared.WithPagesLocked" &&
				(strings.HasPrefix(member, "Land") || strings.HasSuffix(member, "Locked")):
				doors[obj] = pkg.Name() + "." + name + " (a landing or a step under a lock the caller holds)"
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(contentDoors)) {
		found := false
		for _, pkg := range pkgs {
			for _, n := range contentExportObjects(pkg) {
				found = found || n == name
			}
		}
		if !found {
			t.Errorf("contentDoors lists %s, which none of shared, pages, tasks, content and search declares (exported): take it out, or name what it is now.", name)
		}
	}
	for _, name := range contentMembersUnused(t, s, readTaggedSource(t)) {
		if contentDoors[name] == "" {
			t.Errorf("%s is exported, and no file outside its package uses it (a test's use doesn't count): unexport it, or, "+
				"where another package's tests need it, put it on contentDoors (usedByTestsAlone).", name)
		}
	}
	found, read := map[string][]string{}, map[string]bool{}
	for id, obj := range s.info.Uses {
		switch o := obj.(type) {
		case *types.Func:
			obj = o.Origin()
		case *types.Var:
			obj = o.Origin()
		}
		at := s.fset.Position(id.Pos())
		dir := path.Dir(filepath.ToSlash(at.Filename))
		if !slices.Contains(contentDoorFolders, dir) {
			continue
		}
		read[dir] = true
		if name, ok := doors[obj]; ok && obj.Pkg().Path() != "zonewiki/"+dir {
			found[name] = append(found[name], fmt.Sprintf("%s:%d", filepath.ToSlash(at.Filename), at.Line))
		}
	}
	for _, dir := range contentDoorFolders {
		if !read[dir] {
			t.Fatalf("no use of a name was read in %s: the guard would pass whatever it says", dir)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(contentDoorsNamedToday)) {
		if found[name] == nil {
			t.Errorf("%s: in contentDoorsNamedToday, and nothing above the wiki names it now: take the entry out.", name)
		}
		delete(found, name)
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		t.Errorf("%s is named above the wiki (%s): it is a door of the packages below the wiki that does what it does "+
			"without the access question, or one exported only for them, which only content and the wiki may call. "+
			"Call the wiki's or content's operation that asks the access layer instead.", name, strings.Join(found[name], ", "))
	}
}

// contentMembersUnused: the exported methods and fields of contentStructOwners'
// structs that no product file outside their package uses, in any of
// builds, sorted, in contentDoors' form. Fails where a struct has none: the
// guard would pass whatever it exports.
func contentMembersUnused(t *testing.T, builds ...*source) []string {
	t.Helper()
	unused, used, owners := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range builds {
		members := map[types.Object]string{}
		for _, pkg := range []*types.Package{s.shared, s.pages, s.tasks, s.content, s.search} {
			for obj, name := range contentExportObjects(pkg) {
				owner, _, isMember := strings.Cut(name, ".")
				if isMember && contentStructOwners[owner] {
					members[obj], unused[name], owners[owner] = name, true, true
				}
			}
		}
		for id, obj := range s.info.Uses {
			if name, ok := members[obj]; ok && obj.Pkg().Path() != "zonewiki/"+path.Dir(filepath.ToSlash(s.fset.Position(id.Pos()).Filename)) {
				used[name] = true
			}
		}
	}
	for _, owner := range []string{"Shared", "Pages", "Tasks", "Content", "Search"} {
		if !owners[owner] {
			t.Fatalf("no exported method or field of %s was found (contentStructOwners): the guard would pass whatever it exports", owner)
		}
	}
	maps.DeleteFunc(unused, func(name string, _ bool) bool { return used[name] })
	return slices.Sorted(maps.Keys(unused))
}

// contentDoorsNamedToday: the doors named above the wiki today, by
// TestNoContentDoorIsNamedAboveIt's name for them, with why; a list that
// only gets shorter. The web's task writes (tasksapi.go) work under the
// task files' lock they hold, through the tasks' steps for it:
// FindForWriteLocked and DeleteTasksLocked ask user themselves.
var contentDoorsNamedToday = map[string]string{
	"tasks.Tasks.DeleteTasksLocked (a landing or a step under a lock the caller holds)":  "the web's task writes under the task files' lock (tasksapi.go); it asks user (mayDeleteTask)",
	"tasks.Tasks.FindForWriteLocked (a landing or a step under a lock the caller holds)": "the web's task writes under the task files' lock (tasksapi.go); it finds only what user sees",
}

// contentExportObjects: each exported name a package declares, to
// its name in contentDoors' form: those at its top, the methods its
// named types declare, and their exported fields, a struct's written out
// inside one (Content.Brought's By) as of the named type that holds it.
// What its types embed of another package (the store's, access's) is
// that package's, and left out.
func contentExportObjects(pkg *types.Package) map[types.Object]string {
	out := map[types.Object]string{}
	for _, name := range pkg.Scope().Names() {
		obj := pkg.Scope().Lookup(name)
		if obj.Exported() {
			out[obj] = name
		}
		named, ok := obj.(*types.TypeName)
		if !ok || named.IsAlias() {
			continue
		}
		if n, ok := named.Type().(*types.Named); ok {
			for m := range n.Methods() {
				if m.Exported() {
					out[m] = name + "." + m.Name()
				}
			}
		}
		contentFields(named.Type().Underlying(), name, out)
	}
	return out
}

// contentFields: the exported fields of typ's struct (none if it is no
// struct) as "owner.Field", and those of a struct written out as one's type
// (a pointer to one too) as "owner.Field.Inner". A type of another package
// embedded (sync.Mutex) is that package's name, and left out.
func contentFields(typ types.Type, owner string, out map[types.Object]string) {
	if p, ok := typ.(*types.Pointer); ok {
		typ = p.Elem()
	}
	st, ok := typ.(*types.Struct)
	if !ok {
		return
	}
	for f := range st.Fields() {
		if f.Embedded() && f.Pkg() != nil {
			if n, ok := types.Unalias(f.Type()).(*types.Named); ok && n.Obj().Pkg() != f.Pkg() {
				continue
			}
			if p, ok := f.Type().(*types.Pointer); ok {
				if n, ok := types.Unalias(p.Elem()).(*types.Named); ok && n.Obj().Pkg() != f.Pkg() {
					continue
				}
			}
		}
		if ast.IsExported(f.Name()) {
			out[f] = owner + "." + f.Name()
		}
		contentFields(f.Type(), owner+"."+f.Name(), out)
	}
}

// contentStructOwners: the structs whose Land… and …Locked methods are
// doors, and whose methods and fields are used outside their package or on
// contentDoors (TestNoContentDoorIsNamedAboveIt).
var contentStructOwners = map[string]bool{"Shared": true, "Pages": true, "Tasks": true, "Content": true, "Search": true}

// contentForDoors: the names declared at package content's top that the
// doors (web, mcp, main, wikitest, and every package not below content but
// the wiki) may name as content.X: none. A door reaches the wiki's Content
// as wk.Content, without naming its type (web and mcp don't import package
// content at all: their rows in layers, TestImportsGoDown).
var contentForDoors = []string{}

// contentNotForDoors: the rest of package content's exported top-level
// names, which only the wiki (and content's own code and tests, and the
// layers above content as contentForLayers and contentForLayerTests say)
// may name: the constructors and the type. A package that made a Content
// of its own (content.New, content.NewIn, or &content.Content{}) would
// have its own Pages, Shared and Tasks, with their caches and locks,
// beside the wiki's.
var contentNotForDoors = []string{"Content", "New", "NewIn"}

// contentForLayers: what search, news and spaces, which hold the wiki's
// Content beside it, may name of package content: the type they hold it as.
var contentForLayers = map[string][]string{
	"internal/search": {"Content"}, "internal/news": {"Content"}, "internal/spaces": {"Content"},
}

// contentForLayerTests: what their tests may name besides: NewIn, which
// makes the Content of a test's own folder their test wikis rest on.
var contentForLayerTests = map[string][]string{
	"internal/search": {"NewIn"}, "internal/news": {"NewIn"}, "internal/spaces": {"NewIn"},
}
