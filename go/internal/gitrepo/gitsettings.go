// The settings every git gets: its environment, the hooks turned off (and the
// git version that can't), and the lines for .git/info/attributes.

package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// git (2.47+) starts its automatic maintenance after a commit as a detached
// background process. In the container Zonewiki is PID 1 and never reaps that
// orphan, so every commit left a zombie process behind until the PID limit
// was reached and nothing could start any more. Not detached, git runs the
// (usually trivial) maintenance itself and reaps its own children.
//
// Every path Zonewiki hands git is a file's name, never a pattern: a page may be
// called anything ("*", "p?", ":(glob)**/x"), and read as a pathspec such a
// name would match other files, another user's private pages among them
// (git show <sha> -- '*.md'). So git takes all pathspecs literally
// (GIT_LITERAL_PATHSPECS, git's --literal-pathspecs for every call); a call
// that means a pattern, or a command that refuses the setting (check-ignore),
// turns it off for itself (Call.Env).
//
// A commit doesn't pack: git's own maintenance after a commit (gc.auto) runs
// inside it, and when its turn comes that one commit, and the request that
// made it, waits for the whole repository's loose objects to be packed.
// Whoever commits packs when it suits them (Pack, Prune, Join, Drop).
//
// A reading git takes no lock (GIT_OPTIONAL_LOCKS=0, git's
// --no-optional-locks): git status writes back the index it has refreshed,
// and while it holds the index's lock a commit beside it (a task ticked off
// as the page asks what is uncommitted) failed, and the write answered 500.
//
// No git fetches an object its repository lacks (GIT_NO_LAZY_FETCH=1): in a
// partial clone git would ask the remote the repository's config names, by
// the program it names (remote.<name>.uploadpack, core.sshCommand, an ext::
// address), whoever put the repository there. Zonewiki keeps whole
// repositories and fetches only by a fetch of its own.
//
// Of the environment Zonewiki was started with, what names a repository is
// left out (withoutRepoVars): with GIT_DIR naming another one (Zonewiki
// started from a git hook, or a shell that exports it) the wiki's config and
// commits went to that other repository. Every call names its own instead
// (Repo.env: Dir's .git), unless its Repo is to Find one. A caller's own
// Repo.Env and Call.Env are kept, but can't change git's settings: those
// come after them (Repo.env).
var baseEnv = append(withoutRepoVars(os.Environ()),
	"GIT_LITERAL_PATHSPECS=1",
	"GIT_OPTIONAL_LOCKS=0",
	"GIT_NO_LAZY_FETCH=1",
)

// configPair: a setting every git of a kind runs with, given through the
// environment (GIT_CONFIG_KEY_n, GIT_CONFIG_VALUE_n): it wins over the
// repository's config, the user's and the system's.
type configPair struct{ key, value string }

// basePairs: the settings of every git Zonewiki runs. Maintenance not
// detached and no packing after a commit (above). And no hook, no
// fsmonitor, no signing: what a repository's config or its hooks/ folder
// names (a post-commit push, an fsmonitor command, hooks git init copied
// from the host's init.templateDir, a gpg.program a commit, a tag or a
// log's signature runs) never runs, whoever put it there. A hook folder
// that isn't one (/dev/null) has no hook in it; a config-based hook
// (hook.<name>.event and hook.<name>.command, in the repository's config,
// the user's or the system's), which core.hooksPath doesn't reach, is
// turned off by its event (hookEvents). A filter driver has no key that
// turns every one off: only the config of the wiki's own repositories and
// the host's name one to git, as an import never unpacks an archive's
// config and an adopt never reads its source's, whatever that names
// (adopt.MakeSkeleton copies the objects alone). And a repository is made with
// its refs in files, whatever the host's git makes: a start can mend no
// others (plainLayout).
var basePairs = append([]configPair{
	{"maintenance.autoDetach", "false"},
	{"gc.autoDetach", "false"},
	{"gc.auto", "0"},
	{"maintenance.auto", "false"},
	{"core.hooksPath", "/dev/null"},
	{"core.fsmonitor", "false"},
	{"commit.gpgSign", "false"},
	{"tag.gpgSign", "false"},
	{"log.showSignature", "false"},
	{"init.defaultRefFormat", "files"},
}, hookEventsOff()...)

// hookEvents: every hook event git knows (git 2.56's githooks list,
// hookEventsGit), each turned off with hook.<event>.enabled=false (git
// 2.55 on), which beats a hook's own hook.<name>.enabled. git has no key
// that turns every event off, so each is named, the ones no command of
// Zonewiki's runs today as well: a call added later opens no hole. With no
// hook enabled hook.jobs and hook.<name>.parallel have nothing to run. A
// git before config-based hooks (before 2.54; the tools image's is 2.43)
// ignores the keys, as it does any it doesn't know; 2.54 itself, which has
// them but not the key, is refused (CheckHooks). A newer git's new event
// would run: TestHookEventsGuard fails on a git newer than hookEventsGit.
var hookEvents = []string{"applypatch-msg", "pre-applypatch", "post-applypatch",
	"pre-commit", "pre-merge-commit", "prepare-commit-msg", "commit-msg", "post-commit",
	"pre-rebase", "post-checkout", "post-merge", "pre-push", "pre-receive", "update",
	"proc-receive", "post-receive", "post-update", "reference-transaction",
	"push-to-checkout", "pre-auto-gc", "post-rewrite", "sendemail-validate",
	"fsmonitor-watchman", "p4-changelist", "p4-prepare-changelist", "p4-post-changelist",
	"p4-pre-submit", "post-index-change"}

// hookEventsGit: the git (major, minor) whose hook list hookEvents is.
var hookEventsGit = [2]int{2, 56}

// CheckHooks: an error when the git on PATH runs hooks Zonewiki can't turn
// off, or doesn't say its version (hooksVersionError).
func CheckHooks(ctx context.Context) error {
	res := Repo{Find: true}.Run(ctx, Call{Timeout: 30 * time.Second}, "version")
	if res.Code != 0 {
		return fmt.Errorf("git version fails: %s", strings.TrimSpace(res.Stderr))
	}
	return hooksVersionError(res.Stdout)
}

// hooksVersionError: an error for git 2.54, `git version` answering out,
// which runs config-based hooks but has no hook.<event>.enabled to turn
// them off (2.55 brought it), and for an answer that names no version.
func hooksVersionError(out string) error {
	v, ok := gitVersion(out)
	switch {
	case !ok:
		return fmt.Errorf("git's version can't be read from %q: Zonewiki can't tell whether it turns its hooks off", strings.TrimSpace(out))
	case v == [2]int{2, 54}:
		return errors.New("git 2.54 runs hooks Zonewiki can't turn off; use 2.55 or later, or 2.53 or earlier")
	}
	return nil
}

// gitVersion: git's (major, minor) from `git version`'s output ("git
// version 2.56.1", "... 2.39.5 (Apple Git-154)", "... 2.45.2.windows.1").
func gitVersion(out string) ([2]int, bool) {
	m := gitVersionRe.FindStringSubmatch(out)
	if m == nil {
		return [2]int{}, false
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	return [2]int{major, minor}, err1 == nil && err2 == nil
}

var gitVersionRe = regexp.MustCompile(`^git version (\d+)\.(\d+)`)

// hookEventsOff: hook.<event>.enabled=false for each of hookEvents.
func hookEventsOff() []configPair {
	var pairs []configPair
	for _, e := range hookEvents {
		pairs = append(pairs, configPair{"hook." + e + ".enabled", "false"})
	}
	return pairs
}

// syncPairs: what a Repo that syncs adds to basePairs: git syncs its packs,
// their indexes and the commit-graph, each before its rename, as what they
// stand for is removed after. Neither a loose object nor a ref: what a
// power cut takes of those a start mends (MendHistory), and commits the
// texts anew (store's CommitSaved). Not the index: a start builds a damaged
// one anew (MendIndex). The names (the folders) git never syncs: whoever
// packs does (SyncPacks). Not "none,pack": git passes over none in a list.
var syncPairs = []configPair{{"core.fsync", "pack,derived-metadata,-loose-object,-reference"}}

// syncRefPairs: syncPairs for a Repo that has every object and the refs
// synced too: syncRefs, and where no start could mend them (plainLayout).
var syncRefPairs = []configPair{{"core.fsync", "objects,derived-metadata,reference"}}

// configEnv: pairs as git's environment, GIT_CONFIG_COUNT their number and
// each one's index its place in pairs.
func configEnv(pairs []configPair) []string {
	env := []string{"GIT_CONFIG_COUNT=" + strconv.Itoa(len(pairs))}
	for i, p := range pairs {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, p.key), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, p.value))
	}
	return env
}

// settingInArgs: an error when args give git one of the settings
// (basePairs, syncPairs) before its command, with -c or --config-env,
// which git takes over GIT_CONFIG_COUNT: a call can't turn a hook back on
// or name one of its own.
// Each -c and --config-env among git's options counts, wherever it stands
// (gitValueOptions' values are skipped, not read as the command), and
// none may give a key that would set one from elsewhere (settingIn).
func settingInArgs(args []string) error {
	for i := 0; i < len(args) && strings.HasPrefix(args[i], "-"); i++ {
		kv, ok := strings.CutPrefix(args[i], "--config-env=")
		switch {
		case args[i] == "-c" || args[i] == "--config-env":
			if i++; i == len(args) {
				return nil
			}
			kv, ok = args[i], true
		case slices.Contains(gitValueOptions, args[i]):
			i++
		}
		if !ok {
			continue
		}
		if key := settingIn(kv); key != "" {
			return fmt.Errorf("git %s: %s gives Zonewiki's settings, not a call's", args[i], key)
		}
	}
	return nil
}

// gitValueOptions: git's own options (before its command) whose value is
// the next argument, as git 2.56 takes them.
var gitValueOptions = []string{"-C", "--git-dir", "--work-tree", "--namespace", "--attr-source"}

// argsSections: the config sections a call's -c can't name: include and
// includeIf load another file, whose settings git takes over
// GIT_CONFIG_COUNT, and hook names a config-based hook (its command, its
// event) or turns one back on.
var argsSections = []string{"include", "includeif", "hook"}

// settingIn: the key of a -c or --config-env value (key=value) when it is
// one of the settings or in one of argsSections, or an alias git reads
// options from (its own -c): one that isn't a shell command (!...), the
// call's own code. Else "".
func settingIn(kv string) string {
	key, value, _ := strings.Cut(kv, "=")
	section, _, _ := strings.Cut(key, ".")
	if slices.Contains(argsSections, strings.ToLower(section)) ||
		strings.EqualFold(section, "alias") && !strings.HasPrefix(value, "!") {
		return key
	}
	for _, p := range append(slices.Clone(basePairs), syncPairs...) {
		if strings.EqualFold(key, p.key) {
			return p.key
		}
	}
	return ""
}

// withoutRepoVars: env without the variables git takes as local to a
// repository, as `git rev-parse --local-env-vars` lists them (the same on
// git 2.43 and 2.56), and the GIT_CONFIG_KEY_n and GIT_CONFIG_VALUE_n that
// go with GIT_CONFIG_COUNT. And without GIT_PROTOCOL, which a client hands
// a git serving it, never Zonewiki's own. GIT_CONFIG_GLOBAL,
// GIT_CONFIG_SYSTEM and GIT_CONFIG_NOSYSTEM aren't among them and stay.
func withoutRepoVars(env []string) []string {
	local := []string{"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS",
		"GIT_CONFIG_COUNT", "GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE",
		"GIT_GRAFT_FILE", "GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX",
		"GIT_SHALLOW_FILE", "GIT_COMMON_DIR", "GIT_PROTOCOL"}
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(local, name) ||
			strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_")
	})
}

// NoDeltaAttributes: lines for the repository's .git/info/attributes that
// keep git from looking for differences between the files under each of
// folders (glob patterns of folders: "_assets", "private/*/_assets"):
// uploads, images and PDFs, which have none worth finding. With 300 MB of
// them a Join took 15 s, and 0.6 s with these lines, for the same size.
func NoDeltaAttributes(folders ...string) []string {
	out := make([]string, len(folders))
	for i, f := range folders {
		out[i] = f + "/** -delta"
	}
	return out
}

// AsStoredAttributes: the line for the repository's .git/info/attributes
// that has git store each file as it is on disk, and write it out as it is
// stored, whatever a .gitattributes in the files says: no filter driver, no
// other encoding, no line ends changed (core.autocrlf's neither), no $Id$
// filled in. It wins over every .gitattributes, their macros and the
// attributes of the host's own config. -working-tree-encoding would be an
// error of git's, so that one is unset with "!".
const AsStoredAttributes = "* -filter !working-tree-encoding -text !eol -ident"
