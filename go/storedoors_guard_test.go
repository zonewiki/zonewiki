package main

// storeForDoors: the names declared at package store's top that the doors
// (web, mcp, main, wikitest, and every other package not a layer of the
// wiki) may name as store.X. They are the 36 names the wiki forwarded to
// them as wiki.X (storenames.go, gone since Wiki holds its Store as a
// named field) but Opener, which is main's (storeForMain), and after
// them the format's progress names. The store's methods and fields
// aren't listed: a door reaches them on the wiki's own
// Store (wk.Store.X), as it reached them as wk.X before. The package
// exports no variable (TestEveryLayerNameIsOnAList/Store), so a door can't write
// the store's state through a name of this list.
var storeForDoors = []string{
	// Types a door is handed by the wiki's store, or fills.
	"Config", "GitResult", "MailConfig", "OpenPart", "OpenSequence", "SpooledMail", "Throttle", "TryOutcome", "UsageDay",
	// Constants: roles, names of files and folders, a try's outcomes, the usage's form, the version.
	"AppName", "FormatFileName", "OldFormatFileName", "ImportDirName", "ImportedName", "PublicEdit", "PublicView", "SourceURL",
	"TryNeither", "TryRight", "TryWrong", "UsageDateFormat", "UsageDays", "Version", "Visitor", "WikiFormat",
	// The words that a wiki from 0.8 or older has no upgrade, for the
	// commands' own refusals and an import's report.
	"NoUpgradeFrom08",
	// Pure functions, and the errors a held folder or file lock is (constants, told by errors.Is).
	"Environ", "ErrFolderTaken", "ErrLockTaken", "FormatSize", "IsHelp", "Itoa", "NewThrottle", "NewToken", "ReadFormatIn",
	"ServerZone", "StateDirIn", "TrimNewlines", "FormatPathIn",
	// An import's wiki's format file, written in its stage (no wiki's store yet).
	"WriteFormatIn",
	// The root file for which an older Zonewiki refuses the wiki, written
	// first by the format's switch.
	"WriteFormatGuard",
	// The word that the wiki is not named yet, beside it: an export asks
	// it for the archive's list, an import writes it from there.
	"FormatSaidIn", "UnnamedIn", "WriteUnnamedIn",
	// Locks of a file (waiting, or not: adopt's) and of the wiki's folder, which main and a transfer take.
	"LockFile", "LockFileNow", "LockFolder",
	// How far a format of a stopped wiki's folder got (its format file
	// and journal, read with no Store; they make, open and write
	// nothing), the journal's name and steps and the stage's folder,
	// which the format command writes and reformat's stage leaves out,
	// the cut-off check the format and an import ask, and the check of
	// the format a start and the commands share (FormatRefusalIn).
	"FormatProgress", "ReadFormatProgress", "FormatCutOffIn", "FormatRefusalIn", "FormatJournalName", "FormatStageDirName", "FormatArchiveDirName",
	"FormatJournalNone", "FormatJournalStage", "FormatJournalSwitch", "FormatJournalDone",
	// The /git/ door's (step 9): the refusal it writes, and the errors of
	// CloneRefs and ClonePack it tells apart (constants, told by errors.Is),
	// and the words of a refusal by the store (a catalog key).
	"ClonePackRefused", "CloneRefused", "ErrCloneNotServed", "ErrCloneNotThere", "ErrCloneRefused",
	"MsgCloneNotNow", "MsgCloneNotServed",
	// Adopt's stage (design-8 A2-A6): git asked of the staged repository
	// in .zone/tmp (no Store, no wiki's file: never the folder
	// adopted), the entries of its head, and its history's authors.
	"StagedRepo", "StagedHistory", "TreeEntry", "ZoneAuthorsIn",
	// A space's repository made in a folder in place, which the format's
	// stage (a stopped wiki, no Store) and the commits it makes use.
	"MakeSpaceRepo", "RepoMakeError", "SpaceRepoRun", "ZonewikiCommitter",
	// The list of the repositories Zonewiki made, written whole by its one
	// writer, which the format's switch (a stopped wiki, no Store) and an
	// adopt call under the settings lock they hold; a line and its words.
	"ListRepos", "RepoMade", "ReposListName", "ReposListError", "RepoByFormat", "RepoByAdopt", "RepoByImport",
	"ListImported", // the import lists what it brought (the settings judge)
	// The temp folder an adopt stages a repository in (Store.NewAdoptTemp).
	"AdoptTemp",
	// Whether 0.9.0 was cut off in an adopt, which the commands on a stopped
	// wiki's folder ask as the start does (AdoptCutOffIn): words, no Store.
	"AdoptCutOffIn",
	// Where the lock is that an adopt, a format and the start take (LockFileNow).
	"AdoptLockPath",
}

// storeNotForDoors: the rest of package store's exported top-level names,
// which only the wiki and its layers (and store's own code and tests,
// wikitest as storeForWikitest says, main as storeForMain) may name.
var storeNotForDoors = []string{
	// The constructors and the type: a door that made a Store of its own
	// (store.New, store.NewIn, or &store.Store{}) would have a second store
	// on the wiki's folder beside the wiki's, writing its files and git
	// unlocked against it: data loss. A door uses the wiki's, wk.Store,
	// without naming its type.
	"New", "NewIn", "Store",
	// What the start asks of TakeFolder's refusal, to tell a move cut off first.
	"IsOlderFormat",
	// The store a build keeps the wiki in and its opener: main's alone
	// (storeForMain). A web handler that set it while the server runs
	// would flip the store under the open wiki (drafts, landings, the
	// other store's checks): data loss.
	"UseStore", "Opener",
	// A stopped wiki's settings read straight from its folder, past the
	// access layer and the settings in effect (users, password hashes):
	// the format's alone (storeForMain, storeForReformatTests), and
	// those its stage wrote (SettingsAt, storeForMain).
	"SettingsIn", "SettingsAt",
	// A folder that is no wiki yet asked for a .zone (storeForMain: eval --sample).
	"HasStateDir",
	// What the start keeps .zone out of git with, no file of a wiki an
	// import would write over (storeForMain).
	"StateIgnoreName",
	// A stopped wiki's folder checked with no Store (its owner, its file
	// systems' room and devices) and the format the split leaves: the
	// format's (storeForMain), which refuses what they say.
	"FolderOwnerError", "FreeBytes", "SameMount", "CanWrite", "ReposFormat",
	// The history of the repository in any folder, past the access layer
	// (privacy): the format's alone (storeForMain), for its last-change table.
	"LogAtRoot",
	// The stores' folders on disk, listed in the settings or not: the
	// names of users' private spaces no one may see (privacy); access's
	// strays alone.
	"StoreFolderOnDisk",
	// The session key's file (access), the mail's credentials (privacy), a
	// throttle's key.
	"SecretKey", "LoadMail", "PairKey",
	// The database's files and name, the format's steps, a start's kinds,
	// a landing and its steps, the spool's bound, a line of a mail.
	"DBFiles", "DBName", "TabsFormat", "NameNow", "Named", "NotNamed", "StartKind",
	"Landing", "Step", "StepCommit", "StepIntent", "StepLand", "StepPart", "StepSync", "StepTell", "StepWrite", "SpoolMax", "OneLine",
	// A landing across stores and its kinds (LandSequence): a door that
	// cut one itself would land a change in part.
	"Sequence", "SequenceLanded", "SequencePart", "SequenceMove", "SequenceTag", "SequenceTasks", "SequenceUndo",
	// A move's own check's refusal of a name in no store (pages'
	// historyAcrossRefused), in the store's words.
	"MsgSequenceNoStore",
	// A space deleted for good (spaceerase.go): a door that wrote or staged
	// its intent itself would delete a space past the operation's checks.
	"SequenceSpace", "SpaceIntent", "SpaceStageStart", "SpaceErase", "SpaceErased", "SpaceStageGone", "SpaceStageClean", "ErrEraseTakenBack", "ErrEraseBackUnsynced",
	"ErrSpacePacking", "SpacePackWait",
	// Why the pages' store couldn't be opened, which names folders of the
	// host: access's (PagesUnopened).
	"Unopened",
	// A move's pairing (MovePairingOf): read by the history's words in
	// the layers, which decide who is shown which side.
	"MovePairing", "MoveSide",
	// The history's and files' readers and what they hand the layers.
	"ChangeTime", "FilesOf", "OwnFolder", "Commit", "CommitMark", "FileChange", "GitEntry",
	"LogEntry", "Pages", "Settings", "SettingsLock", "SettingsWrote", "UncommittedFile", "User",
	// The wiki's repositories' folders, for the host's export (main's):
	// a door that ran git in one would bypass the store's locks.
	"Repository",
	// --init's question, asked by the start before the server (wiki's
	// OpenFolder): a door asking it would move files under a running wiki.
	"InitAsk",
}

// storeForWikitest: what wikitest (go/internal/wiki/wikitest), which lands
// a test's pages as the wiki's tests do, may name of store beside
// storeForDoors: the database's name, a landing and its steps (a commit, a
// sequence's intent and part: AtCommitOf, AtSequenceIntent,
// AfterSequenceGain, FailSequencePart). Which store a test runs on it asks storetest.
var storeForWikitest = []string{"DBName", "Landing", "Step", "StepCommit", "StepIntent", "StepLand", "StepPart"}

// storeForStoretest: what storetest (go/internal/store/storetest), which
// turns git on for a test's store as a start with git would and runs git
// in a store's repository, may name of store beside storeForDoors: the
// Store it is handed, the opener a test sets (UseStore, Opener) and its
// database's name (HeadSHA on the SQLite store), and the store its own
// tests make.
var storeForStoretest = []string{"Store", "UseStore", "Opener", "DBName", "NewIn", "Commit", "Settings"}

// storeForMain: what package main (go/), its tests included, may name of
// store beside storeForDoors: UseStore and the Opener it takes, as main
// sets the store a build keeps the wiki in once at its start (useStore,
// pickStore), as it did through wiki.UseStore; not the web's or the
// tools' code. Their sqlitestore-tagged tests call UseStore too
// (storeForSQLiteTests).
// The format (go/format.go) reads a stopped wiki's settings by SettingsIn,
// and those its stage wrote by SettingsAt (the readers check), and checks its folder before it writes, with no
// Store of its own: the owner (FolderOwnerError), .zone and each root entry on the root's mount (SameMount), a root
// folder Zonewiki's user may write in (CanWrite), the room for the stage
// (FreeBytes), and the formats it takes and leaves (TabsFormat,
// ReposFormat), and the old history (LogAtRoot).
// eval --sample asks a folder that is no wiki yet whether it holds a .zone
// (HasStateDir), and import passes over the start's .zone/.gitignore in a
// folder it wants empty (StateIgnoreName).
// Not SettingsLock: adopt builds the space's file's write on
// the lock it took (wk.Store.LockSettings) where it took it, so main
// never names the type, and no lock made by a literal (which the held
// doors would trust) reaches a space's file.
var storeForMain = []string{"UseStore", "Opener", "SettingsIn", "SettingsAt",
	"FolderOwnerError", "SameMount", "CanWrite", "FreeBytes", "TabsFormat", "ReposFormat", "HasStateDir", "LogAtRoot", "StateIgnoreName"}

// storeForAdopt: what adopt's checks (internal/adopt, design-8 4.1) ask
// of package store with no Store of their own, as the format does: the
// temp folder on the mount of the space's place (SameMount), and the room
// for the stage (FreeBytes).
var storeForAdopt = []string{"SameMount", "FreeBytes"}

// storeForReformatTests: what the format's tests (internal/reformat) may
// name of store: a wiki folder's settings read as the command reads them
// (SettingsIn). Its code may not: the command hands it the settings; it
// names of store only a folder's format file (Status).
var storeForReformatTests = []string{"SettingsIn"}

// storeForMainTests: what main's tests may name of store beside
// storeForMain: the database's name, which the format's test plants to be
// refused, and a landing's steps, at which adopt's tests stop it.
var storeForMainTests = []string{"DBName", "Landing", "Step"}

// storeForSQLiteTests: what a door's test built only with the tag
// sqlitestore (a *_sqlite_test.go of the web, the tools or main) may name
// of store beside storeForDoors: such a test runs its package on the
// SQLite store, so it sets the opener (UseStore, Opener) and finds the
// database's file (DBName). Its package's code may not, nor a test every
// build runs. Any test may set and ask for the opener through storetest,
// which this list doesn't reach; product code may not import that.
var storeForSQLiteTests = []string{"UseStore", "Opener", "DBName"}

// storeLayerFolders: the store and the layers above it, which hold the
// one store and may name all of package store.
var storeLayerFolders = []string{"internal/store", "internal/access", "internal/shared", "internal/pages", "internal/tasks",
	"internal/content", "internal/search", "internal/news", "internal/spaces", "internal/wiki"}
