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
}

// The line sends no mail of its own; along with one it stands first in the
// tasks' part, before the updates there are.
func TestTasksUnreadSendNoMailOfTheirOwn(t *testing.T) {
	t.Parallel()
	d := digest{user: "bob", tasksUnread: tasksUnreadSaid}
	if d.worthSending() {
		t.Error("a mail is sent for the line alone")
	}
	d.Updates = []digestTask{{ID: "t", Title: "Water", Says: "anna commented"}}
	if _, body := d.mail(&people.Settings{}); !strings.Contains(body, "\nUPDATES ON YOUR TASKS\n\n  "+tasksUnreadSaid+"\n\n  Water\n  anna commented\n") {
		t.Errorf("the mail: %s", body)
	}
}

// While digest.json is there but can't be read, who was told what isn't
// known: no mail goes out, the file stays as it is, and the log says so
// once, however often the loop looks. Once it reads, the morning goes on
// from what it says.
func TestNoMorningsMailWhileWhoHadItCantBeRead(t *testing.T) {
	for name, put := range map[string]func(path string) error{
		"a folder":    func(path string) error { return os.Mkdir(path, 0o700) },
		"cut off":     func(path string) error { return os.WriteFile(path, []byte(`{"alice": {"day"`), 0o600) },
		"no one's":    func(path string) error { return os.WriteFile(path, []byte("null\n"), 0o600) },
		"another day": func(path string) error { return os.WriteFile(path, []byte(`{"alice": {"day": 5}}`), 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			wk, smtp, morning := digestWiki(t)
			digestTaskBy(t, wk, "alice", map[string]string{"title": "Call the bank", "due_date": tasksyntax.IsoDay(morning)})
			if err := put(wk.digestPath()); err != nil {
				t.Fatal(err)
			}
			wk.digestState.by = nil // as at a start
			was, _ := os.ReadFile(wk.digestPath())
			said := plaintest.StderrOf(t, func() {
				for i := range 3 {
					wk.sendDigests(morning.Add(time.Duration(i) * time.Minute))
					wk.WriteWake(morning.Add(time.Duration(i) * time.Minute))
				}
			})
			if n, mail := smtp.mailsSent(); n != 0 {
				t.Errorf("%d mails: %s", n, mail)
			}
			if now, _ := os.ReadFile(wk.digestPath()); string(now) != string(was) {
				t.Errorf("written over: %s", now)
			}
			if n := strings.Count(said, "digest.json can't be read, so nobody gets one"); n != 1 {
				t.Errorf("said %d times, want once: %s", n, said)
			}
			if got := wakeFile(t, wk); got != morning.UTC().Format(time.RFC3339)+"\n" {
				t.Errorf("to be started at %q, want this morning, whose mail waits", got)
			}
			if err := os.RemoveAll(wk.digestPath()); err != nil {
				t.Fatal(err)
			}
			wk.sendDigests(morning.Add(10 * time.Minute))
			if n, _ := smtp.mailsSent(); n != 1 {
				t.Errorf("%d mails once it is mended, want alice's", n)
			}
		})
	}
}
