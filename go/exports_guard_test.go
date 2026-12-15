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

// storedInfoWhy: why storedInfo's methods stay exported.
const storedInfoWhy = "fs.FileInfo's methods, which StatUpload's answer and OpenUpload's file's Stat are to the doors"

// contentNotUsedAbove: the exported names of package content
// (go/internal/content) that no file outside it but a test uses, in
// accessExports' form ("Type.Member" for a method or field, else a name
// at the package's top), each with why it is exported all the same.
// Written out, so that a later rename fails the guard (each name must
// still be there) instead of emptying it.
var contentNotUsedAbove = map[string]string{
	"Content.ApplyUndo":      forWikiTests,
	"Content.ChangesSeen":    forWikiTests,
	"Content.PlanUndo":       forWikiTests,
	"Content.TagOwners":      forWikiTests,
	"Content.UndoneTogether": forWikiTests,
	"NewIn":                  forContentsTests,
}

// sharedNotUsedAbove: the exported names of package shared
// (go/internal/shared) that no file outside it but a test uses, in
// contentNotUsedAbove's form, each with why it is exported all the same.
var sharedNotUsedAbove = map[string]string{
	"AskError.Error":             throughAnInterface,
	"BuiltInPublic":              forWikiExternalTests,
	"MsgListsMadeInPart":         forContentsOwnTests,
	"PlaceLanding.TheirPlace":    acrossTheLayers,
	"PublicNear":                 forWikiExternalTests,
	"Shared.ClosedPrivateOwners": forContentsOwnTests,
	"Shared.SignedIn":            forWikiTests,
	"Shared.SignedInCopies":      forWikiTests,
	"Shared.UploadDir":           forContentsOwnTests,
	"Shared.WatchStore.By":       forWikiTests,
	"Watched.MarshalJSON":        throughAnInterface,
	"Watched.UnmarshalJSON":      throughAnInterface,
	"storedFile.Stat":            "fs.File's method, which OpenUpload's file is to the doors (serveOpened, read_file)",
	"storedInfo.IsDir":           storedInfoWhy,
	"storedInfo.ModTime":         storedInfoWhy,
	"storedInfo.Mode":            storedInfoWhy,
	"storedInfo.Name":            storedInfoWhy,
	"storedInfo.Size":            storedInfoWhy,
	"storedInfo.Sys":             storedInfoWhy,
}

// TestEverySharedExportIsUsedAbove: TestEveryContentExportIsUsedAbove's
// check of package shared (go/internal/shared): each name it exports is
// used by a file outside it that go build takes (content and above), or is
// on sharedNotUsedAbove with why.
func TestEverySharedExportIsUsedAbove(t *testing.T) {
	s, _ := readTypedSource(t)
	checkExportsUsedAbove(t, s, s.shared, "Shared", "internal/shared", "sharedNotUsedAbove", sharedNotUsedAbove)
}

// pagesNotUsedAbove: the exported names of package pages
// (go/internal/pages) that no file outside it but a test uses, in
// contentNotUsedAbove's form, each with why it is exported all the same.
var pagesNotUsedAbove = map[string]string{
	"BaseBytes":                    forWikiTests,
	"BaseCount":                    forWikiTests,
	"baseList.Texts":               forWikiTests,
	"DeletedPage":                  forTheTemplates,
	"DeletedPage.Date":             forTheTemplates,
	"DeletedPage.Sha":              forTheTemplates,
	"DeletedPage.Slug":             forTheTemplates,
	"DeletedPage.Title":            forTheTemplates,
	"DeletedPageShown.DeletedPage": forTheTemplates,
	"DeletedPageShown.NoRestore":   forTheTemplates,
	"DeletedRemovals":              forContentsOwnPagesTests,
	"EditorSave.Path":              forContentsOwnPagesTests,
	"ErrDeletedTextUnread":         forContentsOwnPagesTests,
	"ImportInto":                   forWikiExternalTests,
	"ImportInto.Folder":            forContentsOwnPagesTests,
	"ImportInto.Home":              forContentsOwnPagesTests,
	"ImportInto.Up":                forOtherTests,
	"ImportLine":                   forWikiTests,
	"LeftDraft":                    forContentsOwnPagesTests,
	"LeftDraftDays":                forContentsOwnPagesTests,
	"LinksLeft.Error":              throughAnInterface,
	"LinksLeft.Uncommitted":        forContentsOwnPagesTests,
	"LinksLeft.Unwrap":             throughAnInterface,
	"MoveNotWritten":               forContentsOwnPagesTests,
	"MsgImportChangedMeanwhile":    forContentsOwnPagesTests,
	"MsgNoFolder":                  forContentsOwnPagesTests,
	"MsgPageChangedCallAgain":      forContentsOwnPagesTests,
	"MsgPageExists":                forContentsOwnPagesTests,
	"MsgPageFileInWay":             forContentsOwnPagesTests,
	"MsgPageNotLookedFor":          forContentsOwnPagesTests,
	"MsgPageSetAsideNotReloaded":   forContentsOwnPagesTests,
	"MsgUndoMovedPage":             forContentsOwnPagesTests,
	"MsgUndoPageUncommitted":       forContentsOwnPagesTests,
	"MsgUndoTooOld":                forContentsOwnPagesTests,
	"MsgUploadUnwritable":          forContentsOwnPagesTests,
	"NoteLanded":                   forContentsOwnPagesTests,
	"PageListed":                   "the rows Content.ListedFacts hands the doors, which they range over without naming the type",
	"Pages.AppendAsked":            forContentsOwnPagesTests,
	"Pages.CheckImportFolder":      forContentsOwnPagesTests,
	"Pages.CheckTarget":            forContentsOwnPagesTests,
	"Pages.CommitOthersDraft":      forWikiTests,
	"Pages.CommitOthersDrafts":     forOtherTests,
	"Pages.DeletedHistory":         forContentsOwnPagesTests,
	"Pages.FillPageMeta":           forContentsOwnPagesTests,
	"Pages.FolderSummary":          forContentsOwnPagesTests,
	"Pages.FreeOS":                 forContentsOwnPagesTests,
	"Pages.FreeUploadName":         forContentsOwnPagesTests,
	"Pages.GivenBases":             forWikiTests,
	"Pages.ImportHome":             forContentsOwnPagesTests,
	"Pages.InNoshareFolder":        forContentsOwnPagesTests,
	"Pages.KeepPending":            forWikiTests,
	"Pages.Kinds":                  forThePages,
	"Pages.LastCommitGits":         forContentsOwnPagesTests,
	"Pages.LastCommits.Broken":     forContentsOwnPagesTests,
	"Pages.LastCommits.Done":       forContentsOwnPagesTests,
	"Pages.LastCommits.Gen":        forContentsOwnPagesTests,
	"Pages.LastCommits.Wiki":       forOtherTests,
	"Pages.LeftDraftPath":          forContentsOwnPagesTests,
	"Pages.LinksInto":              forContentsOwnPagesTests,
	"Pages.ListDeletedPages":       forOtherTests,
	"Pages.MakeHomeIn":             forContentsOwnPagesTests,
	"Pages.MetaCache":              forWikiTests,
	"Pages.MetaFreed":              forContentsOwnPagesTests,
	"Pages.MetaMu":                 forContentsOwnPagesTests,
	"Pages.MovePage":               forContentsOwnPagesTests,
	"Pages.MoveWithLinks":          forWikiTests,
	"Pages.NoshareCache":           forWikiTests,
	"Pages.NoshareIn":              forContentsOwnPagesTests,
	"Pages.NotYoursFolder":         forOtherTests,
	"Pages.OthersDrafts":           forContentsOwnPagesTests,
	"Pages.PageFolders":            forContentsOwnPagesTests,
	"Pages.PageLogSeen":            forWikiTests,
	"Pages.PageMetaOf":             forContentsOwnPagesTests,
	"Pages.PageToWrite":            forContentsOwnPagesTests,
	"Pages.PageVersionLog":         forContentsOwnPagesTests,
	"Pages.PlanUploads":            forWikiTests,
	"Pages.PointIntoSpace":         forContentsOwnPagesTests,
	"Pages.RebaseLinks":            forOtherTests,
	"Pages.ReferenceWrites":        forContentsOwnPagesTests,
	"Pages.RewritePageLinks":       forOtherTests,
	"Pages.ScannedCommits":         forContentsOwnPagesTests,
	"Pages.SeenScope":              forContentsOwnPagesTests,
	"Pages.StartScan":              forContentsOwnPagesTests,
	"Pages.TaskReaders":            forWikiTests,
	"Pages.UndoFileRefusal":        forWikiTests,
	"Pages.Untracked":              forContentsOwnPagesTests,
	"Pages.WrittenBases":           forWikiTests,
	"pageVersion.Files":            forContentsOwnPagesTests,
	"pageVersion.Renames":          forContentsOwnPagesTests,
	"SpacesLinksMessage":           forWikiTests,
	"StagingPrefix":                forWikiTests,
	"TakenText":                    forWikiTests,
	"Uncommitted":                  forContentsOwnPagesTests,
	"Uncommitted.Has":              forContentsOwnPagesTests,
	"UndoBatch":                    forContentsOwnPagesTests,
	"undoBodyWriter.Write":         throughAnInterface,
	"undoStep.Upload":              forContentsOwnPagesTests,
	"uploadCopy.Rel":               forWikiTests,
	"uploadCopy.Src":               forWikiTests,
	"uploadCopy.There":             forWikiTests,
	"UploadPlan":                   forWikiTests,
	"UploadPlan.Copies":            forWikiTests,
	"uploadRef.File":               forWikiTests,
	"uploadRef.Folder":             forWikiTests,
	"UploadRefs":                   forWikiTests,
}

// TestEveryPagesExportIsUsedAbove: TestEveryContentExportIsUsedAbove's
// check of package pages (go/internal/pages): each name it exports is used
// by a file outside it that go build takes (content and above), or is on
// pagesNotUsedAbove with why.
func TestEveryPagesExportIsUsedAbove(t *testing.T) {
	s, _ := readTypedSource(t)
	checkExportsUsedAbove(t, s, s.pages, "Pages", "internal/pages", "pagesNotUsedAbove", pagesNotUsedAbove)
}

// tasksNotUsedAbove: the exported names of package tasks
// (go/internal/tasks) that no file outside it but a test uses, in
// contentNotUsedAbove's form, each with why it is exported all the same.
var tasksNotUsedAbove = map[string]string{
	"APITask.MarshalJSON":        throughAnInterface,
	"Comment":                    forWikiExternalTests,
	"HistoryEntry":               forWikiExternalTests,
	"LastActivity":               forWikiExternalTests,
	"listRenamePage.Text":        forOtherTests,
	"listRenamePlan.Done":        forOtherTests,
	"listRenamePlan.Pages":       forOtherTests,
	"listRenamePlan.ScanPages":   forContentsOwnTasksTests,
	"listRenamePlan.Tasks":       forOtherTests,
	"listRenameTasks.Tasks":      forOtherTests,
	"Look.Before":                keptInAFile,
	"MsgListDeleteSameTarget":    forContentsOwnTasksTests,
	"MsgListGeneralMoveNotOwner": forWikiTests,
	"MsgListGeneralNotOwner":     forWikiTests,
	"MsgListMineNoPrivate":       forContentsOwnTasksTests,
	"MsgListMineNotInOrder":      forContentsOwnTasksTests,
	"MsgListPlaceTaken":          forWikiTests,
	"MsgTaskAssigneeNotInGroup":  forWikiTests,
	"MsgTaskAssigneeReads":       forWikiTests,
	"MsgTaskTagsMissing":         forContentsOwnTasksTests,
	"savedTaskDoc.Edited":        keptInAFile,
	"savedTaskDoc.Sum":           keptInAFile,
	"savedTaskDoc.Task":          keptInAFile,
	"savedTaskDocs.Docs":         keptInAFile,
	"savedTaskDocs.Path":         keptInAFile,
	"savedTaskDocs.Stamp":        keptInAFile,
	"savedTaskDocs.Sum":          keptInAFile,
	"savedTaskDocs.Version":      keptInAFile,
	"taskKind.ForReaders":        throughKinds,
	"taskKind.Inline":            throughKinds,
	"taskKind.Name":              throughKinds,
	"taskKind.Pattern":           throughKinds,
	"taskKind.Refs":              throughKinds,
	"taskKind.Rewrite":           throughKinds,
	"taskKind.Words":             throughKinds,
	"TaskMarkDelay":              forWikiExternalTests,
	"TaskRecord.Path":            forOtherTests,
	"Tasks.ApplyAssignee":        forWikiTests,
	"Tasks.ApplyListDelete":      forWikiTests,
	"Tasks.ApplyListRename":      forOtherTests,
	"Tasks.ArchiveDocsPath":      forWikiTests,
	"Tasks.Brought":              forWikiTests,
	"Tasks.Brought.By":           forWikiTests,
	"Tasks.ChangeRegistry":       forContentsOwnTasksTests,
	"Tasks.CountsKept":           forWikiTests,
	"Tasks.CountsKept.Of":        forWikiTests,
	"Tasks.FollowersTold":        forContentsOwnTasksTests,
	"Tasks.GeneralNameRefused":   forWikiTests,
	"Tasks.HistoryWithSeen":      forContentsOwnTasksTests,
	"Tasks.Hooks":                forWikiTests,
	"Tasks.ListDeleteAsked":      forOtherTests,
	"Tasks.ListRenameAsked":      forOtherTests,
	"Tasks.MarkSeen":             forOtherTests,
	"Tasks.MayDeleteTask":        forWikiTests,
	"Tasks.MoveStatus":           forOtherTests,
	"Tasks.NewsFor":              forOtherTests,
	"Tasks.ParseDay":             forContentsOwnTasksTests,
	"Tasks.PinnedLists":          forOtherTests,
	"Tasks.PlanListDelete":       forWikiTests,
	"Tasks.PlanListRename":       forOtherTests,
	"Tasks.SaveArchiveDocs":      forOtherTests,
	"Tasks.SeenDir":              forContentsOwnTasksTests,
	"Tasks.TaskFileAtHead":       forContentsOwnTasksTests,
	"Tasks.TaskFileChangedIDs":   forContentsOwnTasksTests,
	"Tasks.TaskRecs":             forOtherTests,
	"Tasks.TaskRecs.All":         forOtherTests,
	"Tasks.TaskRecs.Done":        forOtherTests,
	"Tasks.TaskRecs.Files":       forOtherTests,
	"Tasks.TaskRecs.Mu":          forOtherTests,
	"Tasks.TasksChecked":         forOtherTests,
	"Tasks.TasksCheckedMark":     forContentsOwnTasksTests,
	"Tasks.TasksCheckedPath":     forOtherTests,
	"Tasks.UndoOrder":            forContentsOwnTasksTests,
	"tasksKind.ForReaders":       throughKinds,
	"tasksKind.Inline":           throughKinds,
	"tasksKind.Name":             throughKinds,
	"tasksKind.Pattern":          throughKinds,
	"tasksKind.Refs":             throughKinds,
	"tasksKind.Rewrite":          throughKinds,
	"tasksKind.Words":            throughKinds,
}

// TestEveryTasksExportIsUsedAbove: TestEveryContentExportIsUsedAbove's
// check of package tasks (go/internal/tasks): each name it exports is used
// by a file outside it that go build takes (content and above), or is on
// tasksNotUsedAbove with why.
func TestEveryTasksExportIsUsedAbove(t *testing.T) {
	s, _ := readTypedSource(t)
	checkExportsUsedAbove(t, s, s.tasks, "Tasks", "internal/tasks", "tasksNotUsedAbove", tasksNotUsedAbove)
}

// Why an export of contentNotUsedAbove stays one.
const (
	forWikiTests             = "the wiki's tests use it (exported for them in 5.3-S2): they test it beside what is above content, and stay in package wiki"
	forWikiExternalTests     = "the wiki's external tests (package wiki_test) name it as content.X"
	throughAnInterface       = "called through an interface (encoding/json's Marshaler, error, errors.Unwrap), never by its name"
	keptInAFile              = "a field encoding/gob or encoding/json keeps in a file, which takes exported fields alone"
	forTheTemplates          = "the web's templates read it by its name (DeletedPageShown, which the wiki forwards)"
	forContentsTests         = "content's own tests make theirs with it (testContent), as the wiki's make theirs with NewWikiIn"
	forContentsOwnTests      = "content's tests use it, which make their content with content's helpers (testContent, movesWiki): exported for them until T1 moves or splits them into shared"
	forContentsOwnTasksTests = "content's tests use it, which make their content with content's helpers (testContent, listsContentOpsWiki): exported for them until T1 moves or splits them into tasks"
	forContentsOwnPagesTests = "content's tests use it, which make their content with content's helpers (testContent, moveWiki): exported for them until T1 moves or splits them into pages"
	forOtherTests            = "a test outside content uses it (the wiki's, mcp's, news', spaces'…), by its name or promoted through Wiki"
	forThePages              = "the pages' registry of the kinds of embed, which content.New hands to pages.New and package pages reads"
	acrossTheLayers          = "used across content's layers (shared, pages, tasks, content), exported in place (X1) for the packages shared, pages and tasks, which V1–V3 move it into"
	throughKinds             = "a method of a kind of embed (taskkinds.go), which the registry calls through the interface embeds.Kind, never by its name"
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
