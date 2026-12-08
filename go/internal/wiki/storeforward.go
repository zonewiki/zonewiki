// The store's names under the wiki's: its types as aliases, and forwarders
// for its functions and constants that the wiki's own code, the web, the
// tools and main call as wiki.X. The store is package store
// (go/internal/store) since 3.3-M1; 3.3-M2 rewrites the callers to name
// package store and removes the forwarders.

package wiki

import (
	"os"
	"time"
	"zonewiki/internal/store"
)

type (
	// Commit: what a commit git made tells the layers above (Committed),
	// package store's.
	Commit = store.Commit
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
)

// The store's constants under the wiki's names (store.X says what each is).
const (
	PublicView      = store.PublicView
	PublicEdit      = store.PublicEdit
	Visitor         = store.Visitor
	AppName         = store.AppName
	FormatFileName  = store.FormatFileName
	spacesFormat    = store.SpacesFormat
	ImportDirName   = store.ImportDirName
	ImportedName    = store.ImportedName
	SourceURL       = store.SourceURL
	SpoolMax        = store.SpoolMax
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

// oneLine: s on one line, cut to a length, store.OneLine.
func oneLine(s string) string { return store.OneLine(s) }

// NewToken: a new random token, store.NewToken.
func NewToken() string { return store.NewToken() }

// LockFile: path locked against other processes until unlock,
// store.LockFile.
func LockFile(path string) (unlock func(), err error) { return store.LockFile(path) }

// Itoa: n in decimal, store.Itoa.
func Itoa(n int) string { return store.Itoa(n) }

// StateDirIn: the state folder of the wiki in data, store.StateDirIn.
func StateDirIn(data string) string { return store.StateDirIn(data) }

// TrimNewlines: s without its trailing newlines, store.TrimNewlines.
func TrimNewlines(s string) string { return store.TrimNewlines(s) }

// FormatSize: n bytes as a person reads them, store.FormatSize.
func FormatSize(n int64) string { return store.FormatSize(n) }

// ownFolder: path is Zonewiki's or root's alone, store.OwnFolder.
func ownFolder(path string) bool { return store.OwnFolder(path) }

// SecretKey: the wiki's session key in dataDir, store.SecretKey.
func SecretKey(dataDir string) []byte { return store.SecretKey(dataDir) }

// ChangeTime: when st's file last changed, store.ChangeTime.
func ChangeTime(st os.FileInfo) time.Time { return store.ChangeTime(st) }

// IsHelp: arg asks for help, store.IsHelp.
func IsHelp(arg string) bool { return store.IsHelp(arg) }

// NewThrottle: a throttle that has counted nothing, store.NewThrottle.
func NewThrottle() *Throttle { return store.NewThrottle() }

// PairKey: a throttle's key for client and account, store.PairKey.
func PairKey(client, account string) string { return store.PairKey(client, account) }

// ReadFormatFile: the format noted in the file at path, store.ReadFormatFile.
func ReadFormatFile(path string) (int, error) { return store.ReadFormatFile(path) }

// ServerZone: the server's time zone, store.ServerZone.
func ServerZone() *time.Location { return store.ServerZone() }
