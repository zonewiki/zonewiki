// Helpers of content's tests whose files moved to the packages they
// test (internal/tasks, internal/pages), kept here for the tests that stay.

package content

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// heldBy: a copy of a task in a space's task file, and whose file it is.
type heldBy struct {
	owner access.Owner
	task  *access.Task
}

// membersWiki: a wiki whose users are in groups every way there is: alice
// in two (dev, ops) and, as dev is part of it, in product; bob in design
// and so in product; carol in dev but disabled; dana an admin in none; vera
// a viewer in ops; and the group old, which nobody is in.
func membersWiki(t *testing.T) *Content {
	t.Helper()
	cn := testContent(t, nil)
	withGroups(t, cn, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["vera"].Role = people.RoleViewer
	cn.Settings().Users["carol"].Disabled = true
	return cn
}

// taskDisk: what the wiki's folder holds of tasks: the copies of each
// task in the task files, by id (each run's wiki has its own ids:
// partWikiRun's ids say which is which); whose _tasks/files/<id>/ is there, by
// id.
type taskDisk struct {
	tasks map[string][]heldBy
	files map[string][]access.Owner
}

func (d taskDisk) in(id string, owner access.Owner) bool {
	return slices.ContainsFunc(d.tasks[id], func(h heldBy) bool { return h.owner == owner })
}

// commitPage changes a page and commits it, by Zonewiki's GitCommit
// (storeCommit: landed through the store where it isn't git).
func commitPage(t *testing.T, cn *Content, rel, user, msg string) string {
	t.Helper()
	if store.OpenerInUse() != nil {
		storeLand(t, cn, user, msg, map[string]string{rel: "# P\n\n" + msg + "\n"})
		return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	}
	path := writePageSaying(t, cn, rel, msg)
	if err := storeCommit(t, cn, user, msg, path); err != nil {
		t.Fatal(err)
	}
	return path
}

// copiesSaid: a plan's copies, each as the space it goes to names it and
// whether it was there already.
func copiesSaid(plan pages.UploadPlan) []string {
	var out []string
	for _, c := range plan.Copies {
		out = append(out, fmt.Sprintf("%s:%v", c.Rel, c.There))
	}
	return out
}

// gitOf: what git says in the wiki, asked args.
func gitOf(t *testing.T, cn *Content, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", cn.Cfg.Data}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

// lastCommitsWiki: a wiki with users (alice, bob) in git, and LastCommits
// starting over in it.
func lastCommitsWiki(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	return cn
}

// moveCommitText writes text to the page rel and commits it as user with
// msg; the commit's sha (wiki's commitText, movehistory_test.go).
func moveCommitText(t *testing.T, cn *Content, user, rel, text, msg string) string {
	t.Helper()
	if store.OpenerInUse() != nil {
		return storeLand(t, cn, user, msg, map[string]string{rel: text})
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	_ = os.MkdirAll(filepath.Dir(p), 0o777)
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := storeCommit(t, cn, user, msg, p); err != nil {
		t.Fatal(err)
	}
	return storeHead(t, cn)
}

// moveGitIn: git's output of args in the wiki, failing the test where git
// fails (wiki's gitIn, untrackstate_test.go).
func moveGitIn(t *testing.T, cn *Content, args ...string) string {
	t.Helper()
	r := cn.RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// moveHistoryContent: a content with git and users: alice in dev and ops,
// carol in dev, bob in ops; the main space everyone's (wiki's historyWiki,
// movehistory_test.go).
func moveHistoryContent(t *testing.T) *Content {
	t.Helper()
	cn := testContent(t, nil)
	withGroups(t, cn, nil, "alice:dev,ops", "carol:dev", "bob:ops")
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return cn
}

// wikiZoneForLogs: cn's wiki in its own timezone, Pacific/Kiritimati
// (UTC+14, the setting timezone), so that a log's times and days read
// as git's in it (git run with the wiki's TZ) differ from the server's.
func wikiZoneForLogs(t *testing.T, cn *Content) {
	t.Helper()
	zone, err := time.LoadLocation("Pacific/Kiritimati")
	if err != nil {
		t.Skip("no zone database:", err)
	}
	cur := cn.Current.Load()
	cur.Timezone, cur.Zone = "Pacific/Kiritimati", zone
}

// writePageSaying writes a page whose text is what (each change another).
func writePageSaying(t *testing.T, cn *Content, rel, what string) string {
	t.Helper()
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# P\n\n"+what+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}
