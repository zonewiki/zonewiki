// Telling a user that a task was given to them (Assigning tasks in
// docs/spec/users.md): a mail, at once, when someone else assigns them a
// task. The task writes call tellAssigned after a write went through
// (through Hooks.TaskWritten), with who had each task before. No mail without
// an SMTP server (mail.go), to a user without an address, or to one who
// didn't turn that mail on (Mails; Settings, Notifications). In the app
// such a task is marked on its card and counted on the Tasks links
// (NewsFor), from the task alone.

package news

import (
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	taskspkg "zonewiki/internal/tasks"
)

// Mails: user gets the mails of kind: the deployment sends mail, they have
// a confirmed address, the kind is one of theirs to have (MailChoices) and
// they turned it on.
func (nw *News) Mails(s *people.Settings, user, kind string) bool {
	u := s.Users[user]
	if !nw.Cfg.Mail.On() || u == nil || u.Email == "" {
		return false
	}
	return slices.Contains(s.MailChoices(user), kind) && slices.Contains(nw.WatchesOf(user).Mail, kind)
}

// SetMails turns on the kinds of mail in on for user, of those they can
// have, and the others off.
// ok false: their file can't be read, and nothing is changed.
func (nw *News) SetMails(s *people.Settings, user string, on []string) (ok bool) {
	var kinds []string
	for _, k := range s.MailChoices(user) { // in one order, whatever was sent
		if slices.Contains(on, k) {
			kinds = append(kinds, k)
		}
	}
	return nw.changeMails(user, func([]string) []string { return kinds })
}

// SetMail turns one kind of mail on or off for user and leaves the others of
// those they can have as they are kept. known false: it is none of them, and
// nothing is changed; ok as SetMails'.
func (nw *News) SetMail(s *people.Settings, user, kind string, on bool) (ok, known bool) {
	choices := s.MailChoices(user)
	if !slices.Contains(choices, kind) {
		return false, false
	}
	return nw.changeMails(user, func(had []string) (kinds []string) {
		for _, k := range choices {
			if k == kind && on || k != kind && slices.Contains(had, k) {
				kinds = append(kinds, k)
			}
		}
		return kinds
	}), true
}

// changeMails writes the kinds of mail user has on, change's of those they
// had, to their watch file, beside the wiki, and makes no commit. Who wants
// the morning's mail may have changed, and with it when Zonewiki asks to be
// started (.zone/wake).
func (nw *News) changeMails(user string, change func(had []string) []string) (ok bool) {
	if !nw.ChangeWatches(user, func(w *shared.Watched) bool {
		kinds := change(w.Mail)
		if slices.Equal(w.Mail, kinds) {
			return false
		}
		w.Mail = kinds
		return true
	}) {
		return false
	}
	nw.WriteWake(nw.Now())
	return true
}

// MailFooter: a mail's last line: why Zonewiki sent it (why: "when someone
// gives you a task") and where its reader turns it off.
// Open to spaces for the mail of an ask to join.
//
//zone:door spaces
func MailFooter(s *people.Settings, why string) string {
	where := "open Settings, then Notifications"
	if s.BaseURL != "" {
		where = "open " + s.BaseURL + "/notifications"
	}
	return "\n" + store.AppName + " sends this mail " + why + ". To turn it off, " + where + ".\n"
}

// taskPath: a mail's link to t, by its name in the browser (<id>@<space>), as
// its reader may see another task of the id. It tells them no space they don't
// know: a mail about a task goes only to who sees it.
func taskPath(t *access.Task) string {
	return "/tasks?task=" + url.QueryEscape(place.TaskRefText(t.ID, t.Owner))
}

// taskMail: a mail about one task, sent in the background (a task write
// doesn't wait for a mail server); a failure is logged.
func (nw *News) taskMail(s *people.Settings, name, subject, intro string, t *access.Task, text, kindLine string) {
	var b strings.Builder
	b.WriteString(intro + "\n\n  " + store.OneLine(t.Title) + "\n")
	if s.BaseURL != "" {
		b.WriteString("  " + s.BaseURL + taskPath(t) + "\n")
	}
	if text = strings.TrimSpace(text); text != "" {
		b.WriteString("\n" + mdtext.RunePrefix(text, 2000) + "\n")
	}
	b.WriteString(MailFooter(s, kindLine))
	to, body := s.Users[name].Email, b.String()
	go func() {
		if err := nw.SendMail(nw.Cfg.Mail, to, subject, body); err != nil {
			oplog.Logf("mail to %s about a task: %v", name, err)
		}
	}()
}

// taskWritten: the task layer's hook (Hooks.TaskWritten, through start's
// taskWritten), of the writes one user made in one commit: who was given a
// task is told of all of them at once (tellAssigned), then who each one's
// text names (tellMentioned); a comment is told as one (tellComment), an
// edited one only to who it names now.
func (nw *News) taskWritten(writes ...taskspkg.TaskWrite) {
	nw.tellAssigned(writes...)
	for _, w := range writes {
		if w.Commented && !w.Edited {
			nw.tellComment(w.By, w.Task, w.Comment, w.Named)
		} else {
			nw.tellMentioned(w.By, w.Task, w.Named, w.Comment)
		}
	}
}

// tellMentioned mails the users a comment or a description of by's named
// with @name (logMentions), those who turned that mail on.
func (nw *News) tellMentioned(by string, t *access.Task, named []string, text ...string) {
	s := nw.Settings()
	if by == "" || !nw.Cfg.Mail.On() {
		return
	}
	for _, name := range named {
		if name != by && nw.Mails(s, name, "mentioned") && nw.CanSeeTask(access.AsUser(name), t) {
			nw.taskMail(s, name, by+" mentioned you: "+store.OneLine(t.Title), by+" mentioned you on "+store.AppName+", in this task:", t,
				strings.Join(text, ""), "when someone mentions you")
		}
	}
}

// tellComment mails a comment by on a shared task to who has it, who made
// it and who follows it (not to its author, nor to one the comment names: they get the
// mention's mail), those who turned that mail on; and the mention's mail to
// who it names.
func (nw *News) tellComment(by string, t *access.Task, text string, named []string) {
	s := nw.Settings()
	if by == "" || !nw.Cfg.Mail.On() || t.Private() {
		return
	}
	nw.tellMentioned(by, t, named, text)
	var told []string
	of := nw.TaskAsTold(t)
	for _, name := range slices.Concat([]string{of.Assignee, of.CreatedBy}, of.Followers, nw.ListFollowers(t)) {
		// (Who made it or has it may be none of its list's members by now: a
		// list narrowed since. They don't see the task, so no mail tells them.)
		if name == "" || name == by || slices.Contains(named, name) || slices.Contains(told, name) || !nw.Mails(s, name, "comments") ||
			!nw.CanSeeTask(access.AsUser(name), t) {
			continue
		}
		told = append(told, name)
		nw.taskMail(s, name, by+" commented: "+store.OneLine(t.Title), by+" commented on this task on "+store.AppName+":", t, text,
			"when someone comments on a task you have, gave or follow")
	}
}

// givenTo: whom the write w gave its open, shared task, "" for no one: not who
// had it before, asked of this write alone, as two copies of one task, in two
// spaces, have one id; nor who takes it oneself; nor for a comment.
func givenTo(w taskspkg.TaskWrite) string {
	t := w.Task
	if w.Commented || t.Assignee == w.By || t.Assignee == w.Before[t.ID] || !t.IsOpen() || t.Private() {
		return ""
	}
	return t.Assignee
}

// tellAssigned mails each user the open tasks that writes, one user's in one
// commit, gave them: one mail a user, sent in the background, since a task
// write doesn't wait for a mail server; a failure is logged. Nothing for
// one who doesn't see the task, nor for one given by no one (By "").
func (nw *News) tellAssigned(writes ...taskspkg.TaskWrite) {
	s := nw.Settings()
	if len(writes) == 0 || writes[0].By == "" || !nw.Cfg.Mail.On() {
		return
	}
	by := writes[0].By
	given := map[string][]*access.Task{}
	for _, w := range writes {
		if to := givenTo(w); to != "" && nw.CanSeeTask(access.AsUser(to), w.Task) {
			given[to] = append(given[to], w.Task)
		}
	}
	names := make([]string, 0, len(given))
	for name := range given {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !nw.Mails(s, name, "assigned") {
			continue
		}
		to, subject, body := s.Users[name].Email, "", assignedMail(s, by, given[name])
		if n := len(given[name]); n == 1 {
			subject = by + " gave you a task: " + store.OneLine(given[name][0].Title)
		} else {
			subject = fmt.Sprintf("%s gave you %d tasks", by, n)
		}
		go func() {
			if err := nw.SendMail(nw.Cfg.Mail, to, subject, body); err != nil {
				oplog.Logf("mail to %s about assigned tasks: %v", name, err)
			}
		}()
	}
}

// assignedMail: the text of the mail about tasks by gave a user: each
// task's title and, where Zonewiki knows its own address (base-url), its link.
func assignedMail(s *people.Settings, by string, tasks []*access.Task) string {
	var b strings.Builder
	if len(tasks) == 1 {
		fmt.Fprintf(&b, "%s assigned this task to you on %s:\n", by, store.AppName)
	} else {
		fmt.Fprintf(&b, "%s assigned these tasks to you on %s:\n", by, store.AppName)
	}
	for _, t := range tasks {
		b.WriteString("\n  " + store.OneLine(t.Title) + "\n")
		if s.BaseURL != "" {
			b.WriteString("  " + s.BaseURL + taskPath(t) + "\n")
		}
	}
	if s.BaseURL != "" {
		b.WriteString("\nAll your tasks: " + s.BaseURL + tasklogic.MineHref + "\n")
	}
	b.WriteString(MailFooter(s, "when someone gives you a task"))
	return b.String()
}
