package main

import (
	"go/ast"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// reqTasksSlot: a field of the request (Req, request.go) that the task
// lookups fill and read (Content.TaskListsFor and the others,
// taskrequest.go): exported for package tasks, which fills them when
// content is split into shared, pages and tasks.
const reqTasksSlot = "the request's slot the task lookups keep their answer in (taskrequest.go), for package tasks"

// storedInfoWhy: why storedInfo's methods stay exported.
const storedInfoWhy = "fs.FileInfo's methods, which StatUpload's answer and OpenUpload's file's Stat are to the doors"

// contentNotUsedAbove: the exported names of package content
// (go/internal/content) that no file outside it but a test uses, in
// accessExports' form ("Type.Member" for a method or field, else a name
// at the package's top), each with why it is exported all the same.
// Written out, so that a later rename fails the guard (each name must
// still be there) instead of emptying it.
var contentNotUsedAbove = map[string]string{
	"Req.Lists": reqTasksSlot, "Req.Open": reqTasksSlot, "Req.Pinned": reqTasksSlot, "Req.Recent": reqTasksSlot, "Req.Stamp": reqTasksSlot,
	"PageListed":           "the rows Content.ListedFacts hands the doors, which they range over without naming the type",
	"undoBodyWriter.Write": throughAnInterface,
	"storedFile.Stat":      "fs.File's method, which OpenUpload's file is to the doors (serveOpened, read_file)",
	"storedInfo.IsDir":     storedInfoWhy, "storedInfo.ModTime": storedInfoWhy, "storedInfo.Mode": storedInfoWhy,
	"storedInfo.Name": storedInfoWhy, "storedInfo.Size": storedInfoWhy, "storedInfo.Sys": storedInfoWhy,
	"BaseBytes": forWikiTests, "BaseCount": forWikiTests, "baseList.Texts": forWikiTests,
	"Tasks.ApplyAssignee": forWikiTests, "Tasks.ApplyListDelete": forWikiTests, "Content.ApplyUndo": forWikiTests,
	"Tasks.Brought": forWikiTests, "Tasks.Brought.By": forWikiTests, "Content.ChangesSeen": forWikiTests,
	"Pages.CommitOthersDraft": forWikiTests, "Tasks.CountsKept": forWikiTests,
	"Tasks.CountsKept.Of": forWikiTests, "Tasks.GeneralNameRefused": forWikiTests,
	"Pages.GivenBases": forWikiTests, "Tasks.Hooks": forWikiTests, "Pages.KeepPending": forWikiTests,
	"Tasks.MayDeleteTask": forWikiTests, "Pages.MetaCache": forWikiTests, "Pages.MoveWithLinks": forWikiTests,
	"Pages.NoshareCache": forWikiTests, "Pages.PageLogSeen": forWikiTests,
	"Tasks.PlanListDelete": forWikiTests, "Content.PlanUndo": forWikiTests, "Pages.PlanUploads": forWikiTests,
	"Shared.SignedIn": forWikiTests, "Shared.SignedInCopies": forWikiTests,
	"Content.TagOwners": forWikiTests, "Pages.UndoAsked": forWikiTests, "Pages.UndoFileRefusal": forWikiTests,
	"Content.UndoneTogether": forWikiTests, "Shared.WatchStore": forWikiTests,
	"Shared.WatchStore.By": forWikiTests, "Pages.WrittenBases": forWikiTests,
	"ImportLine": forWikiTests, "MsgListGeneralMoveNotOwner": forWikiTests, "MsgListGeneralNotOwner": forWikiTests,
	"MsgListPlaceTaken": forWikiTests, "MsgTaskAssigneeNotInGroup": forWikiTests, "MsgTaskAssigneeReads": forWikiTests,
	"StagingPrefix": forWikiTests,
	"TakenText":     forWikiTests, "UploadPlan": forWikiTests, "UploadPlan.Copies": forWikiTests,
	"UploadRefs": forWikiTests, "UndoAsk.Commits": forWikiTests,
	"UndoAsk.Files": forWikiTests, "UndoAsk.How": forWikiTests, "UndoAsk.Tasks": forWikiTests,
	"UndoPlan.Done": forWikiTests, "UndoPlan.Grows": forWikiTests, "UndoPlan.Message": forWikiTests,
	"UndoPlan.Steps": forWikiTests, "UndoPlan.Tasks": forWikiTests, "undoStep.Path": forWikiTests,
	"undoStep.Slug": forWikiTests, "undoStep.Text": forWikiTests, "uploadCopy.Rel": forWikiTests,
	"uploadCopy.Src": forWikiTests, "uploadCopy.There": forWikiTests, "uploadRef.File": forWikiTests,
	"uploadRef.Folder":      forWikiTests,
	"Tasks.ArchiveDocsPath": forWikiTests, "Pages.TaskReaders": forWikiTests,
	"SpacesLinksMessage": forWikiTests, "Pages.RebaseLinks": forOtherTests,
	"Shared.WatchPath": forOtherTests, "Tasks.SeenPath": forOtherTests, "Pages.LeftDraftsDir": forOtherTests,
	"BuiltInPublic": forWikiExternalTests, "Comment": forWikiExternalTests, "HistoryEntry": forWikiExternalTests,
	"ImportInto": forWikiExternalTests, "LastActivity": forWikiExternalTests, "PublicNear": forWikiExternalTests,
	"TaskMarkDelay":       forWikiExternalTests,
	"APITask.MarshalJSON": throughAnInterface, "AskError.Error": throughAnInterface,
	"LinksLeft.Error": throughAnInterface, "LinksLeft.Unwrap": throughAnInterface,
	"Watched.MarshalJSON": throughAnInterface, "Watched.UnmarshalJSON": throughAnInterface,
	"Look.Before": keptInAFile, "savedTaskDoc.Edited": keptInAFile, "savedTaskDoc.Sum": keptInAFile,
	"savedTaskDoc.Task": keptInAFile, "savedTaskDocs.Docs": keptInAFile, "savedTaskDocs.Path": keptInAFile,
	"savedTaskDocs.Stamp": keptInAFile, "savedTaskDocs.Sum": keptInAFile, "savedTaskDocs.Version": keptInAFile,
	"DeletedPage": forTheTemplates, "DeletedPage.Date": forTheTemplates, "DeletedPage.Sha": forTheTemplates,
	"DeletedPage.Slug": forTheTemplates, "DeletedPage.Title": forTheTemplates,
	"DeletedPageShown.DeletedPage": forTheTemplates, "DeletedPageShown.NoRestore": forTheTemplates,
	"NewIn": forContentsTests, "Tasks.ApplyListRename": forOtherTests,
	"Pages.CommitOthersDrafts": forOtherTests,
	"Pages.LastCommits.Wiki":   forOtherTests, "Tasks.ListDeleteAsked": forOtherTests,
	"Pages.ListDeletedPages": forOtherTests, "Tasks.ListRenameAsked": forOtherTests,
	"Tasks.MarkSeen": forOtherTests, "Tasks.MoveStatus": forOtherTests, "Tasks.NewsFor": forOtherTests,
	"Pages.NotYoursFolder": forOtherTests, "Tasks.PinnedLists": forOtherTests,
	"Tasks.PlanListRename":   forOtherTests,
	"Pages.RewritePageLinks": forOtherTests, "Tasks.SaveArchiveDocs": forOtherTests,
	"Tasks.TaskRecs": forOtherTests, "Tasks.TaskRecs.All": forOtherTests,
	"Tasks.TaskRecs.Done": forOtherTests, "Tasks.TaskRecs.Files": forOtherTests,
	"Tasks.TaskRecs.Mu": forOtherTests, "Tasks.TasksChecked": forOtherTests,
	"Tasks.TasksCheckedPath": forOtherTests,
	"Shared.UploadOf":        forOtherTests, "ImportInto.Up": forOtherTests, "TaskRecord.Path": forOtherTests, "listRenamePage.Text": forOtherTests,
	"listRenamePlan.Done": forOtherTests, "listRenamePlan.Pages": forOtherTests,
	"listRenamePlan.Tasks": forOtherTests, "listRenameTasks.Tasks": forOtherTests,
	"Pages.Kinds": forThePages,
	"Shared":      forTheirPackage, "Pages": forTheirPackage, "Tasks": forTheirPackage,
	"Content.Pages": forTheirPackage, "Pages.Shared": forTheirPackage, "Tasks.Shared": forTheirPackage,
	"Tasks.TaskKinds":     forTheirPackage,
	"taskKind.ForReaders": throughKinds, "taskKind.Inline": throughKinds, "taskKind.Name": throughKinds,
	"taskKind.Pattern": throughKinds, "taskKind.Refs": throughKinds, "taskKind.Rewrite": throughKinds, "taskKind.Words": throughKinds,
	"tasksKind.ForReaders": throughKinds, "tasksKind.Inline": throughKinds, "tasksKind.Name": throughKinds,
	"tasksKind.Pattern": throughKinds, "tasksKind.Refs": throughKinds, "tasksKind.Rewrite": throughKinds, "tasksKind.Words": throughKinds,
	"ErrNoUpload": acrossTheLayers, "FileLand": acrossTheLayers, "FileLand.At": acrossTheLayers,
	"FileLand.Body": acrossTheLayers, "FileLand.From": acrossTheLayers, "FileLand.FromAt": acrossTheLayers,
	"FileLand.MayFail": acrossTheLayers, "FileLand.Path": acrossTheLayers, "FileLand.Size": acrossTheLayers,
	"FileLand.Text": acrossTheLayers, "FileWrites": acrossTheLayers, "FileWrites.Asked": acrossTheLayers,
	"FileWrites.First": acrossTheLayers, "FileWrites.Tasks": acrossTheLayers,
	"MsgListsNotSaved": acrossTheLayers, "MsgPageChangedMeanwhile": acrossTheLayers,
	"MsgPageNoHistory": acrossTheLayers, "MsgRenamePageUnreadable": acrossTheLayers,
	"MsgRenamePagesUnlisted": acrossTheLayers, "MsgTagRenameBadName": acrossTheLayers,
	"MsgTagRenameMerges": acrossTheLayers, "MsgTagRenameNewEmpty": acrossTheLayers,
	"MsgTagRenameNoTag": acrossTheLayers, "MsgTagRenameUnchanged": acrossTheLayers,
	"MsgTagRenameWhich": acrossTheLayers, "MsgTasksChangedMeanwhile": acrossTheLayers,
	"MsgUndoAlreadyPages": acrossTheLayers, "MsgUndoAlreadyPagesAndTasks": acrossTheLayers,
	"MsgUndoChangedSince": acrossTheLayers, "MsgUndoFileUnreadable": acrossTheLayers,
	"MsgUndoHowMany": acrossTheLayers, "NewPages": acrossTheLayers, "NewShared": acrossTheLayers,
	"NewTasks": acrossTheLayers, "Pages.CommitSaid": acrossTheLayers, "Pages.MetaAt": acrossTheLayers,
	"Pages.MetaPages": acrossTheLayers, "Pages.PageStamp": acrossTheLayers,
	"Pages.UndoLookups": acrossTheLayers, "Pages.UndoRefusal": acrossTheLayers,
	"Pages.UndoStampNow": acrossTheLayers, "Pages.UploadsAsLeft": acrossTheLayers,
	"PendingUnknown": acrossTheLayers, "PinsApart": acrossTheLayers, "PlaceFiles": acrossTheLayers,
	"PlaceFiles.Files": acrossTheLayers, "PlaceFiles.Place": acrossTheLayers, "PlaceLanding": acrossTheLayers,
	"PlaceLanding.At": acrossTheLayers, "PlaceLanding.Place": acrossTheLayers,
	"PlaceLanding.TheirPlace": acrossTheLayers, "ReadWatched": acrossTheLayers, "Renames": acrossTheLayers,
	"Renames.Cn": acrossTheLayers, "Renames.Shas": acrossTheLayers, "Req.Context": acrossTheLayers,
	"Req.Files": acrossTheLayers, "Req.OpenRead": acrossTheLayers, "Req.PageListing": acrossTheLayers,
	"Req.PinnedDone": acrossTheLayers, "Req.RecentRead": acrossTheLayers, "SameUploadBytes": acrossTheLayers,
	"Shared.CatchUpTaskFiles": acrossTheLayers, "Shared.CheckReaders": acrossTheLayers,
	"Shared.CommitAuthorOf": acrossTheLayers, "Shared.CommitThere": acrossTheLayers,
	"Shared.CurrentPageAt": acrossTheLayers, "Shared.EveryTaskFile": acrossTheLayers,
	"Shared.FollowsInto": acrossTheLayers, "Shared.KeptRel": acrossTheLayers,
	"Shared.LandApart": acrossTheLayers, "Shared.LandFiles": acrossTheLayers,
	"Shared.LandPlace": acrossTheLayers, "Shared.LatestVersions": acrossTheLayers,
	"Shared.LeavesAsked": acrossTheLayers, "Shared.ListFollowsLocked": acrossTheLayers,
	"Shared.ListMoveQuestion": acrossTheLayers, "Shared.ListTasksQuestion": acrossTheLayers,
	"Shared.Listed": acrossTheLayers, "Shared.MayUndoUpload": acrossTheLayers,
	"Shared.PageFile": acrossTheLayers, "Shared.PageInStore": acrossTheLayers,
	"Shared.PathWriter": acrossTheLayers, "Shared.PlaceOfFile": acrossTheLayers,
	"Shared.ReadPage": acrossTheLayers, "Shared.RecentCommits": acrossTheLayers,
	"Shared.RepointedApart": acrossTheLayers, "Shared.TaskFilesRewritten": acrossTheLayers,
	"Shared.TaskMoveAsked": acrossTheLayers, "Shared.UnversionedFiles": acrossTheLayers,
	"Shared.WatchDir": acrossTheLayers, "Shared.Watchers": acrossTheLayers, "SplitSeen": acrossTheLayers,
	"Tasks.CatchUpTasks": acrossTheLayers, "Tasks.LandTaskDrafts": acrossTheLayers,
	"Tasks.MayUndoTask": acrossTheLayers, "Tasks.TaskUndoLocked": acrossTheLayers,
	"Tasks.TaskUndoPlan": acrossTheLayers, "Tasks.TasksOfCommit": acrossTheLayers,
	"Tasks.TasksOfIDs": acrossTheLayers, "TheirPlace": acrossTheLayers, "TheirPlace.Pages": acrossTheLayers,
	"TheirPlace.Regs": acrossTheLayers, "TheirPlace.Tasks": acrossTheLayers, "UndoAsk": acrossTheLayers,
	"UndoAsk.Shas": acrossTheLayers, "UndoAsk.Uploads": acrossTheLayers, "UndoPlan": acrossTheLayers,
	"UndoPlan.Commits": acrossTheLayers, "UndoPlan.File": acrossTheLayers, "UndoPlan.Unread": acrossTheLayers,
	"UnlistedTaskFiles": acrossTheLayers, "UploadSeen.At": acrossTheLayers,
	"Watched.Pathspecs": acrossTheLayers, "filesLanded.At": acrossTheLayers, "filesLanded.D": acrossTheLayers,
	"filesLanded.Failed": acrossTheLayers, "filesLanded.Version": acrossTheLayers,
	"listFollowIndex.ByList": acrossTheLayers, "listFollowIndex.Unfollowed": acrossTheLayers,
	"undoCommit.Sha": acrossTheLayers, "undoStep.At": acrossTheLayers, "undoStep.Body": acrossTheLayers,
	"undoStep.Size": acrossTheLayers,
}

// Why an export of contentNotUsedAbove stays one.
const (
	forWikiTests         = "the wiki's tests use it (exported for them in 5.3-S2): they test it beside what is above content, and stay in package wiki"
	forWikiExternalTests = "the wiki's external tests (package wiki_test) name it as content.X"
	throughAnInterface   = "called through an interface (encoding/json's Marshaler, error, errors.Unwrap), never by its name"
	keptInAFile          = "a field encoding/gob or encoding/json keeps in a file, which takes exported fields alone"
	forTheTemplates      = "the web's templates read it by its name (DeletedPageShown, which the wiki forwards)"
	forContentsTests     = "content's own tests make theirs with it (testContent), as the wiki's make theirs with NewWikiIn"
	forOtherTests        = "a test outside content uses it (the wiki's, mcp's, news', spaces'…), by its name or promoted through Wiki"
	forThePages          = "the pages' registry of the kinds of embed, which content.New hands to Pages and package pages will read"
	forTheirPackage      = "one of the three structs Content embeds (Shared, Pages, Tasks), the embedding of one, or what New calls on one, which the packages shared, pages and tasks will export (V1–V3)"
	acrossTheLayers      = "used across content's layers (shared, pages, tasks, content), exported in place (X1) for the packages shared, pages and tasks, which V1–V3 move it into"
	throughKinds         = "a method of a kind of embed (taskkinds.go), which the registry calls through the interface embeds.Kind, never by its name"
)

// TestEveryContentExportIsUsedAbove: each exported name package content
// declares (at its top, a method of one of its types, a field of one,
// of a struct written out inside one too) is used by a file outside
// go/internal/content that go build takes (the wiki, web, mcp, main and
// the packages below), or is on contentNotUsedAbove with why; and each name
// there is still declared and still unused above. A use is matched by the
// object it names (wk.CreateTask, promoted from Wiki's *Content, counts),
// so an export kept only for content's own files or its tests fails until
// it is unexported or listed. What it doesn't see: a method called
// through an interface (String, Error), which is listed.
func TestEveryContentExportIsUsedAbove(t *testing.T) {
	s, _ := readTypedSource(t)
	checkExportsUsedAbove(t, s, s.content, "Content", "internal/content", "contentNotUsedAbove", contentNotUsedAbove)
}

// checkExportsUsedAbove: TestEveryContentExportIsUsedAbove's check, of
// package pkg (folder in go/, declaring the type main) against its list
// notUsed (named listName).
func checkExportsUsedAbove(t *testing.T, s *source, pkg *types.Package, main, folder, listName string, notUsed map[string]string) {
	t.Helper()
	if pkg == nil || pkg.Scope().Lookup(main) == nil {
		t.Fatalf("package %s or its type %s wasn't read: the guard would pass whatever the source says", folder, main)
	}
	exported := contentExportObjects(pkg)
	if len(exported) == 0 {
		t.Fatalf("package %s exports nothing the guard found: it would pass whatever the source says", folder)
	}
	used, uses := map[string]bool{}, 0
	for id, obj := range s.info.Uses {
		switch o := obj.(type) {
		case *types.Func:
			obj = o.Origin()
		case *types.Var:
			obj = o.Origin()
		}
		name, ok := exported[obj]
		if !ok {
			continue
		}
		if path := filepath.ToSlash(s.fset.Position(id.Pos()).Filename); !strings.HasPrefix(path, folder+"/") {
			used[name], uses = true, uses+1
		}
	}
	if uses == 0 {
		t.Fatalf("no name of package %s was found used outside it: the guard would pass whatever the source says", folder)
	}
	declared := map[string]bool{}
	for _, name := range exported {
		declared[name] = true
	}
	var unused []string
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		if !used[name] && notUsed[name] == "" {
			unused = append(unused, name)
			t.Errorf("package %s exports %s, which no file outside it uses: unexport it, or put it on %s "+
				"with why it stays exported.", folder, name, listName)
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Logf("unused: %q", unused)
	}
	for _, name := range slices.Sorted(maps.Keys(notUsed)) {
		switch {
		case !declared[name]:
			t.Errorf("%s lists %s, which package %s doesn't declare (exported): take it out, or name what it is now.", listName, name, folder)
		case used[name]:
			t.Errorf("%s lists %s, which a file outside package %s uses: take it out.", listName, name, folder)
		}
	}
}

// contentExportObjects: each exported name package content declares, to
// its name in contentNotUsedAbove's form: those at its top, the methods its
// named types declare, and their exported fields, a struct's written out
// inside one (Content.Brought's By) as of the named type that holds it.
// What content's types embed of another package (the store's, access's) is
// that package's, and left out.
func contentExportObjects(content *types.Package) map[types.Object]string {
	out := map[types.Object]string{}
	for _, name := range content.Scope().Names() {
		obj := content.Scope().Lookup(name)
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
