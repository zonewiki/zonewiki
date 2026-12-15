package main

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A Go test lives in the lowest package whose code it reaches. For each
// Test or Fuzz function of a package P, the names of Zonewiki's it reaches
// are sorted by the folder that declares them: functions, methods (a
// promoted one is its declaring package's: wk.CreateTask is content's),
// package-level variables and constants; not types (a parameter's type says
// nothing) nor fields (wk.Cfg is plumbing) nor locals. A name declared in a
// _test.go file (a helper, a test's table) or in wikitest is followed into
// its declaration, and what that reaches counts. The fixtures
// (testHomeFixtures), which make the wiki, store, access, content, search,
// tools or web under test, are neither counted nor followed: counted,
// every wiki test would name the wiki. A test that reaches something of P
// belongs; one that reaches nothing of P and only packages P imports
// fails, naming the one of them that imports the others. One that reaches nothing of
// Zonewiki's (the standard library only) isn't flagged, nor one that reaches
// go/ast, go/parser or go/types: a guard, which reads the code rather than
// runs it. Not seen: wiki code a test runs only through a hook the wiki
// installs (store's commit hook, content's TaskWritten), which such a test
// is listed for in testHomeToday; a call by reflection; a test file go
// build leaves out here.
//
// Each folder is type-checked as go test builds it: P's code with its
// internal tests, then its external tests (P_test) against that, with what
// imports P (wikitest) checked again against it. Everything else comes from
// readTypedSource, checked once for all guards. A folder that doesn't
// type-check fails the guard, and so does finding fewer tests than
// testHomeLeast says in a folder: a guard that read nothing would pass.
func TestTestsLiveInTheLowestPackage(t *testing.T) {
	g := newTestHomeGraph(t)
	found, counted := map[string]string{}, map[string]int{}
	for _, dir := range g.testDirs() {
		tests := g.reachedByTests(dir)
		counted[dir] = len(tests)
		for test, named := range tests {
			if home := g.homeOf(dir, named); home != "" {
				found[dir+" "+test] = home
			}
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(testHomeLeast)) {
		if counted[dir] < testHomeLeast[dir] {
			t.Fatalf("%d tests found in %s, fewer than the %d of testHomeLeast: the guard would pass what it didn't read", counted[dir], dir, testHomeLeast[dir])
		}
	}
	for _, k := range slices.Sorted(maps.Keys(found)) {
		if testing.Verbose() {
			t.Logf("%s -> %s", k, found[k]) // today's flags, for testHomeToday
		}
		if _, ok := testHomeToday[k]; !ok {
			t.Errorf("%s reaches nothing of its own package, only of %s: it belongs there (or, about a hook its package installs, say why in testHomeToday)", k, found[k])
		}
	}
	for _, k := range slices.Sorted(maps.Keys(testHomeToday)) {
		if found[k] == "" {
			t.Errorf("%s: in testHomeToday, and it reaches its own package now (or is gone): take the entry out", k)
		}
	}
}

// testHomeLeast: fewer tests than each folder holds (2026-12-12, after the
// moves: wiki 267, content 315, store 125, search 43, news 30; after
// spaces' move, wiki 80 and spaces 192), with room for the wiki's and the
// store's to move down.
var testHomeLeast = map[string]int{"internal/search": 38, "internal/news": 26, "internal/spaces": 180, "internal/wiki": 75, "internal/content": 290, "internal/store": 110}

// testHomeFixtures: what makes a test's wiki, store, access, content,
// search, tools or web, by folder and name; reaching it says nothing about
// what is tested.
var testHomeFixtures = map[string]bool{
	"internal/wiki/wikitest New": true, "internal/wiki testWiki": true, "internal/wiki NewWikiIn": true,
	"internal/content testContent": true, "internal/content NewIn": true, "internal/content New": true,
	"internal/shared testShared": true, "internal/shared New": true,
	"internal/pages testPages": true, "internal/pages New": true,
	"internal/tasks testTasks": true, "internal/tasks New": true,
	"internal/search testSearch": true, "internal/search New": true,
	"internal/news testNews": true, "internal/news New": true,
	"internal/spaces testSpaces": true, "internal/spaces New": true,
	"internal/access testAccess": true, "internal/access NewIn": true,
	"internal/store testStore": true, "internal/store NewIn": true, "internal/store New": true,
	"internal/mcp toolsFor": true, "internal/web web": true, "internal/web New": true, "internal/web newServer": true,
}

// sharedViaContentHelpers: why a test of package shared's code is still in
// content: it makes its wiki with content's helpers (testContent,
// movesWiki, foldersOnStores), which shared's tests can't call.
const sharedViaContentHelpers = "reaches shared only, through content's test helpers (testContent and the like): moves to internal/shared (T1)"

// tasksViaContentHelpers: why a test of package tasks' code is still in
// content: it makes its wiki with content's helpers (testContent,
// listsContentOpsWiki and the like), which the tasks' tests can't call.
const tasksViaContentHelpers = "reaches tasks only, through content's test helpers (testContent and the like): moves to internal/tasks (T1)"

// pagesViaContentHelpers: why a test of package pages' code is still in
// content: it makes its wiki with content's helpers (testContent,
// moveWiki and the like), which the pages' tests can't call.
const pagesViaContentHelpers = "reaches pages only, through content's test helpers (testContent and the like): moves to internal/pages (T1)"

// pagesAndTasksInContent: why a test that reaches nothing of content's
// own code is in content all the same: it reaches pages and tasks both
// (a move's links in task files, a page's lists), and content is the
// lowest package that imports the two.
const pagesAndTasksInContent = "reaches pages and tasks both, nothing of content's own: no package below content imports the two"

// testHomeToday: "folder Test" of the tests TestTestsLiveInTheLowestPackage
// flags, and why each is where it is: "moves to" its home until it is
// moved, or what of its package it reaches that the guard can't see (a
// hook). A list that only gets shorter.
var testHomeToday = map[string]string{
	"internal/search TestTheGrepReadsTheStoreForWhoSeesIt":                           "content's grep, held here because search's suite is the lowest that runs on the SQLite store (searchstore_sqlite_test.go): moves to content when content's does (B6.8b3)",
	"internal/wiki/wikitest TestByHandPutsAPageInTheWikisStore":                      "wikitest's own helpers ByHand and OnDiskOnly, which the guard counts as no package's code (a helper package): their test is wikitest's",
	"internal/wiki/wikitest TestLandTextsLandsThroughTheWikisStore":                  "wikitest's own helper LandTexts, which the guard counts as no package's code (a helper package): its test is wikitest's",
	"internal/content TestAMoveBetweenOnesPrivateSpacesAsksNothing":                  sharedViaContentHelpers,
	"internal/content TestAPrivateSpacesPlaceIsItsFolder":                            sharedViaContentHelpers,
	"internal/content TestARemovedPrivateSpacesTasksAreFoundOnEveryStore":            sharedViaContentHelpers,
	"internal/content TestAVersionHandedInIsAskedOfTheStoresForm":                    sharedViaContentHelpers,
	"internal/content TestAWatchFileRepairedIsShownWithoutAWrite":                    sharedViaContentHelpers,
	"internal/content TestAWatchMoveForADisabledWatcherCopiesTheSettingsOnce":        sharedViaContentHelpers,
	"internal/content TestAnUnreadableFolderHidesNoOtherClosedLists":                 sharedViaContentHelpers,
	"internal/content TestAnUnreadableSpacesUploadsAreServedToNoOne":                 sharedViaContentHelpers,
	"internal/content TestLatestVersionsFailIsAnError":                               sharedViaContentHelpers,
	"internal/content TestLatestVersionsNewestFirst":                                 sharedViaContentHelpers,
	"internal/content TestNoUploadReadReachesATaskFile":                              sharedViaContentHelpers,
	"internal/content TestOnSQLiteUncommittedDiffAndPageChangeFailClosed":            sharedViaContentHelpers,
	"internal/content TestPageChangeOfAPage":                                         sharedViaContentHelpers,
	"internal/content TestPageReadsSkipAnEntryTheyCantRead":                          sharedViaContentHelpers,
	"internal/content TestPageThereCleansTheSlug":                                    sharedViaContentHelpers,
	"internal/content TestPageThereSkipIsLoggedOnce":                                 sharedViaContentHelpers,
	"internal/content TestPendingPagesGitCantNameRefuseTheWrite":                     sharedViaContentHelpers,
	"internal/content TestUncommittedDiffOfAPage":                                    sharedViaContentHelpers,
	"internal/content TestWhatAPlaceAnswers":                                         sharedViaContentHelpers,
	"internal/content TestACarriedTasksFilesGoToItsNewSpaceOnly":                     tasksViaContentHelpers,
	"internal/content TestACarryOntoAFileThereLeavesItAndMovesTheTask":               tasksViaContentHelpers,
	"internal/content TestACarryOntoAFileWhereAFolderGoesIsRefusedOnEveryStore":      tasksViaContentHelpers,
	"internal/content TestACarryOntoAFolderWhereAFileGoesIsRefusedOnEveryStore":      tasksViaContentHelpers,
	"internal/content TestACarryWhoseFilesCantBeListedRefusesTheMove":                tasksViaContentHelpers,
	"internal/content TestACatchUpGitRefusesLeavesTheWriteAsItWas":                   tasksViaContentHelpers,
	"internal/content TestACatchUpOfAStaleDraftCommitsNothing":                       tasksViaContentHelpers,
	"internal/content TestACatchUpRefusedLetsTheWriterFixTheLeftover":                tasksViaContentHelpers,
	"internal/content TestAContentsTaskStoreCatchUpIsItsOwn":                         tasksViaContentHelpers,
	"internal/content TestADeleteDropsOwnTabs":                                       tasksViaContentHelpers,
	"internal/content TestADeleteInAPrivateSpaceReachesItsUsersRegistry":             tasksViaContentHelpers,
	"internal/content TestADeleteWithAFailedUnpinLetsGoOfTheList":                    tasksViaContentHelpers,
	"internal/content TestAFailedMoveCarriesNoFiles":                                 tasksViaContentHelpers,
	"internal/content TestAFullWikiStillWritesTasks":                                 tasksViaContentHelpers,
	"internal/content TestAGeneralMovesAndIsSharedOnlyByItsPlacesOwners":             tasksViaContentHelpers,
	"internal/content TestAGroupCalledSharedNeverTakesTheMainSpacesRef":              tasksViaContentHelpers,
	"internal/content TestAListDeletesPlanWritesNothing":                             tasksViaContentHelpers,
	"internal/content TestAListGoesOnlyWhereItsMoverWrites":                          tasksViaContentHelpers,
	"internal/content TestAListIsMadeInAPrivateSpaceByItsUserAlone":                  tasksViaContentHelpers,
	"internal/content TestAListMovedToAnotherSpaceIsAskedFirst":                      tasksViaContentHelpers,
	"internal/content TestAListNameStaysHiddenWhenGitCantShowItsRegistry":            tasksViaContentHelpers,
	"internal/content TestAListNameStaysHiddenWhenItsRegistryIsDamaged":              tasksViaContentHelpers,
	"internal/content TestAListRenameNotCommittedStillLandsOtherPlaces":              tasksViaContentHelpers,
	"internal/content TestAListRenamedToGeneralAndAwayStaysItsSpacesOwners":          tasksViaContentHelpers,
	"internal/content TestAListRenamesPlanWritesNothing":                             tasksViaContentHelpers,
	"internal/content TestAListsMoveCatchesUpBeforeItsTasks":                         tasksViaContentHelpers,
	"internal/content TestALookalikeGeneralIsItsSpacesOwners":                        tasksViaContentHelpers,
	"internal/content TestAMendKeepsTheFileInTheTasksSpace":                          tasksViaContentHelpers,
	"internal/content TestAMendTakesAPrivateSpacesTaskFilesToIt":                     tasksViaContentHelpers,
	"internal/content TestAMonthlySeriesKeepsItsDay":                                 tasksViaContentHelpers,
	"internal/content TestAMoveBetweenSpacesChangesNoComments":                       tasksViaContentHelpers,
	"internal/content TestAMoveIntoASpaceNotGivenOrEndedIsToNoList":                  tasksViaContentHelpers,
	"internal/content TestAMoveIntoASpaceTheMoverIsntInIsToNoList":                   tasksViaContentHelpers,
	"internal/content TestAMoveKeepsAListsTabsAndFollowsOwnTabs":                     tasksViaContentHelpers,
	"internal/content TestAMoveKeepsTextNotYetCommittedFirst":                        tasksViaContentHelpers,
	"internal/content TestAMoveRefusedAtItsOwnLandingLandsNoOtherPlace":              tasksViaContentHelpers,
	"internal/content TestAMoveThatFailsLeavesTheTask":                               tasksViaContentHelpers,
	"internal/content TestAMoveTheStoreFailsSaysNoPath":                              tasksViaContentHelpers,
	"internal/content TestAMoveWhoseRePointingFailsMovesNothing":                     tasksViaContentHelpers,
	"internal/content TestAMoveWhoseTargetFailsLosesNoTask":                          tasksViaContentHelpers,
	"internal/content TestAMoveWithAnotherPlaceRefusedFollowsTheList":                tasksViaContentHelpers,
	"internal/content TestAMovedOutFileLeftFromBeforeStopsNoMove":                    tasksViaContentHelpers,
	"internal/content TestANamelessAskerAssignsNoOne":                                tasksViaContentHelpers,
	"internal/content TestANarrowedConnectionRenamesAListOnlyWhereItSees":            tasksViaContentHelpers,
	"internal/content TestANarrowedRenameWritesNoOwnTabsOutsideItsReach":             tasksViaContentHelpers,
	"internal/content TestANewListIsPinnedForWhoMadeIt":                              tasksViaContentHelpers,
	"internal/content TestANewTaskGoesToItsSpacesLookalikeGeneral":                   tasksViaContentHelpers,
	"internal/content TestANewTaskInAGeneralBesideABrokenRegistryIsRefused":          tasksViaContentHelpers,
	"internal/content TestANewTaskMakesItsSpacesGeneral":                             tasksViaContentHelpers,
	"internal/content TestAPlainListNameInAPrivateSpaceWithAnUnreadableFileIsNoList": tasksViaContentHelpers,
	"internal/content TestAPlainNameIsOneSpacesList":                                 tasksViaContentHelpers,
	"internal/content TestAPrivateSpacesFolderReadableAgainGivesBackPlainNames":      tasksViaContentHelpers,
	"internal/content TestAPrivateSpacesListIsAddressedByItsUserAlone":               tasksViaContentHelpers,
	"internal/content TestAPrivateTaskWithANameOnItStaysInItsUsersMyTasks":           tasksViaContentHelpers,
	"internal/content TestAReadersTaskThatCountsAsNoOnesIsNotInTheirMyTasks":         tasksViaContentHelpers,
	"internal/content TestARenameKeepsAListsTabsAndFollowsOwnTabs":                   tasksViaContentHelpers,
	"internal/content TestARenameRefusedAtItsOwnLandingLandsNoOtherPlace":            tasksViaContentHelpers,
	"internal/content TestARenameRefusesAnUnreadablePage":                            tasksViaContentHelpers,
	"internal/content TestARenameRefusesItsPlacesUnreadableTaskFile":                 tasksViaContentHelpers,
	"internal/content TestARenameRefusesPagesItCantList":                             tasksViaContentHelpers,
	"internal/content TestARenameRereadsItsPlacesTaskFiles":                          tasksViaContentHelpers,
	"internal/content TestARenameTellsAnUnreadOtherPlaceOnlyWhereSeen":               tasksViaContentHelpers,
	"internal/content TestARenameWithAnotherPlaceRefusedFollowsTheNewName":           tasksViaContentHelpers,
	"internal/content TestARestoredTaskTakesUpNoFilesOfAnotherSpace":                 tasksViaContentHelpers,
	"internal/content TestASeriesLeadComesBack":                                      tasksViaContentHelpers,
	"internal/content TestASharedTaskStaysShared":                                    tasksViaContentHelpers,
	"internal/content TestASnapshotWhoseListIsGoneGoesToItsSpace":                    tasksViaContentHelpers,
	"internal/content TestAStartBeforeNamingLosesNoSpaceTask":                        tasksViaContentHelpers,
	"internal/content TestAStartFilesNothingOfAClosedSpace":                          tasksViaContentHelpers,
	"internal/content TestAStartLeavesAPinOfGeneralAlone":                            tasksViaContentHelpers,
	"internal/content TestAStartReadsTheArchivesWhenItMust":                          tasksViaContentHelpers,
	"internal/content TestAStrayTaskGoesToTheMainSpacesLookalikeGeneral":             tasksViaContentHelpers,
	"internal/content TestATaskFileUploadIsRefusedAtOnceToAMemberRemoved":            tasksViaContentHelpers,
	"internal/content TestATaskFilesChangeIsReadOnEveryStore":                        tasksViaContentHelpers,
	"internal/content TestATaskFolderInAnotherSpaceIsSeenOnEveryStore":               tasksViaContentHelpers,
	"internal/content TestATaskFolderIsSyncedOnceWithZoneSync":                       tasksViaContentHelpers,
	"internal/content TestATaskInItsOpenAndClosedFileIsOneTask":                      tasksViaContentHelpers,
	"internal/content TestATaskMovedToAnotherSpaceIsAskedFirst":                      tasksViaContentHelpers,
	"internal/content TestATaskOfAListGoneIsInNoList":                                tasksViaContentHelpers,
	"internal/content TestATaskThatLosesItsListGoesToALookalikeGeneral":              tasksViaContentHelpers,
	"internal/content TestATaskWriteTellsTheHookWhatItWrote":                         tasksViaContentHelpers,
	"internal/content TestATaskWritesFields":                                         tasksViaContentHelpers,
	"internal/content TestATasksStatusIsWorkedOutBeforeTheWrite":                     tasksViaContentHelpers,
	"internal/content TestAWriteThatFailsPartWayLosesNoTask":                         tasksViaContentHelpers,
	"internal/content TestAWriteThroughADoorStoppedAtAnyFileLosesNoTask":             tasksViaContentHelpers,
	"internal/content TestAYesIsToTheMoveItAnswers":                                  tasksViaContentHelpers,
	"internal/content TestAnAPITaskSaysItsSpace":                                     tasksViaContentHelpers,
	"internal/content TestAnArchivedTasksRecordFollowsItsFile":                       tasksViaContentHelpers,
	"internal/content TestCheckListDeleteSaysWhatTheDeleteWould":                     tasksViaContentHelpers,
	"internal/content TestClosingATaskWhoseClosedFileFailsKeepsIt":                   tasksViaContentHelpers,
	"internal/content TestCreateList":                                                tasksViaContentHelpers,
	"internal/content TestDateWordsLeaveTheRestOfTheQuery":                           tasksViaContentHelpers,
	"internal/content TestDeleteList":                                                tasksViaContentHelpers,
	"internal/content TestEachPlaceHasItsOwnGeneral":                                 tasksViaContentHelpers,
	"internal/content TestEveryonesTabsAreTheMainSpaceOwners":                        tasksViaContentHelpers,
	"internal/content TestFilterCases":                                               tasksViaContentHelpers,
	"internal/content TestFollowingAListReadsTheTaskFilesOnce":                       tasksViaContentHelpers,
	"internal/content TestFollowingAListWithNothingUnfollowedReadsNoTaskFile":        tasksViaContentHelpers,
	"internal/content TestGeneralInAWikiWithoutARegistry":                            tasksViaContentHelpers,
	"internal/content TestGeneralLogSaysOneTask":                                     tasksViaContentHelpers,
	"internal/content TestGeneralStopsAtAFileItCantRead":                             tasksViaContentHelpers,
	"internal/content TestHideNamesAListNameOfTwoPlaces":                             tasksViaContentHelpers,
	"internal/content TestHistoryHidesAListNameAMergeSaysCameToTheMainSpace":         tasksViaContentHelpers,
	"internal/content TestHistoryHidesAListNameWhereTheCommitsRegistryCantBeRead":    tasksViaContentHelpers,
	"internal/content TestInbox":                                                     tasksViaContentHelpers,
	"internal/content TestLastActivity":                                              tasksViaContentHelpers,
	"internal/content TestListSettings":                                              tasksViaContentHelpers,
	"internal/content TestListTabsDrawnAreOnesOwn":                                   tasksViaContentHelpers,
	"internal/content TestListTabsSaveCommits":                                       tasksViaContentHelpers,
	"internal/content TestListTabsSaveOfACorruptRegistry":                            tasksViaContentHelpers,
	"internal/content TestListTabsSaveOnlyByItsManagers":                             tasksViaContentHelpers,
	"internal/content TestListTabsSaveWritesTheEntry":                                tasksViaContentHelpers,
	"internal/content TestListsLandedNotCommittedKeepsTheCreatorsPin":                tasksViaContentHelpers,
	"internal/content TestListsLandedRefusedBeforeWritingSaysNotSaved":               tasksViaContentHelpers,
	"internal/content TestMySettingsKeepTheOldTabNames":                              tasksViaContentHelpers,
	"internal/content TestMyTabsAreTheirOwn":                                         tasksViaContentHelpers,
	"internal/content TestMyTabsOfNoPrivateFolderNone":                               tasksViaContentHelpers,
	"internal/content TestNewsCases":                                                 tasksViaContentHelpers,
	"internal/content TestNewsForMatchesToldOf":                                      tasksViaContentHelpers,
	"internal/content TestNoOwnTabsTakenOutWritesNothing":                            tasksViaContentHelpers,
	"internal/content TestNoPrivateTasksWithoutUsers":                                tasksViaContentHelpers,
	"internal/content TestNoteBroughtLetsItsImporterDeleteAlone":                     tasksViaContentHelpers,
	"internal/content TestOnSQLiteARestoredTaskIsSkippedWhileTheSpacesCantBeListed":  tasksViaContentHelpers,
	"internal/content TestOnSQLiteAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto":  tasksViaContentHelpers,
	"internal/content TestOnSQLiteAnUnfollowedIdIsKeptWhileItsTaskCantBeRead":        tasksViaContentHelpers,
	"internal/content TestOnSQLiteTaskRecordsKeepAnUnlistedListsSavedArchive":        tasksViaContentHelpers,
	"internal/content TestOnSQLiteTasksMtimesNeverRepeatsOverAFolderItCantRead":      tasksViaContentHelpers,
	"internal/content TestOnSQLiteUndoHistoryTaskReadsFailClosed":                    tasksViaContentHelpers,
	"internal/content TestOnlyItsSpacesOwnersMakeAGeneral":                           tasksViaContentHelpers,
	"internal/content TestOwnListTabsSaveByWhoSeesIt":                                tasksViaContentHelpers,
	"internal/content TestOwnListTabsSaveCommits":                                    tasksViaContentHelpers,
	"internal/content TestOwnListTabsSaveKeepsEveryOtherKey":                         tasksViaContentHelpers,
	"internal/content TestOwnListTabsSaveOfACorruptRegistry":                         tasksViaContentHelpers,
	"internal/content TestOwnListTabsSaveRefused":                                    tasksViaContentHelpers,
	"internal/content TestOwnTabsOfAllTasks":                                         tasksViaContentHelpers,
	"internal/content TestPinOrder":                                                  tasksViaContentHelpers,
	"internal/content TestPins":                                                      tasksViaContentHelpers,
	"internal/content TestPlaceSnapshot":                                             tasksViaContentHelpers,
	"internal/content TestPositionMinePlacesWhatIsInMyTasksOnly":                     tasksViaContentHelpers,
	"internal/content TestPrivateTaskMovesAndCompletes":                              tasksViaContentHelpers,
	"internal/content TestPrivateTasksInTheirUsersFiles":                             tasksViaContentHelpers,
	"internal/content TestReadsSeeAMovingTask":                                       tasksViaContentHelpers,
	"internal/content TestRenameList":                                                tasksViaContentHelpers,
	"internal/content TestRenamingAGeneralAwayDropsTheOwnersItsEntryKept":            tasksViaContentHelpers,
	"internal/content TestReopeningAnOccurrence":                                     tasksViaContentHelpers,
	"internal/content TestReorderMineWritesNothingTheMovesRefuse":                    tasksViaContentHelpers,
	"internal/content TestSeriesLeadOverTheSpringClockChange":                        tasksViaContentHelpers,
	"internal/content TestShareList":                                                 tasksViaContentHelpers,
	"internal/content TestSharedTasksWithoutAListGoToGeneral":                        tasksViaContentHelpers,
	"internal/content TestTabsOfACorruptRegistryRefused":                             tasksViaContentHelpers,
	"internal/content TestTabsOfEveryonesOnlyToTheMainSpace":                         tasksViaContentHelpers,
	"internal/content TestTabsWithoutOwnRegistryRefused":                             tasksViaContentHelpers,
	"internal/content TestTagTasksChangesTheTasksInOneCommit":                        tasksViaContentHelpers,
	"internal/content TestTaskFilesPeopleCover":                                      tasksViaContentHelpers,
	"internal/content TestTaskInAList":                                               tasksViaContentHelpers,
	"internal/content TestTaskRecordsFollowARewriteWithItsMtimeSetBack":              tasksViaContentHelpers,
	"internal/content TestTaskWriteCommitsAnEarlierUncommittedChangeFirst":           tasksViaContentHelpers,
	"internal/content TestTaskWriteSaysItsCommitWasRefused":                          tasksViaContentHelpers,
	"internal/content TestTasksAreNeverCheckedWithoutARepositoryOnEveryStore":        tasksViaContentHelpers,
	"internal/content TestTasksAreNotCheckedWhereTheHistoryFails":                    tasksViaContentHelpers,
	"internal/content TestTasksEveryReaderSeesByPlaceKind":                           tasksViaContentHelpers,
	"internal/content TestTheMainSpacesListsAreNamedOnlyToWhoSeesThem":               tasksViaContentHelpers,
	"internal/content TestTheNextOccurrenceOfASeries":                                tasksViaContentHelpers,
	"internal/content TestTheNextTaskWriteCatchesUpZonewikisOwnFailedLanding":        tasksViaContentHelpers,
	"internal/content TestTheTaskKindsNameTheirListsAndGiveTitles":                   tasksViaContentHelpers,
	"internal/content TestToggleNoteCheckTicksTheNthBoxAlone":                        tasksViaContentHelpers,
	"internal/content TestTwoSpacesHaveAListOfOneName":                               tasksViaContentHelpers,
	"internal/content TestUndoHistoryTaskReadsFailClosed":                            tasksViaContentHelpers,
	"internal/content TestWhatEveryReaderOfAPlaceSees":                               tasksViaContentHelpers,
	"internal/content TestWhatReadsTheMainSpacesFilesAsksItsList":                    tasksViaContentHelpers,
	"internal/content TestWhatTheNextOccurrenceCarries":                              tasksViaContentHelpers,
	"internal/content TestWhoSeesATaskIsInItsFilesPlace":                             tasksViaContentHelpers,
	"internal/content TestWhoWritesIsSaidOfAnEndedSpaceToo":                          tasksViaContentHelpers,
	"internal/content TestWikiFormatNoted":                                           tasksViaContentHelpers,
	"internal/content TestWontDoAndBack":                                             tasksViaContentHelpers,
	"internal/content TestAContentsTaskStoreHooksAreItsOwn":                          "reaches content's TaskFiles.Carry hook, a call through a field the guard can't see",
	"internal/content TestAChangeIsMadeAgainOfAPageChangedMeanwhile":                 pagesViaContentHelpers,
	"internal/content TestACopyThatFailsStopsTheMoveWithNothingWritten":              pagesViaContentHelpers,
	"internal/content TestADeleteMakesTheGuidePullNothingNew":                        pagesViaContentHelpers,
	"internal/content TestADeletedPageComesBackPastARenameIntoItsName":               pagesViaContentHelpers,
	"internal/content TestADeletedPageTheHistoryGivesNoOneIsListedToNoOne":           pagesViaContentHelpers,
	"internal/content TestADeletedVersionTheHistoryCantReadIsRefused":                pagesViaContentHelpers,
	"internal/content TestADeletedVersionTheHistoryGivesNoOneStaysUnread":            pagesViaContentHelpers,
	"internal/content TestADeletionOrRestoreRefusesAPageChangedMeanwhile":            pagesViaContentHelpers,
	"internal/content TestADraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt":         pagesViaContentHelpers,
	"internal/content TestADraftNotPlacedBehindAnothersFailedCommitFails":            pagesViaContentHelpers,
	"internal/content TestADraftWhoseSyncFailsIsWrittenAsTheWritersDraft":            pagesViaContentHelpers,
	"internal/content TestAFailedMoveCommitMakesNoneOfZonewikis":                     pagesViaContentHelpers,
	"internal/content TestAFailedRepointCommitIsToldOnlyWhereTheMoverSees":           pagesViaContentHelpers,
	"internal/content TestAFailedSyncInAnImportLeavesNoFileCutOff":                   pagesViaContentHelpers,
	"internal/content TestAFileThatComesWhereACopyGoesAfterThePlanStopsTheMove":      pagesViaContentHelpers,
	"internal/content TestAFileWhereTheUploadsFolderGoesStopsTheMove":                pagesViaContentHelpers,
	"internal/content TestAFolderKeepsNoSummaryOnAnOlderEntry":                       pagesViaContentHelpers,
	"internal/content TestAFolderKeepsNoSummaryOnAnotherEntry":                       pagesViaContentHelpers,
	"internal/content TestAFolderLeavesOutAPageItCantStamp":                          pagesViaContentHelpers,
	"internal/content TestAFolderListsWhatItsAskerFinds":                             pagesViaContentHelpers,
	"internal/content TestAFolderMoveOfADirtyNameNamesTheCleanOne":                   pagesViaContentHelpers,
	"internal/content TestAFolderMoveOntoItsOwnPageIsRefusedWhole":                   pagesViaContentHelpers,
	"internal/content TestAFolderMoveRepointsLinksOnlyInTheSpaceItEnters":            pagesViaContentHelpers,
	"internal/content TestAFolderMoveSaysNothingOfWhatItDoesntSee":                   pagesViaContentHelpers,
	"internal/content TestAFolderMoveTellsWhoReadsThatTheyReadAlone":                 pagesViaContentHelpers,
	"internal/content TestAFolderMoveWhoseLastCopyFailsLeavesAllAsItWas":             pagesViaContentHelpers,
	"internal/content TestAFolderMovedIntoSeveralSpacesNamesEach":                    pagesViaContentHelpers,
	"internal/content TestAFolderShowsTheSummaryOfThePageAsEdited":                   pagesViaContentHelpers,
	"internal/content TestAFolderYesGoesStaleWhenAPageIsSwapped":                     pagesViaContentHelpers,
	"internal/content TestAFoldersMoveMakesTheGuidePullNothingNew":                   pagesViaContentHelpers,
	"internal/content TestAGuidesPageIsReadAndAFolderInItsPlaceIsNone":               pagesViaContentHelpers,
	"internal/content TestAHandEditInAnotherPlaceAfterTheMovesReadIsKept":            pagesViaContentHelpers,
	"internal/content TestAHistoryGitCantGiveIsLogged":                               pagesViaContentHelpers,
	"internal/content TestAHomeIsNotMadeWhereItsLookFails":                           pagesViaContentHelpers,
	"internal/content TestAHomeMadeByHandAfterItsLookIsLeft":                         pagesViaContentHelpers,
	"internal/content TestALeftDraftIsKeptForItsUserAlone":                           pagesViaContentHelpers,
	"internal/content TestALeftDraftKeepsTheEarlierOne":                              pagesViaContentHelpers,
	"internal/content TestALeftDraftOfAnotherBaseRevertsNothing":                     pagesViaContentHelpers,
	"internal/content TestALeftDraftThatCantBeKeptOrReadIsSaid":                      pagesViaContentHelpers,
	"internal/content TestAMoveBetweenSpacesIsAskedOfWhoWritesInBoth":                pagesViaContentHelpers,
	"internal/content TestAMoveCommitsOthersWorkOnlyWhereItWrites":                   pagesViaContentHelpers,
	"internal/content TestAMoveInsideASpaceRepointsLinksAllOverIt":                   pagesViaContentHelpers,
	"internal/content TestAMoveIntoASpaceRepointsLinksOfItsMembersAlone":             pagesViaContentHelpers,
	"internal/content TestAMoveKeepsAGuidesRule":                                     pagesViaContentHelpers,
	"internal/content TestAMoveNotWrittenOfNoPagesIsToldNotPanicked":                 pagesViaContentHelpers,
	"internal/content TestAMoveOfNoPageOnlyRepointsTheLinks":                         pagesViaContentHelpers,
	"internal/content TestAMoveOntoALinkingPageLosesNothing":                         pagesViaContentHelpers,
	"internal/content TestAMoveRepointsLinksOnlyInTheSpaceThePageEnters":             pagesViaContentHelpers,
	"internal/content TestAMoveSaysAnotherUsersDraftWasKeptFirst":                    pagesViaContentHelpers,
	"internal/content TestAMoveStoppedAfterItsCopiesLeavesNoFolder":                  pagesViaContentHelpers,
	"internal/content TestAMoveTakenBackGivesAPageBackByteForByte":                   pagesViaContentHelpers,
	"internal/content TestAMoveTakenBackLeavesNoFolderItMade":                        pagesViaContentHelpers,
	"internal/content TestAMoveToAndFromANarrowedMainSpace":                          pagesViaContentHelpers,
	"internal/content TestAMovedPageThatCantBeWrittenTakesTheMoveBack":               pagesViaContentHelpers,
	"internal/content TestAMovedPagesHistoryStartsAtTheMove":                         pagesViaContentHelpers,
	"internal/content TestAMoverOutsideTheMainSpaceCommitsNoneOfItsText":             pagesViaContentHelpers,
	"internal/content TestAMovesCopiesAreStreamedNotHeld":                            pagesViaContentHelpers,
	"internal/content TestAMovesCopiesAskForRoom":                                    pagesViaContentHelpers,
	"internal/content TestAMovesDestinationMadeMeanwhileIsNotOverwritten":            pagesViaContentHelpers,
	"internal/content TestAMovingPagesFilesGoAlongOnceEachUnderNamesFreeThere":       pagesViaContentHelpers,
	"internal/content TestANarrowedMoveWritesNowhereItDoesntReach":                   pagesViaContentHelpers,
	"internal/content TestANoteIsOnlyEverInItsUsersFolder":                           pagesViaContentHelpers,
	"internal/content TestANoteWhoseNameStaysTakenIsRefused":                         pagesViaContentHelpers,
	"internal/content TestANotesAppendMakesTheGuidePullNothingNew":                   pagesViaContentHelpers,
	"internal/content TestANotesHeadingWithALineBreakIsRefused":                      pagesViaContentHelpers,
	"internal/content TestANotesMoveRepointsLinksOnlyInTheSpaceItGoesTo":             pagesViaContentHelpers,
	"internal/content TestANotesTitleWithALineBreakIsRefused":                        pagesViaContentHelpers,
	"internal/content TestAPageLeavingAPrivateSpaceTakesNoOtherUsersUploads":         pagesViaContentHelpers,
	"internal/content TestAPageMovedAwayAndBackReadsOnlyItsSpacesStretches":          pagesViaContentHelpers,
	"internal/content TestAPageMovedToAnotherPlaceIsDeletedThere":                    pagesViaContentHelpers,
	"internal/content TestAPageShowingNoFileMovesWhateverLiesWhereUploadsGo":         pagesViaContentHelpers,
	"internal/content TestAPagesRenameMakesTheGuidePullNothingNew":                   pagesViaContentHelpers,
	"internal/content TestARefusedOperationCommitsNothing":                           pagesViaContentHelpers,
	"internal/content TestARenameInsideASpaceKeepsItsHistory":                        pagesViaContentHelpers,
	"internal/content TestARenameOfADirtyNameMovesItsLinks":                          pagesViaContentHelpers,
	"internal/content TestARenameRepointsAGuideOnlyForWhoWritesIt":                   pagesViaContentHelpers,
	"internal/content TestARenameRepointsLinksOnlyInTheSpaceThePageEnters":           pagesViaContentHelpers,
	"internal/content TestARestoredDeletedPageAsksNoRoom":                            pagesViaContentHelpers,
	"internal/content TestARestoredDeletedPageLeavesAPageMadeAfterItsLook":           pagesViaContentHelpers,
	"internal/content TestARestoredDeletedPageLeavesAPageMadeMeanwhile":              pagesViaContentHelpers,
	"internal/content TestASQLiteMergesOtherAuthorIsNoOneWhereTheWriterCantBeRead":   pagesViaContentHelpers,
	"internal/content TestASetAsideDropsTheDraftOfNoBaseItSetAside":                  pagesViaContentHelpers,
	"internal/content TestASetAsideRefusesAPageChangedBetweenItsWrites":              pagesViaContentHelpers,
	"internal/content TestASetAsideRefusesAPageChangedSinceTheEditorsRead":           pagesViaContentHelpers,
	"internal/content TestAStartDropsCutPacks":                                       pagesViaContentHelpers,
	"internal/content TestAStartDropsCutTempsAndNothingElse":                         pagesViaContentHelpers,
	"internal/content TestAStartLeavesATrackedTempLikeFile":                          pagesViaContentHelpers,
	"internal/content TestAStartLeavesTempLikeFilesGitCantTell":                      pagesViaContentHelpers,
	"internal/content TestAStartLeavesTempsInAnInnerRepository":                      pagesViaContentHelpers,
	"internal/content TestAStartLeavesTrackedTempsWhereGitCantBeAsked":               pagesViaContentHelpers,
	"internal/content TestAStartSweepsNoLinkedUploadsFolder":                         pagesViaContentHelpers,
	"internal/content TestAStartTakesAwayTheCopiesAnOlderMoveLeft":                   pagesViaContentHelpers,
	"internal/content TestATasksFilesAreNoDeletedPages":                              pagesViaContentHelpers,
	"internal/content TestAVersionIsReadAtItsOwnPath":                                pagesViaContentHelpers,
	"internal/content TestAVersionThatCantBeReadIsAnError":                           pagesViaContentHelpers,
	"internal/content TestAVersionsDiffIsWhatItsCommitDid":                           pagesViaContentHelpers,
	"internal/content TestAVersionsParentThatCantBeReadIsAnError":                    pagesViaContentHelpers,
	"internal/content TestAVisitorIsToldOnlyTheVisitorsAuthor":                       pagesViaContentHelpers,
	"internal/content TestAWriteOfPagesLeavesNoneWhereOneCantBeWritten":              pagesViaContentHelpers,
	"internal/content TestAWriteOfPagesRefusesAPageChangedSinceItsRead":              pagesViaContentHelpers,
	"internal/content TestAWriteOfPagesRefusesAPageMadeMeanwhile":                    pagesViaContentHelpers,
	"internal/content TestAYesCoversOnlyTheFolderAsked":                              pagesViaContentHelpers,
	"internal/content TestAYesGoesStaleWhenAGroupsMemberIsSwapped":                   pagesViaContentHelpers,
	"internal/content TestAYesGoesStaleWhenARoleChanges":                             pagesViaContentHelpers,
	"internal/content TestAYesGoesStaleWhenOneOfManyIsSwapped":                       pagesViaContentHelpers,
	"internal/content TestAYesGoesStaleWithTheList":                                  pagesViaContentHelpers,
	"internal/content TestAllSlugsAreEveryPageSorted":                                pagesViaContentHelpers,
	"internal/content TestAnAdminHasNoSayOfTheirOwn":                                 pagesViaContentHelpers,
	"internal/content TestAnAppendOfANoteNamedThroughDotDotRepointsItsLinks":         pagesViaContentHelpers,
	"internal/content TestAnAppendOfANoteToItselfUnderADirtyNameIsRefused":           pagesViaContentHelpers,
	"internal/content TestAnAppendPastAHandEditOfItsNoteIsRefused":                   pagesViaContentHelpers,
	"internal/content TestAnAppendPastAHandEditOfItsPageIsRefused":                   pagesViaContentHelpers,
	"internal/content TestAnAppendThroughDotDotWritesTheCleanNameOnly":               pagesViaContentHelpers,
	"internal/content TestAnAppendToAPageNamedThroughDotDotLands":                    pagesViaContentHelpers,
	"internal/content TestAnEnsuredHomeMadeByHandAfterItsLookIsOpened":               pagesViaContentHelpers,
	"internal/content TestAnImportIntoAFolderHoldingAPageIsRefusedOnEveryStore":      pagesViaContentHelpers,
	"internal/content TestAnImportNotCommittedKeepsItsUploads":                       pagesViaContentHelpers,
	"internal/content TestAnImportRefusesAHomeChangedDuringItsCopy":                  pagesViaContentHelpers,
	"internal/content TestAnImportSyncsItsFilesAsOneBatch":                           pagesViaContentHelpers,
	"internal/content TestAnImportTakesAnUploadOf250Bytes":                           pagesViaContentHelpers,
	"internal/content TestAnImportsLineHoldsNoLineBreak":                             pagesViaContentHelpers,
	"internal/content TestAnImportsNameForgesNoTrailers":                             pagesViaContentHelpers,
	"internal/content TestAnUnchangedAutoSaveNotesItsWriterAgain":                    pagesViaContentHelpers,
	"internal/content TestAnUploadCutOffLeavesWhatWasThere":                          pagesViaContentHelpers,
	"internal/content TestAnUploadThatCantBeOpenedStopsTheMove":                      pagesViaContentHelpers,
	"internal/content TestAnUploadsCopyHasNoNameTillItsBytesAreSynced":               pagesViaContentHelpers,
	"internal/content TestAnUploadsTempFileIsNoUpload":                               pagesViaContentHelpers,
	"internal/content TestAnotherPlacesFailureIsToldOnlyWhereSeen":                   pagesViaContentHelpers,
	"internal/content TestAnotherSitesAssetsStayAsWritten":                           pagesViaContentHelpers,
	"internal/content TestCachesByStampServeNothingWithoutAStamp":                    pagesViaContentHelpers,
	"internal/content TestCleanLeftDraftsTakesTheOldOnesOnly":                        pagesViaContentHelpers,
	"internal/content TestCommitFileRefusesWhoMayNotCommit":                          pagesViaContentHelpers,
	"internal/content TestDeletedPagesListNoneWhileTheHistoryFails":                  pagesViaContentHelpers,
	"internal/content TestDeletedPagesReadWhatIsNew":                                 pagesViaContentHelpers,
	"internal/content TestDeletedPagesTextsAreThePagesAlone":                         pagesViaContentHelpers,
	"internal/content TestDeletedTitleIsReadOnlyForWhoSeesThatVersion":               pagesViaContentHelpers,
	"internal/content TestDeletedTitlesAreNotKeptFromAFailedRead":                    pagesViaContentHelpers,
	"internal/content TestDropDraftKeepsADraftItCantRead":                            pagesViaContentHelpers,
	"internal/content TestDropDraftOfATextLeavesANewerOne":                           pagesViaContentHelpers,
	"internal/content TestDropDraftOfNoBaseByItsTextAlone":                           pagesViaContentHelpers,
	"internal/content TestDropDraftOfTheOfferedBaseAlone":                            pagesViaContentHelpers,
	"internal/content TestEachSentenceNamesTheSpaceItsPagesLeave":                    pagesViaContentHelpers,
	"internal/content TestEveryFormOfAnUploadsLinkIsPointedAtItsCopy":                pagesViaContentHelpers,
	"internal/content TestEveryPageWriteAsksWhatTheGuidePullsIn":                     pagesViaContentHelpers,
	"internal/content TestFileInWayIsNotSaidToWhoMayNotWrite":                        pagesViaContentHelpers,
	"internal/content TestFileInWayIsSaidToEveryWrite":                               pagesViaContentHelpers,
	"internal/content TestFillPageMetaFailedFreesNothing":                            pagesViaContentHelpers,
	"internal/content TestFillPageMetaFreesOnce":                                     pagesViaContentHelpers,
	"internal/content TestFillPageMetaKeepsAskedEntry":                               pagesViaContentHelpers,
	"internal/content TestFolderChoicesAreWhereTheUserWrites":                        pagesViaContentHelpers,
	"internal/content TestFoundFolderIsTheDeepestThatHoldsAPage":                     pagesViaContentHelpers,
	"internal/content TestFreeUploadNameNeverTakesAFilesName":                        pagesViaContentHelpers,
	"internal/content TestGitLogFollowsRenamesAsGitDoes":                             pagesViaContentHelpers,
	"internal/content TestGrepFoldersAreThemselves":                                  pagesViaContentHelpers,
	"internal/content TestGrepOfWhoSeesNoFolderReadsNoPage":                          pagesViaContentHelpers,
	"internal/content TestGrepReadsNoPageAtTheTopNoOneSees":                          pagesViaContentHelpers,
	"internal/content TestGrepRefusesWhereTheFoldersCantBeListed":                    pagesViaContentHelpers,
	"internal/content TestGrepTimeout":                                               pagesViaContentHelpers,
	"internal/content TestGrepWithoutGitIsAGoRegexp":                                 pagesViaContentHelpers,
	"internal/content TestGrepsWithGoFollowsTheStoresGrep":                           pagesViaContentHelpers,
	"internal/content TestGuidedFoldersGivesWhatItFoundBesideASkip":                  pagesViaContentHelpers,
	"internal/content TestGuidesAreFoundInTheStoreOnEveryStore":                      pagesViaContentHelpers,
	"internal/content TestGuidesInPastASkippedEntry":                                 pagesViaContentHelpers,
	"internal/content TestImportLandingIsAllOrNone":                                  pagesViaContentHelpers,
	"internal/content TestImportLandingNameUntoldRefuses":                            pagesViaContentHelpers,
	"internal/content TestImportOpIsRefusedWhole":                                    pagesViaContentHelpers,
	"internal/content TestImportOptions":                                             pagesViaContentHelpers,
	"internal/content TestIsCurrentOnlyWhileThePageHoldsTheNewestVersion":            pagesViaContentHelpers,
	"internal/content TestKeepPendingStopsAtAPathNoPageHas":                          pagesViaContentHelpers,
	"internal/content TestLastCommitsFollowTheRepository":                            pagesViaContentHelpers,
	"internal/content TestLastCommitsNowAsksAgainAfterAFailedHead":                   pagesViaContentHelpers,
	"internal/content TestLastCommitsNowScansNothingOnAFailedListingAfterARewrite":   pagesViaContentHelpers,
	"internal/content TestLastCommitsScanReadsTheRepositoryItStartedIn":              pagesViaContentHelpers,
	"internal/content TestLastCommitsScanTakesAFailedHeadAsNotKnownYet":              pagesViaContentHelpers,
	"internal/content TestLastCommitsScanThatFailsIsNotKnown":                        pagesViaContentHelpers,
	"internal/content TestLastCommitsSinceThatFailsIsNotKnown":                       pagesViaContentHelpers,
	"internal/content TestLastCommitsTakeNoListingOfAnEndedRequest":                  pagesViaContentHelpers,
	"internal/content TestLastCommitsTakeNoMergeAsAPagesLastChange":                  pagesViaContentHelpers,
	"internal/content TestLeaveDraftReplacesTheFileWhole":                            pagesViaContentHelpers,
	"internal/content TestLinkNewOpPointsALinkIntoItsPagesFolder":                    pagesViaContentHelpers,
	"internal/content TestListedFactsSeedsTheRequestsListing":                        pagesViaContentHelpers,
	"internal/content TestMarkdownLinksAreBacklinks":                                 pagesViaContentHelpers,
	"internal/content TestMergeSaveKeepsBothSidesOfAConflict":                        pagesViaContentHelpers,
	"internal/content TestMergeSaveOfASectionFindsItAgain":                           pagesViaContentHelpers,
	"internal/content TestMergeSaveRefusesWhatItCantMerge":                           pagesViaContentHelpers,
	"internal/content TestMergeText":                                                 pagesViaContentHelpers,
	"internal/content TestMergeTextWithoutAGitThatRuns":                              pagesViaContentHelpers,
	"internal/content TestMoveFolderFailingMovesBack":                                pagesViaContentHelpers,
	"internal/content TestNoMoveCopyGoesOntoALinkAtItsName":                          pagesViaContentHelpers,
	"internal/content TestNoRestoreWhyGoesByWhoWritesThere":                          pagesViaContentHelpers,
	"internal/content TestNoWriterGoesThroughALinkedUploadsFolder":                   pagesViaContentHelpers,
	"internal/content TestNoshareFolderHidesEverySpellingPlaceOfReadsAsIt":           pagesViaContentHelpers,
	"internal/content TestOnSQLiteAFailedLookIsNeverFree":                            pagesViaContentHelpers,
	"internal/content TestOnSQLiteAFolderMoveRefusesASkippedPage":                    pagesViaContentHelpers,
	"internal/content TestOnSQLiteAGuidesPendingTextIsCommittedByItsWriterAlone":     pagesViaContentHelpers,
	"internal/content TestOnSQLiteAGuidesPulledPageIsAGuidePage":                     pagesViaContentHelpers,
	"internal/content TestOnSQLiteAHomeIsMadeAndAViewerToldReadOnly":                 pagesViaContentHelpers,
	"internal/content TestOnSQLiteAMoveCommitsOthersWorkOnlyWhereItWrites":           pagesViaContentHelpers,
	"internal/content TestOnSQLiteAMoveOntoAGuidesPullOrIntoAnothersFolderIsRefused": pagesViaContentHelpers,
	"internal/content TestOnSQLiteANewPageIsNotWrittenOverAPageMadeMeanwhile":        pagesViaContentHelpers,
	"internal/content TestOnSQLiteANoteIsMadeAppendedAndMoved":                       pagesViaContentHelpers,
	"internal/content TestOnSQLiteANoteWhereThePageCantBeLookedAtIsRefused":          pagesViaContentHelpers,
	"internal/content TestOnSQLiteAPageIsChangedByItsName":                           pagesViaContentHelpers,
	"internal/content TestOnSQLiteAPageIsRenamedItsLinksFollowing":                   pagesViaContentHelpers,
	"internal/content TestOnSQLiteAPageIsRestored":                                   pagesViaContentHelpers,
	"internal/content TestOnSQLiteAPageThatCantBeLookedAtIsNoWrite":                  pagesViaContentHelpers,
	"internal/content TestOnSQLiteARenameCommitsOthersDraftsOnlyOfWhatItWrites":      pagesViaContentHelpers,
	"internal/content TestOnSQLiteARenameWhereTheNewNameCantBeLookedAtIsRefused":     pagesViaContentHelpers,
	"internal/content TestOnSQLiteARestoreCommitsThePendingTextFirst":                pagesViaContentHelpers,
	"internal/content TestOnSQLiteARestoredDeletedPageLeavesAPageMadeAfterItsLook":   pagesViaContentHelpers,
	"internal/content TestOnSQLiteARestoredDeletedPageLeavesAPageMadeMeanwhile":      pagesViaContentHelpers,
	"internal/content TestOnSQLiteAVersionThatCantBeReadIsAnError":                   pagesViaContentHelpers,
	"internal/content TestOnSQLiteAVersionsParentThatCantBeReadIsAnError":            pagesViaContentHelpers,
	"internal/content TestOnSQLiteAnImportLandsWithItsHome":                          pagesViaContentHelpers,
	"internal/content TestOnSQLiteLinksArePointed":                                   pagesViaContentHelpers,
	"internal/content TestOnSQLiteNameGatesTakeAPagesName":                           pagesViaContentHelpers,
	"internal/content TestOnSQLiteNoshareReadsThePagesTags":                          pagesViaContentHelpers,
	"internal/content TestOnSQLiteRelinkRefusesAPageItCouldntLookAt":                 pagesViaContentHelpers,
	"internal/content TestOnSQLiteTextBeforeTellsNoneFromCouldntRead":                pagesViaContentHelpers,
	"internal/content TestOnSQLiteUploadLandingRefusesWhatItCantLookAt":              pagesViaContentHelpers,
	"internal/content TestOtherAuthorNamesAHandCommitInTheUsersName":                 pagesViaContentHelpers,
	"internal/content TestOthersDraftGitCantNameRefusesTheWrite":                     pagesViaContentHelpers,
	"internal/content TestOthersDraftsAreOthersAndACopy":                             pagesViaContentHelpers,
	"internal/content TestOwnNewPageByItsWriter":                                     pagesViaContentHelpers,
	"internal/content TestOwnNewPageIsTheUsersOwnSaveAlone":                          pagesViaContentHelpers,
	"internal/content TestOwnNewPageWithAnUnreadableWriterIsNotOwn":                  pagesViaContentHelpers,
	"internal/content TestPageDiffsAreOfTheFilesOwnText":                             pagesViaContentHelpers,
	"internal/content TestPageFromInputTakesASlugAnAddressOrAName":                   pagesViaContentHelpers,
	"internal/content TestPageLogFailIsAnError":                                      pagesViaContentHelpers,
	"internal/content TestPageLogLeavesOutAMergeGitsLogLeftOut":                      pagesViaContentHelpers,
	"internal/content TestPageLogListsWhatFileLogListed":                             pagesViaContentHelpers,
	"internal/content TestPageMetaFillsThroughTexts":                                 pagesViaContentHelpers,
	"internal/content TestPageMetaForgetsPagesThatAreGone":                           pagesViaContentHelpers,
	"internal/content TestPageMetaKeepsTheStampOfTheTextRead":                        pagesViaContentHelpers,
	"internal/content TestPageMetaLeavesSummariesToFolders":                          pagesViaContentHelpers,
	"internal/content TestPageReadsRefuseAnUploadPlanTheyCantRead":                   pagesViaContentHelpers,
	"internal/content TestPageThereFolderMoveRefusesASkippedEntry":                   pagesViaContentHelpers,
	"internal/content TestPageThereFolderMoveSaysAnUnreadEntryLast":                  pagesViaContentHelpers,
	"internal/content TestPageThereGuardsTakeNoFailedLookForFree":                    pagesViaContentHelpers,
	"internal/content TestPageThereKeepPendingLooksAtTheFilesPage":                   pagesViaContentHelpers,
	"internal/content TestPageThereKeepsAFailureApart":                               pagesViaContentHelpers,
	"internal/content TestPageThereRelinkRefusesAPageItCouldntLookAt":                pagesViaContentHelpers,
	"internal/content TestPendingPageGitCantNameRefusesTheWrite":                     pagesViaContentHelpers,
	"internal/content TestPointIntoSpaceLeavesALinkNewOpsOtherLinks":                 pagesViaContentHelpers,
	"internal/content TestPointIntoSpaceNotOnAChangeOfSettings":                      pagesViaContentHelpers,
	"internal/content TestPointIntoSpaceNotTheSameLinkInAnIndentedBlock":             pagesViaContentHelpers,
	"internal/content TestPointIntoSpaceOnEveryWrite":                                pagesViaContentHelpers,
	"internal/content TestPointIntoSpaceOnlyTheAppendedNote":                         pagesViaContentHelpers,
	"internal/content TestPointIntoSpaceResolvesAsThePageViewDoes":                   pagesViaContentHelpers,
	"internal/content TestPointIntoSpaceWhereANoteIsFiled":                           pagesViaContentHelpers,
	"internal/content TestReferenceWrites":                                           pagesViaContentHelpers,
	"internal/content TestRelinkOpPointsOnlyAtAPageTheUserSees":                      pagesViaContentHelpers,
	"internal/content TestRelinkingReportsWhatFailed":                                pagesViaContentHelpers,
	"internal/content TestReqBacklinksGoByTheListingsStamps":                         pagesViaContentHelpers,
	"internal/content TestReqBacklinksSayAFailedListing":                             pagesViaContentHelpers,
	"internal/content TestRewritePageLinksKeepsALinkFromTheTop":                      pagesViaContentHelpers,
	"internal/content TestSameNamePagesAreOnlyWhatTheUserSees":                       pagesViaContentHelpers,
	"internal/content TestSettingAsideAnEditOfTheGuidePutsItBack":                    pagesViaContentHelpers,
	"internal/content TestSharingModeHidesAPageItCantRead":                           pagesViaContentHelpers,
	"internal/content TestSharingModeHidesAPageItStampsButCantRead":                  pagesViaContentHelpers,
	"internal/content TestSharingModeHidesAPagePastAFile":                            pagesViaContentHelpers,
	"internal/content TestSharingModeHidesAPageTaggedSinceItWasAsked":                pagesViaContentHelpers,
	"internal/content TestSharingModeHidesAPageTheStoreWontRead":                     pagesViaContentHelpers,
	"internal/content TestSharingModeHidesAPageWhoseFileIsNoFile":                    pagesViaContentHelpers,
	"internal/content TestSharingModeJudgesAPageWithNoFileByItsFolder":               pagesViaContentHelpers,
	"internal/content TestSharingModeKeepsNoAnswerOfOldSettings":                     pagesViaContentHelpers,
	"internal/content TestSpacesStaysTheSpacesFolderOnceTheUsersAreGone":             pagesViaContentHelpers,
	"internal/content TestSweepAtStartFollowsNoLinkedAsides":                         pagesViaContentHelpers,
	"internal/content TestTextBeforeTellsNoneFromCouldntRead":                        pagesViaContentHelpers,
	"internal/content TestTheMetaEntrySaysWhatItSaidOfTheEmbeds":                     pagesViaContentHelpers,
	"internal/content TestTheNotesAreListedOnEveryStore":                             pagesViaContentHelpers,
	"internal/content TestThePromptOffersAPageMovedOut":                              pagesViaContentHelpers,
	"internal/content TestThePromptOffersWhatTheListOffers":                          pagesViaContentHelpers,
	"internal/content TestTheQuestionSaysWhoGainsAndWhoLoses":                        pagesViaContentHelpers,
	"internal/content TestUntrackedOfMoreFilesThanACommandLineHolds":                 pagesViaContentHelpers,
	"internal/content TestUnversionedOthersDraftsAreCommittedAsTheirs":               pagesViaContentHelpers,
	"internal/content TestUploadLandingRefusesWhatItCantLookAt":                      pagesViaContentHelpers,
	"internal/content TestUploadLandingRestsOnWhatWasSeen":                           pagesViaContentHelpers,
	"internal/content TestUploadLandingSizeUntoldRefuses":                            pagesViaContentHelpers,
	"internal/content TestUploadsAndTheirCopiesAreSyncedWithZoneSync":                pagesViaContentHelpers,
	"internal/content TestUserFoldersHeldAreThoseWithSomethingIn":                    pagesViaContentHelpers,
	"internal/content TestUserFoldersHeldOnAStoreNotOpenedIsAnError":                 pagesViaContentHelpers,
	"internal/content TestWhoChangedAPage":                                           pagesViaContentHelpers,
	"internal/content TestWhoChangedNamesNoLessOnceTheUsersAreGone":                  pagesViaContentHelpers,
	"internal/content TestWhoChangesNothingMovesNothing":                             pagesViaContentHelpers,
	"internal/content TestWithLine":                                                  pagesViaContentHelpers,
	"internal/content TestWritePagesOpIsRefusedWhole":                                pagesViaContentHelpers,
	"internal/content TestAMainSpaceRenameRepointsHerPrivateLink":                    pagesAndTasksInContent,
	"internal/content TestAMoveRepointsAnotherPlacesTaskFileAfterItsLeftover":        pagesAndTasksInContent,
	"internal/content TestAMoveRepointsTheMoversOwnLinks":                            pagesAndTasksInContent,
	"internal/content TestAMovedPageAndANoteKeepTheirListsThroughTheKinds":           pagesAndTasksInContent,
	"internal/content TestAMovedPageKeepsItsLists":                                   pagesAndTasksInContent,
	"internal/content TestAMovesTaskLinksAreRepointedPastAnotherPlacesBadFile":       pagesAndTasksInContent,
	"internal/content TestAMovesTaskLinksLandInTheMoversCommit":                      pagesAndTasksInContent,
	"internal/content TestANarrowedMainSpaceKeepsOutsidersLinks":                     pagesAndTasksInContent,
	"internal/content TestAPageAndATaskAreSyncedWithZoneSync":                        pagesAndTasksInContent,
	"internal/content TestAPlainListNameInAPrivateSpaceIsTheSpaces":                  pagesAndTasksInContent,
	"internal/content TestARenameCommitsOthersDraftsOnlyOfWhatItWrites":              pagesAndTasksInContent,
	"internal/content TestASQLiteTaskWriteRefusesWhereTheLeftoversWritersCantBeRead": pagesAndTasksInContent,
	"internal/content TestASyncedSaveStoppedBeforeGitStaysADraft":                    pagesAndTasksInContent,
	"internal/content TestATasksLinkFollowsAMoveOnlyInTheSpaceThePageEnters":         pagesAndTasksInContent,
	"internal/content TestAnAppendedNoteKeepsItsLists":                               pagesAndTasksInContent,
	"internal/content TestOnSQLiteARenameCommitsOthersTaskDraftsOnlyOfWhatItWrites":  pagesAndTasksInContent,
	"internal/content TestTheWikisDayIsItsTimezones":                                 pagesAndTasksInContent,
	"internal/spaces TestAListMovesOnlyBetweenPlacesTheMoverWrites":                  "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestAPrivateSpacesPagesStayInTheirUsersSight":                   "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestAPrivateSpacesUploadIsKnownByItsAddress":                    "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestCanManageListNeedsWrite":                                    "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestHistoryHidesAListNameByTheFilesWithoutACommit":              "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestHistoryHidesAListNameWhenASpacesRegistryCantBeRead":         "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestHistoryHidesAListNameWhenSpacesCantBeListed":                "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestHistoryHidesTheNameOfAListOfASpaceUnseen":                   "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestHistoryNamesAListMovedToWhereTheReaderSees":                 "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/wiki TestACommitsHookDoesNotWaitForTheTaskView":                        "reaches the wiki's commit hook",
	"internal/wiki TestAGeneralIsMadeByItsPlacesOwnersAlone":                         "moves to internal/spaces (T1)",
	"internal/wiki TestAMadeSpacesListsAreNamedOnlyToWhoSeesThem":                    "moves to internal/spaces (T1)",
	"internal/wiki TestAMentionIsToldOnceWhenAPageGainsIt":                           "reaches the wiki's commit hook",
	"internal/wiki TestAReloadThatDropsTheLoginKeepsIt":                              "moves to internal/spaces (T1)",
	"internal/wiki TestASignupLinkSpentMeanwhileMakesNoSecondUser":                   "moves to internal/spaces (T1)",
	"internal/wiki TestAUserRemovedByHandLosesTheirConnections":                      "moves to internal/spaces (T1)",
	"internal/wiki TestChangeSettingsEndsAFormerAdminsLinks":                         "reaches start's settings hook (settingsTaken), which hands the change to spaces",
	"internal/wiki TestANewNoshareTagHidesItsPageBeforeTheConnectionsSweep":          "holds start's settings hooks (settingsSwapped, settingsTaken): content's noshare answers forgotten before the connections' sweep",
	"internal/wiki TestANewNoshareTagHidesItsPageBeforeSettingsTaken":                "holds start's hook settingsSwapped: content's noshare answers forgotten with the swap, before settingsTaken",
	"internal/wiki TestEveryMoveToAnotherSpaceStartsTheHistory":                      "moves to internal/spaces (T1)",
	"internal/wiki TestEveryoneIsNoGroupsName":                                       "moves to internal/spaces (T1)",
	"internal/wiki TestFocusCases":                                                   "reads testdata/focus_cases.json; tasklogic may import no os (layers guard)",
	"internal/wiki TestNoLoginLineLoggedAndDroppedAtAWrite":                          "moves to internal/spaces (T1)",
	"internal/wiki TestReloadClearsNoshare":                                          "moves to internal/spaces (T1)",
	"internal/wiki TestReloadDoesNotCommit":                                          "moves to internal/spaces (T1)",
	"internal/wiki TestReloadSettings":                                               "moves to internal/spaces (T1)",
	"internal/wiki TestRequireEmailIdleLoggedAsItsReasonChanges":                     "moves to internal/spaces (T1)",
	"internal/wiki TestShareTargetsYesIsTheMovesYes":                                 "moves to internal/spaces (T1)",
	"internal/wiki TestSpacesStartLinesBeforeNaming":                                 "moves to internal/spaces (T1)",
	"internal/wiki TestTheMainSpaceEndsNotByHand":                                    "moves to internal/spaces (T1)",
}

// testHomeSource: what a test that reads the code (go/ast, go/parser,
// go/types) is marked by among the folders it reaches.
const testHomeSource = "(source)"

// testHomeGraph: Zonewiki's packages as go test builds each folder's, and
// the declarations of the test helpers and wikitest, to follow a name into.
type testHomeGraph struct {
	t      *testing.T
	shared *internalImporter          // readTypedSource's: the standard library and Zonewiki's code without tests
	pkgs   map[string]*types.Package  // by import path, those checked here (wikitest, a folder main doesn't import)
	files  map[string]*testHomeFiles  // by folder, parsed once, so a package checked again keeps its positions
	lower  map[string]map[string]bool // by folder, the folders it imports, directly or through another
	decls  map[token.Pos]ast.Node     // a helper's declaration, by its name's position
	info   *types.Info
}

// testHomeFiles: a folder's files go build takes, split into its package's,
// its internal tests' and its external tests'.
type testHomeFiles struct{ src, internal, external []*ast.File }

func newTestHomeGraph(t *testing.T) *testHomeGraph {
	readTypedSource(t)
	return &testHomeGraph{t: t, shared: typedSource.im, pkgs: map[string]*types.Package{}, files: map[string]*testHomeFiles{},
		lower: map[string]map[string]bool{}, decls: map[token.Pos]ast.Node{}, info: &types.Info{Uses: map[*ast.Ident]types.Object{}}}
}

// testHomeDir and testHomePath turn an import path into its folder under
// go/ and back; the main package is ".".
func testHomeDir(path string) string {
	if path == "main" {
		return "."
	}
	return strings.TrimPrefix(path, "zonewiki/")
}

func testHomePath(dir string) string {
	if dir == "." {
		return "main"
	}
	return "zonewiki/" + dir
}

// Import: the standard library and Zonewiki's code from readTypedSource;
// wikitest, and a folder it didn't read, checked here.
func (g *testHomeGraph) Import(p string) (*types.Package, error) {
	if !strings.HasPrefix(p, "zonewiki/") {
		pkg, err := g.shared.std.Import(p)
		if err != nil {
			g.t.Fatalf("the package %s couldn't be type-checked from its source: %v", p, err)
		}
		return pkg, nil
	}
	if pkg := g.pkgs[p]; pkg != nil {
		return pkg, nil
	}
	if pkg := g.shared.pkgs[p]; pkg != nil && p != "zonewiki/internal/wiki/wikitest" {
		return pkg, nil
	}
	files := g.parsed(testHomeDir(p))
	g.pkgs[p] = g.check(p, files.src, g)
	if p == "zonewiki/internal/wiki/wikitest" {
		g.index(files.src)
	}
	return g.pkgs[p], nil
}

// lowerOf: the folders dir's code imports, directly or through another.
func (g *testHomeGraph) lowerOf(dir string) map[string]bool {
	if lower := g.lower[dir]; lower != nil {
		return lower
	}
	pkg := typedSource.s.pkg
	if dir != "." {
		pkg, _ = g.Import(testHomePath(dir))
	}
	lower := map[string]bool{}
	for _, imp := range pkg.Imports() {
		if d, ok := strings.CutPrefix(imp.Path(), "zonewiki/"); ok {
			lower[d] = true
			maps.Copy(lower, g.lowerOf(d))
		}
	}
	g.lower[dir] = lower
	return lower
}

// check type-checks files as the package path; a type error fails the test,
// since a name left unresolved would let anything pass.
func (g *testHomeGraph) check(path string, files []*ast.File, im types.Importer) *types.Package {
	var errs []string
	conf := types.Config{Importer: im, Error: func(err error) { errs = append(errs, err.Error()) }}
	pkg, _ := conf.Check(path, g.shared.s.fset, files, g.info)
	if len(errs) > 0 || pkg == nil {
		g.t.Fatalf("%s didn't type-check (%d errors), so the guard can't tell what a test reaches:\n%s",
			path, len(errs), strings.Join(errs[:min(10, len(errs))], "\n"))
	}
	return pkg
}

// parsed: dir's files go build takes, parsed once.
func (g *testHomeGraph) parsed(dir string) *testHomeFiles {
	if files := g.files[dir]; files != nil {
		return files
	}
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(names) == 0 {
		g.t.Fatalf("no Go files read in %s (%v): the guard would read nothing there", dir, err)
	}
	files := &testHomeFiles{}
	for _, name := range names {
		if ok, err := build.Default.MatchFile(dir, filepath.Base(name)); err != nil {
			g.t.Fatal(err)
		} else if !ok {
			continue
		}
		f, err := parser.ParseFile(g.shared.s.fset, name, nil, 0)
		if err != nil {
			g.t.Fatal(err)
		}
		switch {
		case !strings.HasSuffix(name, "_test.go"):
			files.src = append(files.src, f)
		case strings.HasSuffix(f.Name.Name, "_test"):
			files.external = append(files.external, f)
		default:
			files.internal = append(files.internal, f)
		}
	}
	g.files[dir] = files
	return files
}

// testDirs: the folders under go/ that hold a test file.
func (g *testHomeGraph) testDirs() []string {
	var dirs []string
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != "." && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if dir := filepath.ToSlash(filepath.Dir(p)); !d.IsDir() && strings.HasSuffix(p, "_test.go") && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
		return nil
	})
	if err != nil || len(dirs) == 0 {
		g.t.Fatalf("no folder with tests found (%v): the guard would pass what it didn't read", err)
	}
	return dirs
}

// testHomeWith: the importer an external test sees, its package with the
// internal tests, and what imports that package (wikitest) checked again
// against it, as go test builds them.
type testHomeWith struct {
	g     *testHomeGraph
	path  string
	pkg   *types.Package
	again map[string]*types.Package
}

func (w testHomeWith) Import(p string) (*types.Package, error) {
	if p == w.path {
		return w.pkg, nil
	}
	if pkg := w.again[p]; pkg != nil {
		return pkg, nil
	}
	if dir, ok := strings.CutPrefix(p, "zonewiki/"); ok && w.g.lowerOf(dir)[testHomeDir(w.path)] {
		w.again[p] = w.g.check(p, w.g.parsed(dir).src, w)
		return w.again[p], nil
	}
	return w.g.Import(p)
}

// reachedByTests: each test of dir, and the folders of the names it reaches.
func (g *testHomeGraph) reachedByTests(dir string) map[string]map[string]bool {
	g.Import("zonewiki/internal/wiki/wikitest") // its helpers are followed
	files, path := g.parsed(dir), testHomePath(dir)
	var withInternal *types.Package
	if len(files.internal) > 0 {
		withInternal = g.check(path, append(slices.Clone(files.src), files.internal...), g)
	} else if dir == "." {
		withInternal = typedSource.s.pkg
	} else {
		withInternal, _ = g.Import(path)
	}
	if len(files.external) > 0 {
		g.check(path+"_test", files.external, testHomeWith{g, path, withInternal, map[string]*types.Package{}})
	}
	out := map[string]map[string]bool{}
	for _, f := range append(slices.Clone(files.internal), files.external...) {
		g.index([]*ast.File{f})
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name != "TestMain" &&
				(strings.HasPrefix(fd.Name.Name, "Test") || strings.HasPrefix(fd.Name.Name, "Fuzz")) {
				out[fd.Name.Name] = map[string]bool{}
			}
		}
	}
	for _, f := range append(slices.Clone(files.internal), files.external...) {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && out[fd.Name.Name] != nil && fd.Recv == nil {
				g.reach(fd.Body, out[fd.Name.Name], map[ast.Node]bool{})
			}
		}
	}
	return out
}

// index keeps the declarations of files' functions, methods, variables and
// constants by their names' positions.
func (g *testHomeGraph) index(files []*ast.File) {
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				g.decls[d.Name.Pos()] = d
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if vs, ok := s.(*ast.ValueSpec); ok {
						for _, n := range vs.Names {
							g.decls[n.Pos()] = vs
						}
					}
				}
			}
		}
	}
}

// reach adds to named the folder of each Zonewiki name n uses, following a
// helper's into its declaration (seen: those followed already).
func (g *testHomeGraph) reach(n ast.Node, named map[string]bool, seen map[ast.Node]bool) {
	if n == nil || seen[n] {
		return
	}
	seen[n] = true
	ast.Inspect(n, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := g.info.Uses[id]
		if obj == nil || obj.Pkg() == nil {
			return true
		}
		if p := obj.Pkg().Path(); p == "go/ast" || p == "go/parser" || p == "go/types" {
			named[testHomeSource] = true
		}
		if p := obj.Pkg().Path(); p != "main" && !strings.HasPrefix(p, "zonewiki") {
			return true
		}
		switch o := obj.(type) {
		case *types.TypeName, *types.PkgName, *types.Label, *types.Builtin, *types.Nil:
			return true
		case *types.Var:
			if o.IsField() {
				return true
			}
		}
		file := g.shared.s.fset.Position(obj.Pos()).Filename
		dir := filepath.ToSlash(filepath.Dir(file))
		if testHomeFixtures[dir+" "+obj.Name()] {
			return true
		}
		if strings.HasSuffix(file, "_test.go") || dir == "internal/wiki/wikitest" {
			d := g.decls[obj.Pos()]
			if d == nil && obj.Parent() == obj.Pkg().Scope() {
				g.t.Fatalf("%s %s: no declaration recorded, so the guard can't tell what it reaches", dir, obj.Name())
			}
			g.reach(d, named, seen) // a helper or a test's table: what it reaches counts
			return true
		}
		if obj.Parent() != nil && obj.Parent() != obj.Pkg().Scope() {
			return true // a local of the package's code (a closure's)
		}
		named[dir] = true
		return true
	})
}

// homeOf: where a test of dir that reaches the folders named belongs, if it
// reaches nothing of dir and only folders dir imports; "" if it belongs.
func (g *testHomeGraph) homeOf(dir string, named map[string]bool) string {
	if named[dir] || named[testHomeSource] || len(named) == 0 {
		return ""
	}
	for d := range named {
		if !g.lowerOf(dir)[d] {
			return ""
		}
	}
	// The one of them that imports the others, or none.
	dirs := slices.Sorted(maps.Keys(named))
home:
	for _, h := range dirs {
		for _, d := range dirs {
			if d != h && !g.lowerOf(h)[d] {
				continue home
			}
		}
		return h
	}
	return "a package importing " + strings.Join(dirs, " and ")
}
