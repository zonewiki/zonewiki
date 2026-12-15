package main

import (
	"fmt"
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
// is exported only so that those four reach each other. Wiki embeds
// Content, so each is promoted onto *wiki.Wiki with nothing in the
// compiler to stop the web, the tools, main, search, news or spaces from
// calling it. Beside these, every name of contentNotUsedAbove,
// sharedNotUsedAbove, pagesNotUsedAbove and tasksNotUsedAbove (exported
// for a test, an interface, a file), and every method of Shared, Pages,
// Tasks or Content named Land… or …Locked, is a door too
// (TestNoContentDoorIsNamedAboveIt). A name in "Type.Member" form, found
// in whichever of the four packages declares it.
var contentDoors = map[string]string{
	"Shared.CommitThere": skipsTheAccessQuestion, "Shared.EveryTaskFile": skipsTheAccessQuestion,
	"Shared.LandApart": skipsTheAccessQuestion, "Shared.LandFiles": skipsTheAccessQuestion,
	"Shared.LandPlace": skipsTheAccessQuestion, "Shared.ListFollowsLocked": skipsTheAccessQuestion,
	"Shared.PageFile": skipsTheAccessQuestion, "Shared.ReadPage": skipsTheAccessQuestion,
	"Tasks.CatchUpTasks": skipsTheAccessQuestion, "Tasks.ChangeRegistry": skipsTheAccessQuestion,
	"Tasks.TaskFileAtHead": skipsTheAccessQuestion, "Tasks.TaskFileChangedIDs": skipsTheAccessQuestion,
	"Tasks.TaskUndoLocked": skipsTheAccessQuestion, "Tasks.UndoOrder": skipsTheAccessQuestion,
	"Pages.SweepAtStart": skipsTheAccessQuestion, "Pages.CleanLeftDrafts": skipsTheAccessQuestion,
	"Pages.DropStagedCopies": skipsTheAccessQuestion, "Pages.ForgetSettingsCaches": skipsTheAccessQuestion,
	"Tasks.MendTaskFiles": skipsTheAccessQuestion, "Tasks.NoteTaskCommit": skipsTheAccessQuestion,
	"Tasks.SetUpTasks": skipsTheAccessQuestion, "Tasks.EndTasksMark": skipsTheAccessQuestion,
	"Shared.UploadOf": skipsTheAccessQuestion,
	"Req.Lists":       acrossTheSplit, "Req.Open": acrossTheSplit, "Req.Recent": acrossTheSplit,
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
	"MsgTagRenameNoTag": acrossTheSplit, "MsgTagRenameUnchanged": acrossTheSplit,
	"MsgTagRenameWhich": acrossTheSplit, "MsgTasksChangedMeanwhile": acrossTheSplit,
	"MsgUndoAlreadyPages": acrossTheSplit, "MsgUndoAlreadyPagesAndTasks": acrossTheSplit,
	"MsgUndoChangedSince": acrossTheSplit, "MsgUndoFileUnreadable": acrossTheSplit,
	"MsgUndoHowMany": acrossTheSplit, "Pages.CommitSaid": acrossTheSplit, "Pages.MetaAt": acrossTheSplit,
	"Pages.MetaPages": acrossTheSplit, "Pages.PageStamp": acrossTheSplit, "Pages.UndoLookups": acrossTheSplit,
	"Pages.UndoRefusal": acrossTheSplit, "Pages.UndoStampNow": acrossTheSplit,
	"Pages.UploadsAsLeft": acrossTheSplit, "PendingUnknown": acrossTheSplit, "PinsApart": acrossTheSplit,
	"PlaceFiles": acrossTheSplit, "PlaceFiles.Files": acrossTheSplit, "PlaceFiles.Place": acrossTheSplit,
	"PlaceLanding": acrossTheSplit, "PlaceLanding.At": acrossTheSplit, "PlaceLanding.Place": acrossTheSplit,
	"PlaceLanding.TheirPlace": acrossTheSplit, "ReadWatched": acrossTheSplit, "Renames": acrossTheSplit,
	"Renames.Cn": acrossTheSplit, "Renames.Shas": acrossTheSplit, "Req.Context": acrossTheSplit,
	"Req.Files": acrossTheSplit, "Req.OpenRead": acrossTheSplit, "Req.PageListing": acrossTheSplit,
	"Req.PinnedDone": acrossTheSplit, "Req.RecentRead": acrossTheSplit, "SameUploadBytes": acrossTheSplit,
	"Shared.CatchUpTaskFiles": acrossTheSplit, "Shared.CheckReaders": acrossTheSplit,
	"Shared.CommitAuthorOf": acrossTheSplit, "Shared.CurrentPageAt": acrossTheSplit,
	"Shared.FollowsInto": acrossTheSplit, "Shared.KeptRel": acrossTheSplit,
	"Shared.LatestVersions": acrossTheSplit, "Shared.LeavesAsked": acrossTheSplit,
	"Shared.Listed": acrossTheSplit, "Shared.ListMoveQuestion": acrossTheSplit,
	"Shared.ListTasksQuestion": acrossTheSplit, "Shared.MayUndoUpload": acrossTheSplit,
	"Shared.PageInStore": acrossTheSplit, "Shared.PathWriter": acrossTheSplit,
	"Shared.PlaceOfFile": acrossTheSplit, "Shared.RecentCommits": acrossTheSplit,
	"Shared.RepointedApart": acrossTheSplit, "Shared.TaskFilesRewritten": acrossTheSplit,
	"Shared.TaskMoveAsked": acrossTheSplit, "Shared.UnversionedFiles": acrossTheSplit,
	"Shared.WatchDir": acrossTheSplit, "Shared.Watchers": acrossTheSplit, "SplitSeen": acrossTheSplit,
	"Tasks.LandTaskDrafts": acrossTheSplit, "Tasks.MayUndoTask": acrossTheSplit,
	"Tasks.TasksOfCommit": acrossTheSplit, "Tasks.TasksOfIDs": acrossTheSplit,
	"Tasks.TaskUndoPlan": acrossTheSplit, "TheirPlace": acrossTheSplit, "TheirPlace.Pages": acrossTheSplit,
	"TheirPlace.Regs": acrossTheSplit, "TheirPlace.Tasks": acrossTheSplit, "UndoAsk": acrossTheSplit,
	"UndoAsk.Shas": acrossTheSplit, "UndoAsk.Uploads": acrossTheSplit, "undoCommit.Sha": acrossTheSplit,
	"UndoPlan": acrossTheSplit, "UndoPlan.Commits": acrossTheSplit, "UndoPlan.File": acrossTheSplit,
	"UndoPlan.Unread": acrossTheSplit, "undoStep.At": acrossTheSplit, "undoStep.Body": acrossTheSplit,
	"undoStep.Size": acrossTheSplit, "UnlistedTaskFiles": acrossTheSplit, "UploadSeen.At": acrossTheSplit,
	"Watched.Pathspecs": acrossTheSplit,
}

// Why a name is one of contentDoors.
const (
	skipsTheAccessQuestion = "lands, reads or writes without asking the access layer: its caller has asked (content, the wiki)"
	acrossTheSplit         = "exported (X1) only so that shared, pages, tasks and content reach each other; the access question is their caller's"
)

// contentDoorFolders: the folders above the four packages, but the wiki,
// whose files go build takes may name none of contentDoors.
var contentDoorFolders = []string{".", "internal/web", "internal/mcp", "internal/search", "internal/news", "internal/spaces"}

// TestNoContentDoorIsNamedAboveIt: no file go build takes in
// contentDoorFolders (main, the web, the tools, search, news, spaces) names
// a door of shared, pages, tasks or content: a name of contentDoors, of
// one of the four packages' NotUsedAbove lists, or a method of Shared,
// Pages, Tasks or Content named Land… or …Locked. A use is matched by the
// object it names, so wk.LandFiles, promoted from Wiki's Content, counts.
// The wiki (go/internal/wiki) may: it is where the access question is
// asked. What it doesn't see: tests (the wiki's, mcp's, news' tests use
// some for their setup), a call by reflection or through an interface.
func TestNoContentDoorIsNamedAboveIt(t *testing.T) {
	s, _ := readTypedSource(t)
	pkgs := []*types.Package{s.shared, s.pages, s.tasks, s.content}
	lists := []map[string]string{sharedNotUsedAbove, pagesNotUsedAbove, tasksNotUsedAbove, contentNotUsedAbove}
	doors := map[types.Object]string{}
	for i, pkg := range pkgs {
		if pkg == nil {
			t.Fatal("package shared, pages, tasks or content wasn't read: the guard would pass whatever the source says")
		}
		for obj, name := range contentExportObjects(pkg) {
			fn, isFunc := obj.(*types.Func)
			member := name[strings.LastIndex(name, ".")+1:]
			owner, _, _ := strings.Cut(name, ".")
			switch {
			case contentDoors[name] != "":
				doors[obj] = pkg.Name() + "." + name + " (" + contentDoors[name] + ")"
			case lists[i][name] != "":
				doors[obj] = pkg.Name() + "." + name + " (on its package's NotUsedAbove list: " + lists[i][name] + ")"
			case isFunc && fn.Signature().Recv() != nil && contentStructOwners[owner] &&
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
			t.Errorf("contentDoors lists %s, which none of shared, pages, tasks and content declares (exported): take it out, or name what it is now.", name)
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
		if name, ok := doors[obj]; ok {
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

// contentDoorsNamedToday: the doors named above the wiki today, by
// TestNoContentDoorIsNamedAboveIt's name for them, with why; a list that
// only gets shorter. The web's restore and import of tasks (tasksapi.go)
// work under the task files' lock they hold, through the tasks' steps for
// it: FindForWriteLocked and DeleteTasksLocked ask user themselves,
// EnsureGeneralLocked makes a place's list "general" for its owners.
var contentDoorsNamedToday = map[string]string{
	"tasks.Tasks.DeleteTasksLocked (a landing or a step under a lock the caller holds)":   "the web's task writes under the task files' lock (tasksapi.go); it asks user (mayDeleteTask)",
	"tasks.Tasks.EnsureGeneralLocked (a landing or a step under a lock the caller holds)": "the web's restore and import of tasks under the task files' lock (tasksapi.go ensureGenerals): a place's list general, for its owners",
	"tasks.Tasks.FindForWriteLocked (a landing or a step under a lock the caller holds)":  "the web's task writes under the task files' lock (tasksapi.go); it finds only what user sees",
}

// contentStructOwners: the four structs whose Land… and …Locked methods
// are doors (TestNoContentDoorIsNamedAboveIt).
var contentStructOwners = map[string]bool{"Shared": true, "Pages": true, "Tasks": true, "Content": true}
