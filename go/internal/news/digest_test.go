package news

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

// digestWiki: news in git with alice, bob (both with an address) and
// vera (a viewer), a mail server, a shared list team, and the clock at the
// last 7:00 there was. alice turned the morning's mail on.
func digestWiki(t *testing.T) (*newsWiki, *newsSMTP, time.Time) {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\nemail = " + name + "@example.org\n" + more
	}
	wk, _ := newsConfig(t, "base-url = https://wiki.example.org\n"+user("alice", "")+user("bob", "")+user("vera", "role = viewer\n"))
	smtp := newsStartSMTP(t)
	newsSet(t, &wk.Cfg.Mail, smtp.config("none"))
	y, m, d := time.Now().Date()
	morning := time.Date(y, m, d, 7, 0, 0, 0, time.Local)
	if time.Now().Before(morning) {
		// The commits these tests make have git's clock, and count as news
		// only after a watch that began at the tests' own: before 7:00 the
		// morning is yesterday's.
		morning = morning.AddDate(0, 0, -1)
	}
	clock := morning
	newsSet(t, &wk.Clock, func() time.Time { return clock })
	var err error
	wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.CreateListOp(ph, access.AsUser("alice"), "team", false, false, "", "")
	})
	if err != nil {
		t.Fatal(err)
	}
	newsMailOn(t, wk, "alice", "digest")
	return wk, smtp, morning
}

func digestTaskBy(t *testing.T, wk *newsWiki, by string, fields map[string]string) *access.Task {
	t.Helper()
	data := jsonobj.Obj{}
	for k, v := range fields {
		data[k], _ = json.Marshal(v)
	}
	task, err := wk.CreateTask(access.AsUser(by), data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// A run of the morning's mails that looked into someone tells whoever
// listens (the web's idle exit, News.DigestsSent), once per run; a run
// outside the morning, or one that finds everyone looked into today,
// tells no one.
func TestTheMorningsMailTellsWhenItLooked(t *testing.T) {
	t.Parallel()
	wk, _, morning := digestWiki(t)
	told := 0
	wk.DigestsSent = func() { told++ }
	wk.sendDigests(morning.Add(-time.Minute))
	if told != 0 {
		t.Fatalf("told %d times before the morning", told)
	}
	wk.sendDigests(morning.Add(30 * time.Minute))
	if told != 1 {
		t.Fatalf("told %d times after alice's morning's mail, want 1", told)
	}
	wk.sendDigests(morning.Add(40 * time.Minute))
	if told != 1 {
		t.Fatalf("told %d times after a run that looked into no one, want still 1", told)
	}
}

func TestTheMorningsMail(t *testing.T) {
	t.Parallel()
	wk, smtp, morning := digestWiki(t)
	day := tasksyntax.IsoDay(morning)
	// What is alice's: a task she gave bob, which he comments on; a page
	// she watches, which he changes; a task due today, one overdue; and
	// what isn't: bob's own task, a page she doesn't watch.
	given := digestTaskBy(t, wk, "alice", map[string]string{"title": "Offer for Acme", "list": "team", "assignee": "bob"})
	if _, err := wk.AddComment(access.AsUser("bob"), given.ID, "Waiting for the contract", "Comment"); err != nil {
		t.Fatal(err)
	}
	digestTaskBy(t, wk, "alice", map[string]string{"title": "Call the bank", "due_date": day})
	digestTaskBy(t, wk, "alice", map[string]string{"title": "File the taxes", "due_date": tasksyntax.IsoDay(morning.AddDate(0, 0, -3))})
	digestTaskBy(t, wk, "bob", map[string]string{"title": "Bob's secret errand", "due_date": day})
	newsCommitPage(t, wk, "main/roadmap.md", "alice", "Create roadmap")
	newsCommitPage(t, wk, "main/other.md", "alice", "Create other")
	wk.SetWatch(access.AsUser("alice"), "main/roadmap", true)
	newsCommitPage(t, wk, "main/roadmap.md", "bob", "Update roadmap")
	newsCommitPage(t, wk, "main/other.md", "bob", "Update other")

	// Before 7 and from noon on: nothing.
	wk.sendDigests(morning.Add(-time.Minute))
	wk.sendDigests(morning.Add(5 * time.Hour))
	if n, _ := smtp.mailsSent(); n != 0 {
		t.Fatalf("%d mails outside the morning", n)
	}
	wk.sendDigests(morning.Add(30 * time.Minute))
	n, mail := smtp.mailsSent()
	if n != 1 {
		t.Fatalf("%d mails, want alice's alone (bob didn't turn it on)", n)
	}
	for _, want := range []string{
		"To: alice@example.org\n",
		"Subject: Zonewiki: 1 update, 1 watched page changed, 1 task due today\n",
		"Good morning, alice.",
		"UPDATES ON YOUR TASKS\n\n  Offer for Acme\n  bob commented\n  https://wiki.example.org/tasks?task=" + given.ID + "%40main\n",
		"All of them: https://wiki.example.org/updates\n",
		"PAGES YOU WATCH\n\n  main/roadmap, changed by bob\n  https://wiki.example.org/page/main/roadmap\n",
		"What changed: https://wiki.example.org/changes?watched=1\n",
		"DUE TODAY\n\n  Call the bank\n",
		"OVERDUE\n\n  File the taxes\n  due " + tasksyntax.IsoDay(morning.AddDate(0, 0, -3)) + "\n",
		"To turn it off, open https://wiki.example.org/notifications.\n",
	} {
		if !strings.Contains(mail, want) {
			t.Errorf("the mail lacks %q:\n%s", want, mail)
		}
	}
	for _, not := range []string{"Bob's secret errand", "main/other"} {
		if strings.Contains(strings.SplitN(mail, "Good morning", 2)[1], not) {
			t.Errorf("the mail names %q:\n%s", not, mail)
		}
	}
	// Once a day.
	wk.sendDigests(morning.Add(40 * time.Minute))
	if n, _ := smtp.mailsSent(); n != 1 {
		t.Fatalf("%d mails after a second look that morning", n)
	}

	// The next morning nothing is new: the update and the page were told
	// (she has looked at the page since), and what was due is only overdue
	// now. No mail.
	wk.ReadWatched(&shared.Req{User: access.AsUser("alice")})
	next := morning.AddDate(0, 0, 1)
	wk.sendDigests(next.Add(30 * time.Minute))
	if n, mail := smtp.mailsSent(); n != 1 {
		t.Fatalf("a mail on a morning with nothing new:\n%s", mail)
	}

	// The morning after, bob has commented again: one mail, with the
	// update, what is overdue along with it, and no page.
	newsSet(t, &wk.Clock, func() time.Time { return next.Add(3 * time.Hour) })
	if _, err := wk.AddComment(access.AsUser("bob"), given.ID, "Signed", "Comment"); err != nil {
		t.Fatal(err)
	}
	wk.sendDigests(next.AddDate(0, 0, 1).Add(30 * time.Minute))
	n, mail = smtp.mailsSent()
	if n != 2 || !strings.Contains(mail, "Subject: Zonewiki: 1 update\n") || !strings.Contains(mail, "bob commented twice") ||
		strings.Contains(mail, "PAGES YOU WATCH") || strings.Contains(mail, "DUE TODAY") ||
		!strings.Contains(mail, "OVERDUE\n\n  File the taxes") || !strings.Contains(mail, "\n  Call the bank\n  due "+day) {
		t.Fatalf("%d mails; the last:\n%s", n, mail)
	}
}

func TestTheMorningsMailIsForWhoSeesIt(t *testing.T) {
	t.Parallel()
	wk, smtp, morning := digestWiki(t)
	newsMailOn(t, wk, "bob", "digest")
	// alice's private page, which bob watches by its folder, and her
	// private task: nothing of either is bob's news.
	wk.SetWatch(access.AsUser("bob"), shared.FolderKey(layouttest.Own("alice")), true)
	newsCommitPage(t, wk, layouttest.Own("alice", "diary.md"), "alice", "Update ~/alice/home/diary")
	digestTaskBy(t, wk, "alice", map[string]string{"title": "Her private errand", "due_date": tasksyntax.IsoDay(morning)})
	wk.sendDigests(morning.Add(30 * time.Minute))
	n, mail := smtp.mailsSent()
	if n != 1 || !strings.Contains(mail, "To: alice@example.org") || !strings.Contains(mail, "Her private errand") {
		t.Fatalf("%d mails, want alice's about her own task:\n%s", n, mail)
	}
	if d := wk.digestFor("bob", morning.Add(-24*time.Hour), morning); d.worthSending() || d.OlderPages+len(d.Overdue) > 0 {
		t.Errorf("bob's mail has something of alice's: %+v", d)
	}
	// A viewer has no mail about tasks to turn on (theirs is the morning's
	// alone: TestAViewersMorningsMail), and one who is disabled gets none.
	if wk.SetMails(wk.Settings(), "vera", []string{"assigned", "comments"}); len(wk.WatchesOf("vera").Mail) > 0 {
		t.Errorf("a viewer turned on %v", wk.WatchesOf("vera").Mail)
	}
	wk.Settings().Users["alice"].Disabled = true
	wk.digestState.Lock()
	wk.digestState.by = nil
	wk.digestState.Unlock()
	_ = os.Remove(wk.digestPath())
	wk.sendDigests(morning.Add(45 * time.Minute))
	if n, _ := smtp.mailsSent(); n != 1 {
		t.Errorf("%d mails: one went to a disabled user", n)
	}
}

func TestNoMorningsMailWithoutAMailServer(t *testing.T) {
	t.Parallel()
	wk, _, morning := digestWiki(t)
	newsSet(t, &wk.Cfg.Mail, store.MailConfig{})
	digestTaskBy(t, wk, "alice", map[string]string{"title": "Call the bank", "due_date": tasksyntax.IsoDay(morning)})
	wk.sendDigests(morning.Add(30 * time.Minute))
	if pagedisk.Exists(wk.digestPath()) {
		t.Error("a morning was noted where no mail can go out")
	}
}

func wakeFile(t *testing.T, wk *newsWiki) string {
	t.Helper()
	b, err := os.ReadFile(wk.wakePath())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// .zone/wake names the next moment Zonewiki has something to do by itself:
// this morning's 7:00 while a user who wants the morning's mail still waits
// for it, tomorrow's after, in UTC whatever the wiki's timezone; with
// nobody who wants the mail there is no file.
func TestWhenToBeStarted(t *testing.T) {
	t.Parallel()
	wk, _, morning := digestWiki(t)
	stamp := func(at time.Time) string { return at.UTC().Format(time.RFC3339) + "\n" }
	tomorrow := morning.AddDate(0, 0, 1)

	// Before the morning: today's 7:00.
	wk.WriteWake(morning.Add(-3 * time.Hour))
	if got := wakeFile(t, wk); got != stamp(morning) {
		t.Fatalf("before the morning: %q, want %q", got, stamp(morning))
	}
	// In the morning, alice still waits for hers: due now, as today's 7:00.
	wk.WriteWake(morning.Add(2 * time.Hour))
	if got := wakeFile(t, wk); got != stamp(morning) {
		t.Errorf("in the morning, not sent: %q", got)
	}
	// Looked into: tomorrow's.
	wk.sendDigests(morning.Add(2 * time.Hour))
	wk.WriteWake(morning.Add(2*time.Hour + time.Minute))
	if got := wakeFile(t, wk); got != stamp(tomorrow) {
		t.Errorf("after this morning's: %q, want %q", got, stamp(tomorrow))
	}
	// The afternoon of a day nobody was looked into: the morning is over.
	wk.digestState.Lock()
	wk.digestState.by = map[string]digestSent{}
	wk.digestState.Unlock()
	wk.WriteWake(morning.Add(6 * time.Hour))
	if got := wakeFile(t, wk); got != stamp(tomorrow) {
		t.Errorf("in the afternoon: %q, want %q", got, stamp(tomorrow))
	}
	// The file is the owner's alone, and one line.
	if fi, err := os.Stat(wk.wakePath()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the file: %v, %v", fi, err)
	}
	// Nobody wants the mail: no file. Nor without a way to send mail.
	newsMailOn(t, wk, "alice", "assigned")
	wk.WriteWake(morning)
	if got := wakeFile(t, wk); got != "" {
		t.Errorf("nobody wants the morning's mail: %q", got)
	}
	newsMailOn(t, wk, "alice", "digest")
	wk.WriteWake(morning)
	if wakeFile(t, wk) == "" {
		t.Fatal("no file again")
	}
	newsSet(t, &wk.Cfg.Mail, store.MailConfig{})
	wk.WriteWake(morning)
	if got := wakeFile(t, wk); got != "" {
		t.Errorf("no mail set up: %q", got)
	}
}

// The morning is the wiki's timezone's: 7:00 in Vienna is 6:00 UTC in
// winter and 5:00 in summer, and the day before a clock change says the
// next morning's hour as it will be.
func TestWhenToBeStartedInTheWikisTimezone(t *testing.T) {
	t.Parallel()
	wk, _, _ := digestWiki(t)
	text, err := os.ReadFile(wk.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	s, err := newsZoneSettings(t, "timezone = Europe/Vienna\n"+string(text))
	if err != nil {
		t.Fatal(err)
	}
	wk.Current.Store(s)
	for at, want := range map[string]string{
		"2026-01-15T03:00:00Z": "2026-01-15T06:00:00Z", // 4:00 in Vienna: today's 7:00
		"2026-01-15T14:00:00Z": "2026-01-16T06:00:00Z", // the afternoon: tomorrow's
		"2026-07-15T23:30:00Z": "2026-07-16T05:00:00Z", // 1:30 on the 16th there, summer time
		"2026-03-28T14:00:00Z": "2026-03-29T05:00:00Z", // the night the clocks go forward
	} {
		t0, _ := time.Parse(time.RFC3339, at)
		got, ok := wk.nextWake(s, t0)
		if !ok || got.UTC().Format(time.RFC3339) != want {
			t.Errorf("at %s: %s (%v), want %s", at, got.UTC().Format(time.RFC3339), ok, want)
		}
	}
}

// A viewer has the morning's mail of the pages they watch, and of nothing
// else: no task is given to a viewer, and they have no My tasks. The other
// kinds stay off.
func TestAViewersMorningsMail(t *testing.T) {
	t.Parallel()
	wk, smtp, morning := digestWiki(t)
	newsMailOn(t, wk, "alice", "")
	digestTaskBy(t, wk, "alice", map[string]string{"title": "Shared and due", "list": "team", "due_date": tasksyntax.IsoDay(morning)})
	newsCommitPage(t, wk, "main/handbook.md", "alice", "Create handbook")
	wk.SetWatch(access.AsUser("vera"), "main/handbook", true)
	newsCommitPage(t, wk, "main/handbook.md", "bob", "Update handbook")
	s := wk.Settings()
	if wk.Mails(s, "vera", "digest") {
		t.Fatal("a viewer has the mail before turning it on")
	}
	wk.SetMails(s, "vera", []string{"digest", "assigned"})
	for _, kind := range []string{"assigned", "mentioned", "comments"} {
		if wk.Mails(s, "vera", kind) {
			t.Errorf("a viewer gets the mail %q", kind)
		}
	}
	if !wk.Mails(s, "vera", "digest") {
		t.Fatal("the morning's mail isn't on")
	}
	wk.sendDigests(morning.Add(10 * time.Minute))
	n, mail := smtp.mailsSent()
	if n != 1 {
		t.Fatalf("%d mails", n)
	}
	for _, want := range []string{"To: vera@example.org\n", "Subject: Zonewiki: 1 watched page changed\n", "PAGES YOU WATCH\n\n  main/handbook, changed by bob\n",
		"To turn it off, open https://wiki.example.org/notifications."} {
		if !strings.Contains(mail, want) {
			t.Errorf("no %q in:\n%s", want, mail)
		}
	}
	if strings.Contains(mail, "Shared and due") || strings.Contains(mail, "DUE TODAY") {
		t.Errorf("a viewer's mail has tasks:\n%s", mail)
	}
	// A morning with a task due and no page changed sends a viewer nothing.
	later := time.Now().Add(time.Hour) // after the commits, which have git's clock
	if d := wk.digestFor("vera", later, later.Add(time.Hour)); d.worthSending() {
		t.Errorf("worth sending without a page changed: %+v", d)
	}
	// Off; and off for a viewer who is disabled. The choice stays with
	// their watches when they watch nothing any more.
	wk.SetWatch(access.AsUser("vera"), "main/handbook", false)
	if !slices.Equal(wk.WatchesOf("vera").Mail, []string{"digest"}) {
		t.Error("the choice went with the last watch")
	}
	wk.Settings().Users["vera"].Disabled = true
	if wk.Mails(wk.Settings(), "vera", "digest") {
		t.Error("a disabled viewer has the mail")
	}
	wk.Settings().Users["vera"].Disabled = false
	wk.SetMails(wk.Settings(), "vera", nil)
	if wk.Mails(wk.Settings(), "vera", "digest") || pagedisk.Exists(wk.WatchPath("vera")) {
		t.Errorf("off: %v, file %v", wk.Mails(wk.Settings(), "vera", "digest"), pagedisk.Exists(wk.WatchPath("vera")))
	}
}

// A viewer is told of no task's news in the morning's mail (digestFor's
// cut): vera made a task of the shared list while she was an editor, and
// bob commented on it since; as an editor she is told, as a viewer not.
func TestAViewersMorningsMailHasNoUpdates(t *testing.T) {
	t.Parallel()
	wk, _, morning := digestWiki(t)
	vera := wk.Settings().Users["vera"]
	vera.Role = people.RoleEditor
	made := digestTaskBy(t, wk, "vera", map[string]string{"title": "Order paper", "list": "team"})
	if _, err := wk.AddComment(access.AsUser("bob"), made.ID, "Ordered", "Comment"); err != nil {
		t.Fatal(err)
	}
	since := morning.Add(-time.Hour)
	if d := wk.digestFor("vera", since, morning); len(d.Updates)+d.OlderUpdates != 1 {
		t.Fatalf("as an editor, vera isn't told of bob's comment: %+v", d)
	}
	vera.Role = people.RoleViewer
	if d := wk.digestFor("vera", since, morning); len(d.Updates)+d.OlderUpdates != 0 {
		t.Errorf("a viewer is told of a task's news: %+v", d)
	}
}

// What is new since the last mail is told by the wiki's clock, whose zone
// is ahead of the server's or behind it: an update just after the last mail
// is in this one, one just before it is counted as older, and the mail
// says since when in the wiki's time.
func TestTheMorningsMailIsSinceTheLastInTheWikisZone(t *testing.T) {
	t.Parallel()
	for name, hours := range map[string]int{"ahead": 5, "behind": -5} {
		t.Run(name, func(t *testing.T) {
			wk, _, morning := digestWiki(t)
			_, server := morning.Zone()
			s := *wk.Current.Load()
			s.Zone = time.FixedZone("", server+hours*3600)
			wk.Current.Store(&s)
			last := time.Unix(morning.Unix(), 0) // as the state file's is read
			for title, at := range map[string]time.Time{"Before it": last.Add(-10 * time.Minute), "After it": last.Add(10 * time.Minute)} {
				newsSet(t, &wk.Clock, func() time.Time { return at.In(s.Zone) })
				task := digestTaskBy(t, wk, "alice", map[string]string{"title": title, "list": "team", "assignee": "bob"})
				if _, err := wk.AddComment(access.AsUser("bob"), task.ID, "Seen", "Comment"); err != nil {
					t.Fatal(err)
				}
			}
			now := last.Add(24 * time.Hour).In(s.Zone)
			newsSet(t, &wk.Clock, func() time.Time { return now })
			d := wk.digestFor("alice", last, now)
			if len(d.Updates) != 1 || d.Updates[0].Title != "After it" || d.OlderUpdates != 1 {
				t.Errorf("updates %+v and %d older, want the one after the last mail and 1 older", d.Updates, d.OlderUpdates)
			}
			want := " since " + last.In(s.Zone).Format("Jan 2, 15:04") + ":\n"
			if _, body := d.mail(&s); !strings.Contains(body, want) {
				t.Errorf("the mail lacks %q:\n%s", want, body)
			}
		})
	}
}

// What is due in the morning's mail is of My tasks alone: of the shared
// list's tasks due today or before, all of which alice sees, the one assigned
// to her; not bob's, nor the one no one has (its list's, not hers), which is
// in it, said to be unassigned, once she shows the list's in My tasks.
func TestTheMorningsMailIsDueOfMyTasksAlone(t *testing.T) {
	t.Parallel()
	wk, _, morning := digestWiki(t)
	day, before := tasksyntax.IsoDay(morning), tasksyntax.IsoDay(morning.AddDate(0, 0, -1))
	for _, c := range [][3]string{{"Hers", "alice", day}, {"Bob's", "bob", day}, {"No one's", "", day}, {"No one's, late", "", before}} {
		digestTaskBy(t, wk, "alice", map[string]string{"title": c[0], "list": "team", "assignee": c[1], "due_date": c[2]})
	}
	due := func() (says []string) {
		d := wk.digestFor("alice", morning.Add(-time.Hour), morning)
		for _, task := range slices.Concat(d.DueToday, d.Overdue) {
			says = append(says, task.Title+": "+task.Says)
		}
		slices.Sort(says)
		return says
	}
	if got := due(); !slices.Equal(got, []string{"Hers: "}) {
		t.Errorf("due in alice's mail: %q", got)
	}
	if err := wk.SetMineUnassignedOp(access.AsUser("alice"), "team", "1"); err != nil {
		t.Fatal(err)
	}
	if got := due(); !slices.Equal(got, []string{"Hers: ", "No one's, late: due " + before + ", unassigned", "No one's: unassigned"}) {
		t.Errorf("due in alice's mail with the unassigned: %q", got)
	}
}

// The morning's mail names the pages that mention its reader since the
// last one, above the watched pages, and a mention alone sends it: to a
// viewer too, whom a page can name. A mention read, or from before the
// last mail, sends nothing by itself.
func TestTheMorningsMailHasTheMentions(t *testing.T) {
	t.Parallel()
	wk, smtp, morning := digestWiki(t)
	newsMailOn(t, wk, "vera", "digest")
	newsCommitText(t, wk, "bob", "main/roadmap.md", "# P\n\nAsk @alice and @vera.\n", "Save roadmap")
	for _, name := range []string{"alice", "vera"} {
		if m := wk.WatchesOf(name).Mentions["main/roadmap"]; m.By != "bob" || m.At == 0 {
			t.Fatalf("%s isn't told of the mention: %+v", name, wk.WatchesOf(name).Mentions)
		}
	}
	since := morning.Add(-24 * time.Hour)
	d := wk.digestFor("alice", since, morning.Add(time.Minute))
	if len(d.Mentions) != 1 || !d.worthSending() {
		t.Fatalf("alice's mail: %+v", d)
	}
	subject, body := d.mail(wk.Settings())
	for _, want := range []string{"MENTIONS\n\n  Roadmap\n  bob mentioned you\n  https://wiki.example.org/page/main/roadmap#:~:text=%40alice\n",
		"All of them: https://wiki.example.org/updates\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("the mail lacks %q:\n%s", want, body)
		}
	}
	if subject != "Zonewiki: 1 mention" {
		t.Errorf("subject %q", subject)
	}
	if v := wk.digestFor("vera", since, morning.Add(time.Minute)); len(v.Mentions) != 1 || !v.worthSending() {
		t.Errorf("a viewer's mail has no mention: %+v", v)
	}
	// From before the last mail: counted, and no mail of its own.
	if d := wk.digestFor("alice", morning.Add(time.Hour), morning.Add(2*time.Hour)); d.worthSending() || d.OlderMentions != 1 {
		t.Errorf("a mention from before sends a mail, or isn't counted: %+v", d)
	}
	// Read: gone.
	wk.readMention("alice", "main/roadmap")
	if d := wk.digestFor("alice", since, morning.Add(time.Minute)); d.worthSending() || d.OlderMentions != 0 {
		t.Errorf("a mention read is in the mail: %+v", d)
	}
	_ = smtp
}

// What a row of Updates says of a mention and of who changed a page.
func TestWhatARowOfUpdatesSays(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ text, want string }{
		{"# Plan\n\n- Ask @bob about the **budget** for [[roadmap|next year]].\n", "Ask @bob about the budget for next year."},
		{"`@bob` in code\n\n> and @Bob here\n", "and @Bob here"},
		{"Mail bob@example.org, or @bobby.\n", ""},
	} {
		if got := mentionSaid(c.text, "bob"); got != c.want {
			t.Errorf("mentionSaid(%q) = %q, want %q", c.text, got, c.want)
		}
	}
	long := mentionSaid(strings.Repeat("word ", 100)+"then @bob at last "+strings.Repeat("more ", 100), "bob")
	if n := len([]rune(long)); n > mentionSaidMost+2 || !strings.Contains(long, "@bob") || !strings.HasPrefix(long, "…") || !strings.HasSuffix(long, "…") {
		t.Errorf("a long line is cut around the name: %d runes, %q", n, long)
	}
	for want, names := range map[string][]string{"": nil, "bob": {"bob"}, "bob and carol": {"bob", "carol"},
		"bob, carol and dan": {"bob", "carol", "dan"}, "bob, carol and 2 others": {"bob", "carol", "dan", "eve"}} {
		if got := joinNames(names); got != want {
			t.Errorf("joinNames(%v) = %q, want %q", names, got, want)
		}
	}
}

// A page someone told you of (Tell…, tell.go) is in the morning's mail
// with the mentions: who wants you to see it, and the line they wrote.
func TestTheMorningsMailHasThePagesYouWereToldOf(t *testing.T) {
	t.Parallel()
	wk, _, morning := digestWiki(t)
	newsCommitText(t, wk, "bob", "main/roadmap.md", "# P\n\nQ1 and Q2.\n", "Save roadmap")
	if told, _, err := wk.TellPage(access.AsUser("bob"), "main/roadmap", []string{"alice"}, nil, "Look at  Q1\nfirst"); err != nil || len(told) != 1 {
		t.Fatalf("told %v: %v", told, err)
	}
	d := wk.digestFor("alice", morning.Add(-24*time.Hour), morning.Add(time.Minute))
	if len(d.Mentions) != 1 || !d.worthSending() {
		t.Fatalf("alice's mail: %+v", d)
	}
	_, body := d.mail(wk.Settings())
	if want := "MENTIONS\n\n  Roadmap\n  bob wants you to see this\n  “Look at Q1 first”\n  https://wiki.example.org/page/main/roadmap\n"; !strings.Contains(body, want) {
		t.Errorf("the mail lacks %q:\n%s", want, body)
	}
}

// The subject counts what is new, one or many, and leaves out what is
// only overdue or from before.
func TestDigestSubjectCounts(t *testing.T) {
	t.Parallel()
	d := digest{Updates: make([]digestTask, 2), Pages: make([]digestPage, 1), DueToday: make([]digestTask, 3),
		Overdue: make([]digestTask, 4), OlderUpdates: 5, OlderMentions: 6, since: time.Unix(100, 0),
		Guides: []GuideRow{{Pages: []ShownWatched{{At: time.Unix(101, 0)}, {At: time.Unix(100, 0)}}}, {Space: "dev", Pages: []ShownWatched{{At: time.Unix(102, 0)}}}}}
	if got, want := d.subject(), "Zonewiki: 2 updates, 2 guides changed, 1 watched page changed, 3 tasks due today"; got != want {
		t.Errorf("subject %q, want %q", got, want)
	}
	d = digest{Mentions: make([]ShownMention, 2), DueToday: make([]digestTask, 1)}
	if got, want := d.subject(), "Zonewiki: 2 mentions, 1 task due today"; got != want {
		t.Errorf("subject %q, want %q", got, want)
	}
}
