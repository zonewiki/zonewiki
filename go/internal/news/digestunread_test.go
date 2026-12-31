package news

import (
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// Where some of the tasks alice sees can't be read, her morning's mail says
// so, naming nothing of them; bob, who doesn't see them, and a viewer, whose
// mail has no tasks, are told nothing.
func TestTheMorningsMailSaysTasksCouldntBeRead(t *testing.T) {
	t.Parallel()
	newsOnDiskOnly(t, "a task file overwritten by hand")
	wk, _, morning := digestWiki(t)
	digestTaskBy(t, wk, "alice", map[string]string{"title": "Call the bank", "due_date": tasksyntax.IsoDay(morning)})
	body := func(user string) string {
		_, body := wk.digestFor(user, morning.Add(-time.Hour), morning).mail(wk.Settings())
		return body
	}
	if got := body("alice"); !strings.Contains(got, "DUE TODAY\n\n  Call the bank\n") || strings.Contains(got, tasksUnreadSaid) {
		t.Fatalf("all read: %s", got)
	}
	path := wk.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))
	if err := os.WriteFile(path, []byte("[{"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.TaskFiles.ForgetParsed()
	if !wk.SeesUnreadTasks(access.AsUser("alice")) {
		t.Fatal("alice's tasks can be read")
	}
	if got := body("alice"); !strings.Contains(got, "\nUPDATES ON YOUR TASKS\n\n  "+tasksUnreadSaid+"\n") || strings.Contains(got, "DUE TODAY") {
		t.Errorf("alice's: %s", got)
	}
	for _, user := range []string{"bob", "vera"} {
		if got := body(user); strings.Contains(got, tasksUnreadSaid) {
			t.Errorf("%s's: %s", user, got)
		}
	}
	// A file mended once it was read: the mail lacks its tasks still. One
	// broken since is said too: what is asked after the tasks may lack them.
	put := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Error(err)
		}
	}
	// Her watch file, which can't be read, has each look at it ask the time:
	// for her mentions, once her tasks were read.
	if err := os.WriteFile(wk.WatchPath("alice"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.WatchStore.By = nil
	wk.WatchesOf("alice")
	closed := wk.TaskFiles.ClosedPath(taskmodel.UserOwner("alice"))
	for name, c := range map[string]struct {
		path, before, then string
		sinceClosed        bool // changed once the closed ones were read too, else before
	}{
		"the open ones mended":   {path, "[{", "[]", false},
		"the closed ones mended": {closed, "[{", "[]", true},
		"the open ones broken":   {path, "[]", "[{", true},
	} {
		put(path, "[]")
		put(closed, "[]")
		put(c.path, c.before)
		wk.TaskFiles.ForgetParsed()
		readClosed, changed := false, false
		change := func() {
			if !changed {
				changed = true
				put(c.path, c.then)
			}
		}
		wk.TaskFiles.Now = func() time.Time { // asked by the read of the closed ones
			readClosed = true
			if !c.sinceClosed {
				change()
			}
			return morning
		}
		newsSet(t, &wk.Clock, func() time.Time {
			if readClosed {
				change()
			}
			return morning
		})
		got := body("alice")
		if unread := wk.SeesUnreadTasks(access.AsUser("alice")); !changed || !strings.Contains(got, tasksUnreadSaid) || unread != (c.then == "[{") {
			t.Errorf("alice's, %s meanwhile (%v), unread now %v: %s", name, changed, unread, got)
		}
	}
}

// The line sends no mail of its own; along with one it stands first in the
// tasks' part, before the updates there are.
func TestTasksUnreadSendNoMailOfTheirOwn(t *testing.T) {
	t.Parallel()
	d := digest{user: "bob", tasksUnread: tasksUnreadSaid}
	if d.worthSending() {
		t.Error("a mail is sent for the line alone")
	}
	d.Updates = []digestTask{{Path: "/tasks?task=t", Title: "Water", Says: "anna commented"}}
	if _, body := d.mail(&people.Settings{}); !strings.Contains(body, "\nUPDATES ON YOUR TASKS\n\n  "+tasksUnreadSaid+"\n\n  Water\n  anna commented\n") {
		t.Errorf("the mail: %s", body)
	}
}

// While digest.json is there but can't be read, who was told what isn't
// known: no mail goes out, the file stays as it is, and the log says so
// once, however often the loop looks. Once it is gone, the morning goes on
// as a first start's.
func TestNoMorningsMailWhileWhoHadItCantBeRead(t *testing.T) {
	wk, smtp, morning := digestWiki(t)
	digestTaskBy(t, wk, "alice", map[string]string{"title": "Call the bank", "due_date": tasksyntax.IsoDay(morning)})
	if err := os.Mkdir(wk.digestPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	wk.digestState.by = nil // as at a start
	said := digestLooks(t, wk, morning)
	if n, mail := smtp.mailsSent(); n != 0 {
		t.Errorf("%d mails: %s", n, mail)
	}
	if at, err := os.Stat(wk.digestPath()); err != nil || !at.IsDir() {
		t.Errorf("written over: %v, %v", at, err)
	}
	if n := strings.Count(said, "digest.json can't be read, so nobody gets one"); n != 1 {
		t.Errorf("said %d times, want once: %s", n, said)
	}
	if got := wakeFile(t, wk); got != morning.UTC().Format(time.RFC3339)+"\n" {
		t.Errorf("to be started at %q, want this morning, whose mail waits", got)
	}
	if err := os.Remove(wk.digestPath()); err != nil {
		t.Fatal(err)
	}
	wk.sendDigests(morning.Add(10 * time.Minute))
	if n, _ := smtp.mailsSent(); n != 1 {
		t.Errorf("%d mails once it is mended, want alice's", n)
	}
}

// A digest.json that reads but doesn't hold what Zonewiki writes (a crash of
// the host may leave it empty, cut or of zeros: it isn't synced) is as one
// lost: the morning's mail goes out once, and the file is written anew,
// rather than nobody getting one until an admin looks into the log.
func TestADigestFileThatHoldsSomethingElseIsBegunAnew(t *testing.T) {
	for name, holds := range map[string]string{
		"empty":        "",
		"cut off":      `{"alice": {"day"`,
		"zeros":        "\x00\x00\x00\x00",
		"null":         "null\n",
		"another form": `{"alice": {"day": 5, "at": 1}}`,
	} {
		t.Run(name, func(t *testing.T) {
			wk, smtp, morning := digestWiki(t)
			digestTaskBy(t, wk, "alice", map[string]string{"title": "Call the bank", "due_date": tasksyntax.IsoDay(morning)})
			if err := os.WriteFile(wk.digestPath(), []byte(holds), 0o600); err != nil {
				t.Fatal(err)
			}
			wk.digestState.by = nil // as at a start
			said := digestLooks(t, wk, morning)
			if n, mail := smtp.mailsSent(); n != 1 {
				t.Errorf("%d mails, want alice's: %s", n, mail)
			}
			if n := strings.Count(said, "digest.json doesn't hold who was sent one"); n != 1 {
				t.Errorf("said %d times, want once: %s", n, said)
			}
			wk.digestState.by = nil
			if err := wk.loadDigests(); err != nil || wk.digestState.by["alice"].Day != tasksyntax.IsoDay(morning) {
				t.Errorf("not written anew: %v, %v", wk.digestState.by, err)
			}
		})
	}
}

// digestLooks: the loop's looks of three minutes from morning on, and what
// they logged.
func digestLooks(t *testing.T, wk *newsWiki, morning time.Time) string {
	t.Helper()
	return plaintest.StderrOf(t, func() {
		for i := range 3 {
			at := morning.Add(time.Duration(i) * time.Minute)
			wk.sendDigests(at)
			wk.WriteWake(at)
		}
	})
}
