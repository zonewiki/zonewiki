// The store's names the packages above the wiki read through it: the web,
// the tools (mcp) and main name them wiki.X. The store is package store
// (go/internal/store); web and mcp may not import it (layers_guard_test.go),
// which would open its package-level functions to them past the wiki's
// checks, and main keeps to the wiki's names as they do. The wiki's own code
// names package store. Each name here is used above the wiki
// (TestTheWikisForwardedNamesAreUsedAbove).

package wiki

import (
	"os"
	"time"
	"zonewiki/internal/store"
)

type (
	// GitResult: what a git command gave (RunGit), package store's.
	GitResult = store.GitResult
	// Config: what is fixed for the process, from the environment,
	// package store's.
	Config = store.Config
	// MailConfig: how the wiki sends mail, package store's.
	MailConfig = store.MailConfig
	// SpooledMail: a mail in the spool, package store's.
	SpooledMail = store.SpooledMail
	// Throttle: the counts of wrong guesses, package store's.
	Throttle = store.Throttle
	// TryOutcome: what a try told, package store's.
	TryOutcome = store.TryOutcome
	// UsageDay: one day's usage counts, package store's.
	UsageDay = store.UsageDay
	// Opener: a store other than git's and how it is opened, package
	// store's (UseStore).
	Opener = store.Opener
)

// The store's constants under the wiki's names (store.X says what each is).
const (
	PublicView      = store.PublicView
	PublicEdit      = store.PublicEdit
	Visitor         = store.Visitor
	AppName         = store.AppName
	FormatFileName  = store.FormatFileName
	ImportDirName   = store.ImportDirName
	ImportedName    = store.ImportedName
	SourceURL       = store.SourceURL
	TryWrong        = store.TryWrong
	TryRight        = store.TryRight
	TryNeither      = store.TryNeither
	UsageDateFormat = store.UsageDateFormat
	UsageDays       = store.UsageDays
	Version         = store.Version
	WikiFormat      = store.WikiFormat
)

// Environ: the environment Zonewiki reads its config from, store.Environ.
func Environ(key string) string { return store.Environ(key) }

// UseStore: the wiki is kept in the store o opens (store.OpenStore); nil:
// the git store. Called by main before anything opens the wiki.
func UseStore(o *Opener) { store.OpenStore = o }

// NewToken: a new random token, store.NewToken.
func NewToken() string { return store.NewToken() }

// LockFile: path locked against other processes until unlock,
// store.LockFile.
func LockFile(path string) (unlock func(), err error) { return store.LockFile(path) }

// LockFolder: the wiki folder's lock, held until the file is closed,
// store.LockFolder; ErrFolderTaken, store.ErrFolderTaken, when another
// holds it.
func LockFolder(dir string) (*os.File, error) { return store.LockFolder(dir) }

// ErrFolderTaken: the wiki folder's lock is held by another,
// store.ErrFolderTaken.
var ErrFolderTaken = store.ErrFolderTaken

// Itoa: n in decimal, store.Itoa.
func Itoa(n int) string { return store.Itoa(n) }

// StateDirIn: the state folder of the wiki in data, store.StateDirIn.
func StateDirIn(data string) string { return store.StateDirIn(data) }

// TrimNewlines: s without its trailing newlines, store.TrimNewlines.
func TrimNewlines(s string) string { return store.TrimNewlines(s) }

// FormatSize: n bytes as a person reads them, store.FormatSize.
func FormatSize(n int64) string { return store.FormatSize(n) }

// IsHelp: arg asks for help, store.IsHelp.
func IsHelp(arg string) bool { return store.IsHelp(arg) }

// NewThrottle: a throttle that has counted nothing, store.NewThrottle.
func NewThrottle() *Throttle { return store.NewThrottle() }

// ReadFormatFile: the format noted in the file at path, store.ReadFormatFile.
func ReadFormatFile(path string) (int, error) { return store.ReadFormatFile(path) }

// ServerZone: the server's time zone, store.ServerZone.
func ServerZone() *time.Location { return store.ServerZone() }
