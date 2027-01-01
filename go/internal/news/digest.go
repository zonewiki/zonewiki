// The morning's mail (The morning's mail in docs/spec/tasks.md): once a
// day, to who turned it on (Settings, Notifications), what is new for them
// since the last one (updates on their tasks, changes to the pages they
// watch) and what is due today. A morning with nothing of those sends
// nothing. It is a listing made of the same rules the app shows by
// (NewsFor, hasNews, MineFilter), asked for the user it goes to:
// nothing in it that they don't see.

package news

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// The morning: the mail goes out from digestFrom o'clock, the wiki's time
// (its timezone, zone), and no longer from digestUntil: a Zonewiki that starts in the
// afternoon doesn't send the morning's mail to someone who is at their
// desk by then.
const (
	digestFrom  = 7
	digestUntil = 12
)

// digestMost: how many tasks or pages a part of the mail names before it
// counts the rest.
const digestMost = 20

// digestSent: the last morning a user's mail was looked into (Day,
// YYYY-MM-DD: sent or not, once a day) and the moment up to which they
// were told what is new (At, unix seconds).
type digestSent struct {
	Day string `json:"day"`
	At  int64  `json:"at"`
}

// since: from when the mail at t tells what is new: up to where the last one
// told, for a first one the last 24 hours.
func (last digestSent) since(t time.Time) time.Time {
	if last.At == 0 {
		return t.Add(-24 * time.Hour)
	}
	return time.Unix(last.At, 0)
}

func (nw *News) digestPath() string { return nw.StatePath("digest.json") }

// loadDigests reads the file once for a wiki's folder (digestState locked);
// none there is a first start's, and so, logged, is one that reads but holds
// something else (a crash of the host leaves it empty or cut:
// atomicfile.Write doesn't sync) and won't mend by itself: the next mail
// writes it anew. An error where it is there but can't be read: who was told
// what isn't known, so nothing is taken (by stays nil) and the next look
// reads it again; logged once per cause.
func (nw *News) loadDigests() error {
	st := &nw.digestState
	if st.by != nil && st.dir == nw.Cfg.Data {
		return nil
	}
	path := nw.digestPath()
	st.dir, st.by = nw.Cfg.Data, nil
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		st.said.Failed(path, "", fmt.Sprintf("the morning's mail: %s can't be read, so nobody gets one until it can be, or is deleted: %v", path, err))
		return err
	}
	st.said.Answered(path, "")
	var by map[string]digestSent
	if err == nil && (json.Unmarshal(raw, &by) != nil || by == nil) {
		oplog.Logf("the morning's mail: %s doesn't hold who was sent one, so it is begun anew: the next mail tells of the last day", path)
		by = nil // what was taken of it before the error too
	}
	if by == nil {
		by = map[string]digestSent{}
	}
	st.by = by
	return nil
}

// StartDigests looks every minute whether the morning's mail is due, from
// the start on: a Zonewiki that is started for it (one asleep until its
// socket is asked) sends it then.
func (nw *News) StartDigests() {
	go func() {
		for {
			nw.sendDigests(nw.Now())
			nw.WriteWake(nw.Now())
			select {
			case <-time.After(time.Minute):
			case <-nw.digestKick:
			}
		}
	}()
}

// kickDigests: the morning mails' loop looks again now instead of within
// the minute (start's settingsTaken: who has an address, and the wiki's
// timezone, say when they are due); a kick already waiting is enough.
func (nw *News) kickDigests() {
	select {
	case nw.digestKick <- struct{}{}:
	default: // one waits already
	}
}

// kicked: whether a kick (kickDigests) waits for the loop, taking it.
// Tests' alone, which see a change of the settings kick the loop without
// running it: the kick is news's, and the hook that kicks it start's.
func (nw *News) kicked() bool {
	select {
	case <-nw.digestKick:
		return true
	default:
		return false
	}
}

// sendDigests sends the morning's mail of the day t is in to every user
// who turned it on and wasn't looked into today, when t is in the morning.
// A user is noted as looked into before their mail goes out: a mail is
// rather lost than sent twice; while the file that says who was can't be
// read, nobody is sent one, and it isn't written over. The round can last,
// each mail waiting for the mail server, so each user is asked of the
// settings in effect as their turn comes (digestMail): who was removed or
// disabled since it began gets none.
func (nw *News) sendDigests(t time.Time) {
	s := nw.Current.Load()
	if !nw.Cfg.Mail.On() || t.Hour() < digestFrom || t.Hour() >= digestUntil {
		return
	}
	nw.DigestsRunning.Store(true)
	looked := false
	defer func() {
		if looked && nw.DigestsSent != nil {
			// From here a Zonewiki nobody asked counts its minute (exitWhenIdle).
			nw.DigestsSent()
		}
		nw.DigestsRunning.Store(false)
	}()
	day := tasksyntax.IsoDay(t)
	names := make([]string, 0, len(s.Users))
	for name := range s.Users {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !nw.Mails(nw.Settings(), name, "digest") {
			continue
		}
		nw.digestState.Lock()
		if nw.loadDigests() != nil { // logged there
			nw.digestState.Unlock()
			return
		}
		last := nw.digestState.by[name]
		if last.Day == day {
			nw.digestState.Unlock()
			continue
		}
		nw.digestState.by[name] = digestSent{Day: day, At: t.Unix()}
		looked = true
		text, err := json.MarshalIndent(nw.digestState.by, "", "  ")
		if err == nil {
			err = atomicfile.WriteOwnerOnly(nw.digestPath(), string(text)+"\n")
		}
		nw.digestState.Unlock()
		if err != nil {
			// Not noted: the mail would go out again every minute.
			oplog.Logf("the morning's mail: %s could not be written, so no mail to %s: %v", nw.digestPath(), name, err)
			continue
		}
		to, subject, body := nw.digestMail(name, last.since(t), t)
		if to == "" {
			continue
		}
		if err := nw.SendMail(nw.Cfg.Mail, to, subject, body); err != nil {
			oplog.Logf("the morning's mail to %s: %v", name, err)
		}
	}
}

// digestMail: the morning's mail for the user name at t (digestFor) and the
// address it goes to, whole of one set of settings (UnderOneSet); to "" for
// none: nothing worth sending, or name no longer gets it (Mails: removed,
// disabled, without an address).
func (nw *News) digestMail(name string, since, t time.Time) (to, subject, body string) {
	nw.UnderOneSet(access.AsUser(name), func(s *people.Settings) {
		to, subject, body = "", "", ""
		if !nw.Mails(s, name, "digest") {
			return
		}
		if d := nw.digestFor(name, since, t); d.worthSending() {
			to = s.Users[name].Email
			subject, body = d.mail(s)
		}
	})
	return to, subject, body
}

// When to be started (.zone/wake; When to be started in
// docs/spec/deployment.md): a Zonewiki that sleeps while nobody asks sends
// the morning's mail only if something starts it in the morning. So it says
// when: one line, the next moment it has something to do by itself, in UTC
// (2026-11-26T06:00:00Z). That is the next digestFrom o'clock of the wiki
// while a user has the morning's mail turned on; today's, while one of
// them still waits for this morning's. With nobody who wants the mail there
// is no file. It means "from then on": whoever starts Zonewiki sets the pace.

func (nw *News) wakePath() string { return nw.StatePath("wake") }

// nextWake: the moment the file names at t, ok false for none.
func (nw *News) nextWake(s *people.Settings, t time.Time) (at time.Time, ok bool) {
	if !nw.Cfg.Mail.On() {
		return time.Time{}, false
	}
	t = t.In(nw.Zone())
	day := tasksyntax.IsoDay(t)
	wants, waits := false, false
	nw.digestState.Lock()
	_ = nw.loadDigests() // unread, each still waits: whoever starts Zonewiki has it look again
	for name := range s.Users {
		if nw.Mails(s, name, "digest") {
			wants = true
			waits = waits || nw.digestState.by[name].Day != day
		}
	}
	nw.digestState.Unlock()
	if !wants {
		return time.Time{}, false
	}
	morning := time.Date(t.Year(), t.Month(), t.Day(), digestFrom, 0, 0, 0, nw.Zone())
	if t.Hour() < digestFrom || (waits && t.Hour() < digestUntil) {
		return morning, true
	}
	return time.Date(t.Year(), t.Month(), t.Day()+1, digestFrom, 0, 0, 0, nw.Zone()), true
}

// WriteWake leaves .zone/wake as nextWake says at t: written when it
// changes, removed when nobody wants the mail.
func (nw *News) WriteWake(t time.Time) {
	line := ""
	if at, ok := nw.nextWake(nw.Current.Load(), t); ok {
		line = at.UTC().Format(time.RFC3339) + "\n"
	}
	nw.wakeWritten.Lock()
	defer nw.wakeWritten.Unlock()
	if nw.wakeWritten.known && nw.wakeWritten.dir == nw.Cfg.Data && nw.wakeWritten.line == line {
		return
	}
	var err error
	if line == "" {
		if err = os.Remove(nw.wakePath()); os.IsNotExist(err) {
			err = nil
		}
	} else {
		err = atomicfile.WriteOwnerOnly(nw.wakePath(), line)
	}
	if err != nil {
		oplog.Logf("when to be started: %s could not be written: %v", nw.wakePath(), err)
		return
	}
	nw.wakeWritten.dir, nw.wakeWritten.line, nw.wakeWritten.known = nw.Cfg.Data, line, true
}

// digest: what a morning's mail tells one user.
type digest struct {
	user  string
	since time.Time
	// Updates: the tasks with news that came since the last mail, the
	// latest first; OlderUpdates: how many more have news from before it,
	// still unread.
	Updates      []digestTask
	OlderUpdates int
	// Mentions: the pages that mention the user since the last mail and
	// that they haven't opened; OlderMentions: how many more from before it.
	Mentions      []ShownMention
	OlderMentions int
	// Guides: the guides whose last change the user hasn't seen, as Updates
	// has them (GuideShown), from before the last mail too; guidesUnread: the
	// lines of those that couldn't be read.
	Guides       []GuideRow
	guidesUnread []string
	// Pages: the watched pages changed since the last mail that have news;
	// OlderPages: how many more have news from before it.
	Pages      []digestPage
	OlderPages int
	// pagesUnread: the line that some of what they watch couldn't be read
	// (WatchUnread), "" where all could.
	pagesUnread string
	// tasksUnread: the line that some tasks the user sees couldn't be read
	// (tasksUnreadSaid), "" where all could, and for a viewer.
	tasksUnread string
	// DueToday and Overdue: of My tasks.
	DueToday, Overdue []digestTask
}

// tasksUnreadSaid: the line for tasks that couldn't be read
// (SeesUnreadTasks), as watchUnreadSaid is for pages: it names no space, list
// or task.
const tasksUnreadSaid = "Some tasks couldn't be read just now. What is new on them, or due, shows once they can be."

// digestTask: a task in the mail: its title, what is to say of it (what
// happened; since when it is overdue), and its link (taskPath).
type digestTask struct{ Path, Title, Says string }

// digestPage: a watched page in the mail, and who changed it last.
type digestPage struct{ Slug, By string }

// worthSending: something is new since the last mail, or due today. What
// is only overdue, or was told before and not read, sends no mail of its
// own: it would be the same mail every morning; nor do watched pages or
// tasks that couldn't be read, nor a guide, changed or not read.
func (d digest) worthSending() bool {
	return len(d.Updates)+len(d.Mentions)+len(d.Pages)+len(d.DueToday) > 0
}

// digestFor: the morning's mail for the user name at t, with what is new
// since since. Everything is asked as that user: the tasks they see, the
// pages they watch and see.
func (nw *News) digestFor(name string, since, t time.Time) digest {
	since = since.In(nw.Zone()) // as the tasks' news is stamped
	user := access.AsUser(name)
	d := digest{user: name, since: since}
	day, sinceMinute := tasksyntax.IsoDay(t), since.Format("2006-01-02T15:04")
	// A viewer's is of the pages they watch alone: nothing is given to
	// them, and they have no My tasks (MineFilter).
	tasks := nw.Current.Load().Assignable(name)
	open, openWhole := nw.TaskFiles.OpenWhole(user)
	// Updates: by when their latest news came, the latest first.
	type update struct {
		digestTask
		at string
	}
	var updates []update
	recent, recentWhole := nw.RecentUpdates(user)
	for _, task := range nw.UpdatesFor(user, open, recent) {
		if !tasks {
			break
		}
		all := nw.NewsAll(task, user)
		if len(all) == 0 {
			continue
		}
		if at := all[len(all)-1].At; at >= sinceMinute {
			updates = append(updates, update{digestTask{taskPath(task), store.OneLine(task.Title), tasklogic.NewsText(all, "you", " · ")}, at})
		} else {
			d.OlderUpdates++
		}
	}
	sort.SliceStable(updates, func(i, j int) bool { return updates[i].at > updates[j].at })
	for _, u := range updates {
		d.Updates = append(d.Updates, u.digestTask)
	}
	// Mentions on pages, the latest first.
	for _, m := range nw.MentionsFor(user) {
		if m.At.After(since) {
			d.Mentions = append(d.Mentions, m)
		} else {
			d.OlderMentions++
		}
	}
	d.Guides, d.guidesUnread = nw.GuideShown(&shared.Req{User: user})
	// Watched pages, A–Z, but the guides. What of them couldn't be read is asked before too: a
	// look that ends in between has it read, too late for this mail.
	d.pagesUnread = nw.WatchUnread(user)
	news := nw.WatchNewsFor(user, nil)
	for slug, c := range news {
		if nw.GuideTold(slug) {
			continue
		}
		if c.At <= since.Unix() {
			d.OlderPages++
			continue
		}
		d.Pages = append(d.Pages, digestPage{slug, nw.commitChangedBy(c, name)})
	}
	d.pagesUnread = cmp.Or(d.pagesUnread, nw.WatchUnread(user))
	sort.Slice(d.Pages, func(i, j int) bool { return d.Pages[i].Slug < d.Pages[j].Slug })
	if tasks {
		nw.addDue(&d, user, open, day)
		// As they were read above, a file mended since too; or as it is now.
		if !openWhole || !recentWhole || nw.SeesUnreadTasks(user) {
			d.tasksUnread = tasksUnreadSaid
		}
	}
	return d
}

// addDue puts into d what is due on day of user's My tasks, among the open
// tasks they see: the earliest first.
func (nw *News) addDue(d *digest, user access.Asker, open []*access.Task, day string) {
	mine := nw.MineFilter(user, nw.TaskLists(user))
	var due []*access.Task
	for _, task := range open {
		if task.DueDate != "" && task.DueDate <= day && mine(task) {
			due = append(due, task)
		}
	}
	slices.SortStableFunc(due, func(a, b *access.Task) int { return strings.Compare(a.DueDate, b.DueDate) })
	for _, task := range due {
		overdue := tasklogic.TaskOverdue(task, day)
		var says []string
		if overdue {
			says = append(says, "due "+task.DueDate)
		}
		if nw.NoOnes(task) { // of a list whose unassigned tasks they show in My tasks
			says = append(says, "unassigned")
		}
		it := digestTask{taskPath(task), store.OneLine(task.Title), strings.Join(says, ", ")}
		if overdue {
			d.Overdue = append(d.Overdue, it)
		} else {
			d.DueToday = append(d.DueToday, it)
		}
	}
}

// subject: the mail's subject, what is new counted ("Zonewiki: 2 updates,
// 1 mention"): what is only overdue or from before isn't, as it sends no
// mail of its own (worthSending).
func (d digest) subject() string {
	var parts []string
	count := func(n int, one, many string) {
		if n == 1 {
			parts = append(parts, "1 "+one)
		} else if n > 1 {
			parts = append(parts, store.Itoa(n)+" "+many)
		}
	}
	count(len(d.Updates), "update", "updates")
	count(len(d.Mentions), "mention", "mentions")
	guides := 0
	for _, row := range d.Guides {
		for _, g := range row.Pages {
			if g.At.After(d.since) {
				guides++
			}
		}
	}
	count(guides, "guide changed", "guides changed")
	count(len(d.Pages), "watched page changed", "watched pages changed")
	count(len(d.DueToday), "task due today", "tasks due today")
	return store.AppName + ": " + strings.Join(parts, ", ")
}

// mail: the mail's subject and text. Links only where Zonewiki knows its
// own address (base-url), as its other mails.
//
//zone:complex 26
func (d digest) mail(s *people.Settings) (subject, body string) {
	subject = d.subject()
	var b strings.Builder
	link := func(path string) {
		if s.BaseURL != "" {
			b.WriteString("  " + s.BaseURL + path + "\n")
		}
	}
	tasks := func(heading string, list []digestTask) {
		if len(list) == 0 {
			return
		}
		b.WriteString("\n" + heading + "\n")
		for i, t := range list {
			if i == digestMost {
				fmt.Fprintf(&b, "\n  and %d more\n", len(list)-i)
				break
			}
			b.WriteString("\n  " + t.Title + "\n")
			if t.Says != "" {
				b.WriteString("  " + t.Says + "\n")
			}
			link(t.Path)
		}
	}
	fmt.Fprintf(&b, "Good morning, %s. On %s since %s:\n", d.user, store.AppName, d.since.Format("Jan 2, 15:04"))
	d.updatesPart(&b, s.BaseURL, tasks)
	if len(d.Mentions) > 0 {
		b.WriteString("\nMENTIONS\n")
		for i, m := range d.Mentions {
			if i == digestMost {
				fmt.Fprintf(&b, "\n  and %d more\n", len(d.Mentions)-i)
				break
			}
			if m.Told {
				b.WriteString("\n  " + store.OneLine(m.Title) + "\n  " + m.By + " wants you to see this\n")
				if m.Note != "" {
					b.WriteString("  “" + m.Note + "”\n")
				}
			} else {
				b.WriteString("\n  " + store.OneLine(m.Title) + "\n  " + mentionedYou(m.By) + "\n")
			}
			link(m.Href)
		}
		if d.OlderMentions > 0 {
			fmt.Fprintf(&b, "\n  and %d %s from before, not read yet\n", d.OlderMentions, history.Plural(d.OlderMentions, "mention"))
		}
		if s.BaseURL != "" {
			b.WriteString("\n  All of them: " + s.BaseURL + tasklogic.UpdatesHref + "\n")
		}
	}
	d.guidePart(&b, link)
	d.pagesPart(&b, s.BaseURL, link)
	tasks("DUE TODAY", d.DueToday)
	tasks("OVERDUE", d.Overdue)
	if s.BaseURL != "" && len(d.DueToday)+len(d.Overdue) > 0 {
		b.WriteString("\n  Your tasks: " + s.BaseURL + tasklogic.MineHref + "\n")
	}
	if s.MayViewerDigest(d.user) {
		b.WriteString(MailFooter(s, "on a morning when pages you watch changed or a page mentions you"))
	} else {
		b.WriteString(MailFooter(s, "on a morning that has something new for you or due today"))
	}
	return subject, b.String()
}

// updatesPart writes the mail's part of the tasks' updates: the line that
// some tasks couldn't be read, which holds for what is due too, and the
// updates. base: Zonewiki's own address ("" not known); tasks writes a
// heading and its tasks, nothing without any.
func (d digest) updatesPart(b *strings.Builder, base string, tasks func(heading string, list []digestTask)) {
	heading := "UPDATES ON YOUR TASKS"
	if d.tasksUnread != "" {
		heading += "\n\n  " + d.tasksUnread
	}
	if len(d.Updates) == 0 {
		if d.tasksUnread != "" {
			b.WriteString("\n" + heading + "\n")
		}
		return
	}
	tasks(heading, d.Updates)
	if d.OlderUpdates > 0 {
		fmt.Fprintf(b, "\n  and %d %s from before, not read yet\n", d.OlderUpdates, history.Plural(d.OlderUpdates, "update"))
	}
	if base != "" {
		b.WriteString("\n  All of them: " + base + tasklogic.UpdatesHref + "\n")
	}
}

// pagesPart writes the mail's part of the watched pages: the line that some
// couldn't be read, and those that changed. base: Zonewiki's own address
// ("" not known); link writes a link to a path of it.
func (d digest) pagesPart(b *strings.Builder, base string, link func(path string)) {
	if len(d.Pages) == 0 && d.pagesUnread == "" {
		return
	}
	b.WriteString("\nPAGES YOU WATCH\n")
	if d.pagesUnread != "" {
		b.WriteString("\n  " + d.pagesUnread + "\n")
	}
	if len(d.Pages) == 0 {
		return
	}
	for i, p := range d.Pages {
		if i == digestMost {
			fmt.Fprintf(b, "\n  and %d more\n", len(d.Pages)-i)
			break
		}
		b.WriteString("\n  " + p.Slug)
		if p.By != "" {
			b.WriteString(", changed by " + p.By)
		}
		b.WriteString("\n")
		link(mdtext.PathURL("page", p.Slug))
	}
	if d.OlderPages > 0 {
		fmt.Fprintf(b, "\n  and %d %s changed before, not looked at yet\n", d.OlderPages, history.Plural(d.OlderPages, "page"))
	}
	if base != "" {
		b.WriteString("\n  What changed: " + base + WatchedHref + "\n")
	}
}
