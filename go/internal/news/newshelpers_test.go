package news

// The helpers news's own tests call: news over a content of its own
// (testNews), made as NewWiki makes a wiki's, but without one, and copies
// of the wiki's helpers those tests used, each with a *newsWiki. Named
// news…, so none meets a name of another package's tests; the file moves
// with news's tests (go/internal/news) as it is.

import (
	"bufio"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
)

// TestMain: a change of the settings file is read at once (no wait of
// people.ReloadEvery since the last look), for every test, set once
// before any runs, as the wiki's tests do: a test that set it itself
// would race the tests running beside it.
func TestMain(m *testing.M) {
	people.ReloadEvery = 0
	os.Exit(m.Run())
}

// newsWiki: a content and the news on it, side by side, embedded, so that
// a test reaches both as wk.X, as the layers' own code does (a wiki spells
// each layer, wk.News.X).
type newsWiki struct {
	*content.Content
	*News
}

// testNews gives the test news of its own, on a content as content's
// testContent makes one: a store of a fresh folder made a wiki of a
// repository per space as a start makes a new one (StartFolder), with
// these pages (wiki rel without .md → text, as wikitest.New takes them:
// one in no store's folder fails the test; pages under secret/ are not
// for sharing) and the settings testWiki writes, the main space's first
// list written, and git on, each store's pages its first commit. Its
// hooks are NewWiki's, bound to the news once it is made (news needs the
// content, the content its hooks): a commit marks the task files
// (NoteTaskCommit) and tells who its pages name anew (TellCommit); a
// change of the settings does access's and content's parts of the wiki's
// settingsTaken and kicks the morning's mail (KickDigests), but ends no
// former admin's links (spaces'); a task written is news's (TaskWritten).
// When the test ends, what it still had running has ended, as Wiki.Settle
// waits for it.
func testNews(t testing.TB, pages map[string]string) *newsWiki {
	t.Helper()
	return testNewsOn(t, pages, nil)
}

// testNewsOn: testNews, with a repository too for each store key of keys
// that no page names (Data/<key>); skipped where keys are given and the
// wiki is kept in another store, which keeps it whole.
func testNewsOn(t testing.TB, pages map[string]string, keys []storage.StoreKey) *newsWiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if len(keys) > 0 && store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store is never split")
	}
	for rel := range pages {
		if _, _, ok := place.StoreOf(place.SpaceStores, rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	var nw *News
	var cn *content.Content
	cn, err := content.NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n",
		func(c store.Commit) {
			if c.Sha.ID != "" {
				cn.NoteTaskCommit(c.Changed, c.Sha)
			}
			nw.TellCommit(c)
		},
		func() { cn.ForgetSettingsCaches() },
		func(old, s *people.Settings) {
			_ = cn.EndGoneUsersGrants(old, s)
			nw.KickDigests()
		},
		tasks.Hooks{TaskWritten: func(w tasks.TaskWrite) { nw.TaskWritten(w) }})
	if err != nil {
		t.Fatal(err)
	}
	nw = New(cn)
	t.Cleanup(func() { settleNews(cn) })
	if err := cn.StartFolder(cn.Settings()); err != nil { // without git: newsMakeRepos commits the pages
		t.Fatal(err)
	}
	if err := cn.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	for rel, text := range pages {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if store.OpenerInUse() == nil { // another store keeps its own history
		newsMakeRepos(t, cn, pages, keys)
	}
	return &newsWiki{Content: cn, News: nw}
}

// newsMakeRepos: each store of cn that pages name, main and keys, made a
// repository in place as a format makes one (MakeSpaceRepo: its files,
// the test's pages, as its first commit) and listed (ListRepos), the stores read
// again (StartStores) and git set up on them (GitSetup).
func newsMakeRepos(t testing.TB, cn *content.Content, pages map[string]string, keys []storage.StoreKey) {
	t.Helper()
	made := map[storage.StoreKey]bool{place.MainSpaceName: true}
	for _, k := range keys {
		made[k] = true
	}
	for rel := range pages {
		k, _, _ := place.StoreOf(place.SpaceStores, rel)
		made[storage.StoreKey(k)] = true
	}
	for k := range made {
		dir := filepath.Join(cn.Cfg.Data, filepath.FromSlash(string(k)))
		run := store.SpaceRepoRun{Git: func(env []string, args ...string) store.GitResult { return newsGitAt(dir, env, args...) }}
		sha, err := store.MakeSpaceRepo(dir, string(k), time.Now().Unix(), run)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.ListRepos(cn.Cfg.Data, false, store.RepoMade{Key: string(k), How: store.RepoByFormat, Sha: sha}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := cn.StartStores(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
}

// newsGitAt: git run in dir, env added to the test's own.
func newsGitAt(dir string, env []string, args ...string) store.GitResult {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	code := 0
	if err := cmd.Run(); err != nil {
		code = -1
		if x, ok := err.(*exec.ExitError); ok {
			code = x.ExitCode()
		}
	}
	return store.GitResult{Code: code, Stdout: out.String(), Stderr: errOut.String()}
}

// newsGitIn: git run by hand in the repository of the store key of wk
// (Data/<key>), as a test's git in the wiki's folder goes to its page's
// space's.
func newsGitIn(wk *newsWiki, key string, args ...string) store.GitResult {
	return newsGitAt(filepath.Join(wk.Cfg.Data, filepath.FromSlash(key)), nil, args...)
}

// testNews's hooks are NewWiki's, each doing its part: one left out of
// testNews fails its part here. A commit of task files moves the task
// files' mark to it (NoteTaskCommit); a change of the settings ends a gone
// user's connections (EndGoneUsersGrants), forgets the pages' noshare tags
// (ForgetSettingsCaches) and kicks the morning's mail (KickDigests). Not
// in parallel: it shortens tasks.TaskMarkDelay, which every commit reads.
func TestTestNewsHasNewWikisHooks(t *testing.T) {
	newsSet(t, &tasks.TaskMarkDelay, 10*time.Millisecond)
	t.Run("commit", func(t *testing.T) {
		newsOnDiskOnly(t, "the task files' mark, which a start sets at git's HEAD (SetUpTasks)")
		wk := testNews(t, nil)
		newsWithUsers(t, wk, "alice")
		digestTaskBy(t, wk, "alice", map[string]string{"title": "Milk"})
		wk.SetUpTasks() // the mark, at the commit the repository is at
		if !wk.TasksChecked() {
			t.Fatal("the task files aren't checked after a start")
		}
		digestTaskBy(t, wk, "alice", map[string]string{"title": "Eggs"})
		for end := time.Now().Add(5 * time.Second); !wk.TasksChecked() && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
		if !wk.TasksChecked() {
			t.Error("the mark didn't follow Zonewiki's own commit of a task file")
		}
	})
	t.Run("settings", func(t *testing.T) {
		newsOnDiskOnly(t, "sharing mode judges a page by its file's path (IsNoshare asks SafePath), which a store with no files never gives")
		wk := testNews(t, map[string]string{"main/p": "---\ntags: [noshare]\n---\n# P\n"})
		newsWithUsers(t, wk, "alice", "bob")
		if _, _, err := wk.NewGrant("bob", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
		if !wk.IsNoshare("main/p") {
			t.Fatal("p, tagged noshare, is for sharing")
		}
		wk.Kicked() // a kick from before, if any
		after, err := newsZoneSettings(t, "noshare = #other\n[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
		if err != nil {
			t.Fatal(err)
		}
		wk.BetweenRequests(after)
		if grants, err := wk.ReadGrants(); err != nil || len(grants) != 0 {
			t.Errorf("bob, gone, keeps his connections: %+v (%v)", grants, err)
		}
		if wk.IsNoshare("main/p") {
			t.Error("p is still not for sharing, by a tag the settings no longer name")
		}
		if !wk.Kicked() {
			t.Error("the morning's mail wasn't told to look again")
		}
	})
}

// settleNews: what the content still has running ended, as Wiki.Settle
// waits for it: a pack a commit started (waited for up to ten seconds), a
// change of the settings waiting for the requests running, and the mark
// that follows a commit of task files not written (EndTasksMark).
func settleNews(cn *content.Content) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		cn.Packing.Lock()
		running := cn.Packing.Running
		cn.Packing.Unlock()
		if !running || time.Now().After(end) {
			break
		}
	}
	cn.Draining.Wait()
	cn.EndTasksMark()
}

// newsConfig: test news with this settings file, Zonewiki started on it,
// and a space's file for each group it names (WriteGroupSpaces), as the
// wiki's configWiki.
func newsConfig(t *testing.T, text string) (*newsWiki, string) {
	t.Helper()
	return newsConfigOn(t, testNews(t, nil), text)
}

// newsSet changes a variable for one test.
func newsSet[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// newsMailOn: the mails name turned on, kinds comma-separated ("" none).
func newsMailOn(t *testing.T, wk *newsWiki, name, kinds string) {
	t.Helper()
	wk.SetMails(wk.Settings(), name, strings.Split(kinds, ","))
}

// newsCommitPage changes a page and commits it, by Zonewiki's Land.
func newsCommitPage(t *testing.T, wk *newsWiki, rel, user, msg string) string {
	t.Helper()
	newsCommitText(t, wk, user, rel, "# P\n\n"+msg+"\n", msg)
	return filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
}

// newsZoneSettings: the settings this settings file's text gives.
func newsZoneSettings(t *testing.T, text string) (*people.Settings, error) {
	t.Helper()
	f, err := settingsfile.Parse("config", text, people.SettingsKeys)
	if err != nil {
		t.Fatal(err)
	}
	return people.LoadSettings(f)
}

// newsSMTP: an SMTP server on localhost that takes mail without TLS (the
// wiki's fakeSMTP, without STARTTLS). It keeps the commands and the last
// mail's text.
type newsSMTP struct {
	ln       net.Listener
	mu       sync.Mutex
	commands []string
	data     string
}

// newsStartSMTP: a newsSMTP listening until the test ends.
func newsStartSMTP(t *testing.T) *newsSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &newsSMTP{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s
}

func (s *newsSMTP) serve(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	say := func(line string) { conn.Write([]byte(line + "\r\n")) }
	say("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.mu.Lock()
		s.commands = append(s.commands, line)
		s.mu.Unlock()
		switch verb := strings.ToUpper(strings.Fields(line + " x")[0]); verb {
		case "EHLO":
			say("250 fake")
		case "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.data = b.String()
			s.mu.Unlock()
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

// config: the mail settings that send to this server, with this TLS mode.
func (s *newsSMTP) config(tlsMode string) store.MailConfig {
	host, port, _ := net.SplitHostPort(s.ln.Addr().String())
	env := map[string]string{"ZONE_SMTP_HOST": host, "ZONE_SMTP_PORT": port,
		"ZONE_SMTP_TLS": tlsMode, "ZONE_MAIL_FROM": "wiki@example.org"}
	m, err := store.LoadMail(func(k string) string { return env[k] })
	if err != nil {
		panic(err)
	}
	return m
}

// mailsSent: how many mails the server took, and the last one's text.
func (s *newsSMTP) mailsSent() (int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.commands {
		if strings.EqualFold(c, "DATA") {
			n++
		}
	}
	return n, strings.ReplaceAll(s.data, "\r\n", "\n")
}

// newsOnDiskOnly: the test skipped where the wiki is kept in a store
// other than git's (store.OpenerInUse(): the SQLite store, under the tag
// sqlitestore), since what it looks at only a disk has (why).
func newsOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// newsConfigOn: newsConfig's settings file text put on wk, as the wiki's configWikiOn.
func newsConfigOn(t *testing.T, wk *newsWiki, text string) (*newsWiki, string) {
	t.Helper()
	path := wk.Store.ConfigPath()
	if text != "" {
		if err := settingsfile.Write(path, text); err != nil {
			t.Fatal(err)
		}
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := wk.Access.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	if people.ReloadEvery != 0 { // the wiki's own tests set it once, for tests that run at once (TestMain)
		newsSet(t, &people.ReloadEvery, 0)
	}
	if _, err := wk.Store.StartStores(s); err != nil {
		t.Fatal(err)
	}
	return wk, path
}
