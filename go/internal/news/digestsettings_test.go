package news

import (
	"slices"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/tasksyntax"
)

// The settings may change while a round of the morning's mails goes out: a
// user removed or disabled between two mails gets none, one whose address
// changed gets theirs at the new one. The change comes as the first mail is
// handed to the mail server.
func TestAMorningsRoundGoesByTheSettingsOfEachMail(t *testing.T) {
	user := func(name, address, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\nemail = " + address + "\n" + more
	}
	alice, bob := user("alice", "alice@example.org", ""), user("bob", "bob@example.org", "")
	for name, c := range map[string]struct {
		after string
		to    []string
	}{
		"nothing changed": {alice + bob, []string{"alice@example.org", "bob@example.org"}},
		"bob removed":     {alice, []string{"alice@example.org"}},
		"bob disabled":    {alice + user("bob", "bob@example.org", "disabled = yes\n"), []string{"alice@example.org"}},
		"another address": {alice + user("bob", "new@example.org", ""), []string{"alice@example.org", "new@example.org"}},
	} {
		wk, _, morning := digestWiki(t)
		newsMailOn(t, wk, "bob", "digest")
		for _, who := range []string{"alice", "bob"} {
			digestTaskBy(t, wk, who, map[string]string{"title": "Call the bank", "due_date": tasksyntax.IsoDay(morning)})
		}
		newsCommitPage(t, wk, "main/p.md", "alice", "For @bob") // what a mail to who is no user any more would still name
		after, err := newsZoneSettings(t, c.after)
		if err != nil {
			t.Fatal(err)
		}
		after = after.WithSpaceBook(wk.Settings().Spaces()) // the main space everyone's, as before
		if len(wk.WatchesOf("bob").Mentions) != 1 {
			t.Fatal("bob isn't told of the mention")
		}
		smtp := newsStartSMTP(t)
		smtp.taken = func() { wk.Current.Store(after) }
		newsSet(t, &wk.Cfg.Mail, smtp.config("none"))
		wk.sendDigests(morning.Add(30 * time.Minute))
		if wk.Settings() != after {
			t.Fatalf("%s: the settings didn't change in the round", name)
		}
		if to := tellWhoTo(t, smtp, len(c.to)); !slices.Equal(to, c.to) {
			t.Errorf("%s: mailed %q, want %q", name, to, c.to)
		}
	}
}
