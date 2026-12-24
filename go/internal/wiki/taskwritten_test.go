package wiki

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
)

// A wiki's hook is start's taskWritten, which hands the write to news's
// handler (News.TaskWritten), from NewWiki on: a hook that tells no one
// would pass every test above, since they replace it.
// It compares the methods, not their receivers: Go shares one wrapper per
// method, so a hook bound to another Wiki would pass too; and so a task
// given to bob through the wiki must reach his mail, which news sends in
// the background (waited for up to ten seconds).
func TestAWikisTaskHookIsNewsHandler(t *testing.T) {
	t.Parallel()
	user := func(name string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\nemail = " + name + "@example.org\n"
	}
	wk, _ := configWiki(t, user("alice")+user("bob"))
	if wk.Tasks.Hooks.TaskWritten == nil || reflect.ValueOf(wk.Tasks.Hooks.TaskWritten).Pointer() != reflect.ValueOf(wk.taskWritten).Pointer() {
		t.Fatal("NewWiki's TaskWritten is not start's taskWritten, which hands it to news: a task write would tell no one")
	}
	smtp := startSMTP(t, false)
	plaintest.Set(t, &wk.Store.Cfg.Mail, smtp.config("none"))
	wk.News.SetMails(wk.Store.Settings(), "bob", []string{"assigned"})
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("alice"), "team", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	data := JSONObj{}
	data.Set("title", "Offer for Acme")
	data.Set("list", "team")
	data.Set("assignee", "bob")
	if _, err := wk.Tasks.CreateTask(access.AsUser("alice"), data, "Create task"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		smtp.mu.Lock()
		mail := smtp.data
		smtp.mu.Unlock()
		if strings.Contains(mail, "Subject: alice gave you a task: Offer for Acme") {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("bob's mail about the task he was given didn't come: the wiki's task hook tells no one (%q)", mail)
		}
	}
}
