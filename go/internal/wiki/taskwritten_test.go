package wiki

import (
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
)

// A wiki's hook is start's taskWritten, which hands the write to news's
// handler (news.Hooks' TaskWritten), from NewWiki on: a hook that tells no
// one would pass every other test, since they replace it. So a task given
// to bob through the wiki must reach his mail, which news sends in the
// background (waited for up to ten seconds).
func TestAWikisTaskHookIsNewsHandler(t *testing.T) {
	t.Parallel()
	user := func(name string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\nemail = " + name + "@example.org\n"
	}
	wk, _ := configWiki(t, user("alice")+user("bob"))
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
