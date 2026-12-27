// The committer Zonewiki gives a repository that has none (GiveCommitter).

package spacerepo

import (
	"strings"

	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
)

// ownCommitter: git's settings for a commit by Zonewiki.
var ownCommitter = [][2]string{{"user.email", history.OwnEmail}, {"user.name", history.OwnName}}

// GiveCommitter: ownCommitter's name and address, each only where git has
// none, in the repository's config or the host's: exit 1 and no word, or
// an empty value (git refuses to commit with an empty name). On any other
// failure (one that couldn't start says why; found, and none named) nothing
// is set, so a person's own is never written over.
func (r Repo) GiveCommitter() {
	res := r.RunGit("config", "-z", "--get-regexp", `^user\.(email|name)$`)
	none := res.Code == 1 && res.Stderr == ""
	if !none && (res.Code != 0 || res.Stdout == "") {
		oplog.Logf("git config user.email and user.name can't be read in %s, and are left as they are: %s", r.Dir, strings.TrimSpace(res.Stderr))
		return
	}
	has := map[string]string{}
	for entry := range strings.SplitSeq(res.Stdout, "\x00") {
		key, value, _ := strings.Cut(entry, "\n") // no line end: a key without a value
		has[key] = value                          // the last one wins, as for git
	}
	for _, kv := range ownCommitter {
		if strings.TrimSpace(has[kv[0]]) == "" {
			r.configure(kv[0], kv[1])
		}
	}
}

// configure: key set to value in the repository's own config, a failure
// said in the log.
func (r Repo) configure(key, value string) {
	if res := r.RunGit("config", key, value); res.Code != 0 {
		oplog.Logf("git config %s failed in %s: %s", key, r.Dir, strings.TrimSpace(res.Stderr))
	}
}
