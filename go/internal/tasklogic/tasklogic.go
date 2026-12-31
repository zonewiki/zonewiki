// Package tasklogic is the wiki's pure task logic below it: what a reader
// is told of a task (its news), backlinks, history and comment caps, counts.
// It reads no file and asks no wiki; the wiki hands it the tasks and
// histories (tasks.go: a request's fields, order, recurrence, undo).
package tasklogic

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// GeneralNameIn: the name of the list general of the place owner among
// lists: one whose name looks like general (tasksyntax.ListLike), as
// EnsureGeneralLocked finds it, else general, which it makes.
func GeneralNameIn(owner taskmodel.Owner, lists map[string]tasksyntax.ListInfo) string {
	if l, ok := tasksyntax.ListLike(tasksyntax.GeneralListName, owner, lists); ok {
		return l.Name
	}
	return tasksyntax.GeneralListName
}

// GivenToOthers: how many of the open shared tasks user made someone else
// has: what they gave away, and are waiting for. My tasks links to them
// (GivenHref): they are not the user's to do, so they are not in it.
func GivenToOthers(user asker.Asker, open []*taskmodel.Task) int {
	n := 0
	for _, t := range open {
		if !t.Private() && t.Assignee != "" && t.Assignee != user.Name && t.CreatedBy == user.Name {
			n++
		}
	}
	return n
}

// GivenHref: the view of what the user gave to others: All tasks, of the
// tasks from them that are not theirs to do, a section per person.
const GivenHref = "/tasks?view=open&group=person&from=me&assignee=-me,-none"

// MineHref: My tasks, where the Tasks links go.
const MineHref = "/tasks?list=mine"

// UpdatesHref: where Updates is.
const UpdatesHref = "/updates"

// News: what someone else did on a task that user has to do with and
// hasn't seen: its kind, who did it and when ("" kind: nothing), and a
// comment's text.
type News struct{ Kind, By, At, Text string }

// The kinds of news: a task given to the user (its card says "new"), a
// comment, a mention of them, the task closed or reopened, its due date or
// its description changed, for who made it that it was given to someone
// else or that someone took it, and for who follows its list that someone
// added it.
const (
	newsGiven     = "given"
	NewsComment   = "comment"
	newsMention   = "mention"
	newsClosed    = "closed"
	newsReopened  = "reopened"
	newsHandedOn  = "handed"
	newsDue       = "due"
	newsDescribed = "described"
	newsStart     = "start"
	newsAdded     = "added"
	newsTaken     = "taken"
)

// CardNews: a task's news as its card says it, sent with the task to the one
// it is for (tasks.APITask): the latest (Headline), all of it in words
// (NewsText), and the latest comment among it, its author and its text on
// one line, cut. Ago, how long ago the latest was, is said by who has the
// clock (tasks.APITask).
type CardNews struct {
	Kind      string `json:"kind"`
	By        string `json:"by"`
	At        string `json:"at"`
	Ago       string `json:"ago"`
	Said      string `json:"said"`
	CommentBy string `json:"comment_by,omitempty"`
	Comment   string `json:"comment,omitempty"`
}

// cardCommentMax: the most of a comment a card says, in characters.
const cardCommentMax = 400

// CardOf: all as a card says it; nil for no news.
func CardOf(all []News) *CardNews {
	if len(all) == 0 {
		return nil
	}
	n := Headline(all)
	card := &CardNews{Kind: n.Kind, By: n.By, At: n.At, Said: NewsText(all, "you", " · ")}
	for _, c := range slices.Backward(all) {
		if text := strings.Join(strings.Fields(c.Text), " "); text != "" {
			card.CommentBy, card.Comment = c.By, mdtext.RunePrefix(text, cardCommentMax)
			break
		}
	}
	return card
}

// NewsIn: NewsFor over a history that has the looks in it, as the API
// answers it (and the shared cases write it), for a user who follows the
// task's list since the minute since ("" not).
func NewsIn(t *taskmodel.Task, history []taskmodel.HistoryEntry, user asker.Asker, since string) News {
	all := NewsAllIn(t, history, user, since)
	if len(all) == 0 {
		return News{}
	}
	return Headline(all)
}

// lesserNews: a change of the task's dates or description, which comes
// with giving it and doesn't take the place of "given" (headline).
func lesserNews(kind string) bool {
	return kind == newsDue || kind == newsDescribed || kind == newsStart
}

// headline: the news of all, the latest, except that a due date or a
// description changed after the task was given to the user leaves it given:
// its card still says "new".
func Headline(all []News) News {
	i := len(all) - 1
	for i >= 0 && lesserNews(all[i].Kind) {
		i--
	}
	if i >= 0 && all[i].Kind == newsGiven {
		return all[i]
	}
	return all[len(all)-1]
}

// NewsText: what all says, in words: "bob commented twice, anna closed it"
// (go/testdata/news_cases.json). What one person did several times
// in a row is said once with how often; a comment that mentions the user is
// the mention alone (both are logged, in one minute). you: how the user is
// called; sep: what stands between two things.
func NewsText(all []News, you, sep string) string {
	words := map[string]string{newsGiven: "gave it to YOU", NewsComment: "commented", newsMention: "mentioned YOU",
		newsClosed: "closed it", newsReopened: "reopened it", newsHandedOn: "gave it to someone else",
		newsDue: "changed the due date", newsDescribed: "changed the description", newsAdded: "added it",
		newsStart: "moved the start", newsTaken: "took it"}
	type said struct {
		kind, by string
		n        int
	}
	var out []said
	for _, n := range all {
		if n.Kind == NewsComment && slices.ContainsFunc(all, func(m News) bool { return m.Kind == newsMention && m.By == n.By && m.At == n.At }) {
			continue
		}
		if l := len(out) - 1; l >= 0 && out[l].kind == n.Kind && out[l].by == n.By {
			out[l].n++
		} else {
			out = append(out, said{n.Kind, n.By, 1})
		}
	}
	parts := make([]string, len(out))
	for i, s := range out {
		parts[i] = s.by + " " + strings.Replace(words[s.kind], "YOU", you, 1)
		switch {
		case s.n == 2:
			parts[i] += " twice"
		case s.n > 2:
			parts[i] += " " + strconv.Itoa(s.n) + " times"
		}
	}
	return strings.Join(parts, sep)
}

// NewsAllIn: NewsAll over a history that has the looks in it, for a user
// who follows the task's list since the minute since ("" not, or they
// unfollowed the task): they are told what who follows the task is told,
// and that someone else added it, of what came from then on.
func NewsAllIn(t *taskmodel.Task, history []taskmodel.HistoryEntry, user asker.Asker, since string) []News {
	return NewsAllAs(t, history, user, since, t.Assignee == user.Name, t.CreatedBy == user.Name || slices.Contains(t.Followers, user.Name))
}

// NewsAllAs: NewsAllIn for a user who has the task (has) and made or
// follows it (made) as they are told of it (toldRoles), whatever names
// the task holds.
func NewsAllAs(t *taskmodel.Task, history []taskmodel.HistoryEntry, user asker.Asker, since string, has, made bool) []News {
	r := newsReaderOf(t, history, user, since)
	r.has, r.made = has, made
	all := r.withoutListedParts(withoutGivenParts(r.ofHistory(history)))
	if r.has || r.made || r.since != "" {
		all = append(all, r.ofComments()...)
	}
	// By the minute; within one, the history's before the comments, each in
	// its order, so the last is the news.
	slices.SortStableFunc(all, func(a, b News) int { return strings.Compare(a.At, b.At) })
	return all
}

// minuteOf: a history entry's or comment's time, to the minute.
func minuteOf(at string) string { return mdtext.RunePrefix(at, 16) }

// newsReader: what NewsAllIn reads a task's news for one user by: who
// they are to the task, and what they last did on it.
type newsReader struct {
	t            *taskmodel.Task
	user         string
	has          bool   // the task is assigned to them
	made         bool   // they made it or follow it
	since        string // they follow its list since this minute; "" not
	mine         int    // their last entry in the history that isPlacing isn't, -1 none
	myAct        string // its minute
	sawIt        bool   // it is their look at the task ("seen")
	sawComment   string // the last comment that look saw (taskseen.go)
	lastAssigned int    // the history's last "assigned" entry, -1 none
	lastListed   int    // its last "listed" entry: the way into the list the task is in; -1 none
	repeated     int    // its last "repeat" entry: what is before it was the occurrence's before; -1 none
	myComment    int    // their last comment, -1 none
	said         string // its minute
}

// newsReaderOf: user as a reader of the task t, with its history (the
// looks in it) and since, and what they last did on it; who they are to
// it (has, made) NewsAllAs sets.
func newsReaderOf(t *taskmodel.Task, history []taskmodel.HistoryEntry, user asker.Asker, since string) newsReader {
	r := newsReader{t: t, user: user.Name, since: since, mine: -1, myComment: -1,
		lastAssigned: lastEvent(history, "assigned"), lastListed: lastEvent(history, "listed"), repeated: lastEvent(history, "repeat")}
	for i, e := range history {
		if e.By == user.Name && !isPlacing(e) {
			r.mine, r.myAct, r.sawIt, r.sawComment = i, minuteOf(e.At), e.Event == "seen", ""
			if r.sawIt {
				r.sawComment = e.To
			}
		}
	}
	for i, c := range t.Comments {
		if c.By == user.Name {
			r.myComment, r.said = i, minuteOf(c.At)
		}
	}
	return r
}

// isPlacing: e says only where the task was put, alone or with its whole list:
// who did it needn't have read the task, nor changed it.
func isPlacing(e taskmodel.HistoryEntry) bool { return e.Event == "moved" || e.Event == "listed" }

// beforePlacings: h without the entries at its end that say where the task
// was put: those isPlacing is, and "shared", with the "assigned" right after
// it that gave it to who shared it.
func beforePlacings(h []taskmodel.HistoryEntry) []taskmodel.HistoryEntry {
	for len(h) > 0 {
		last := h[len(h)-1]
		given := last.Event == "assigned" && last.From == "" && last.To == last.By && len(h) > 1 && h[len(h)-2].Event == "shared"
		if !given && !isPlacing(last) && last.Event != "shared" {
			break
		}
		h = h[:len(h)-1]
	}
	return h
}

// told: what happened at is told to who made it or follows it, to this
// user, who has it, made it, follows it, or follows its list since then.
func (r newsReader) told(at string) bool { return r.has || r.made || r.since != "" && at >= r.since }

// added: the history's entry i, a "created" or a "listed" of the minute at, is
// how the task came into the list it is in, since the user follows that: the
// last "listed", as one before it was into another list, else "created". Not
// a "listed" that a series' occurrence has from the one before it, nor one of
// a task closed already, which comes along with its list's.
func (r newsReader) added(i int, at string) bool {
	return r.since != "" && at >= r.since &&
		(r.lastListed < 0 || i == r.lastListed && i > r.repeated && (r.t.IsOpen() || at < minuteOf(r.t.ClosedAt)))
}

// givenOn: the news that by gave a task to someone else (to), or took it.
func givenOn(to, by string) string {
	if to == strings.ToLower(by) {
		return newsTaken
	}
	return newsHandedOn
}

// ofHistory: the news in the history after the user's last entry, by
// someone else and after the user's last comment, the oldest first.
//
//zone:complex 36
func (r newsReader) ofHistory(history []taskmodel.HistoryEntry) []News {
	t, user, has, made, since := r.t, r.user, r.has, r.made, r.since
	var all []News
	take := func(kind, by, at string) { all = append(all, News{Kind: kind, By: by, At: at}) }
	for i := r.mine + 1; i < len(history); i++ {
		e := history[i]
		at := minuteOf(e.At)
		if e.By == "" || e.By == user || r.said != "" && at <= r.said {
			continue
		}
		to := strings.ToLower(e.To)
		switch e.Event {
		case "assigned":
			if has && to == user && i == r.lastAssigned && t.IsOpen() {
				take(newsGiven, e.By, at)
			} else if (made || since != "" && at >= since) && to != "" && to != user {
				take(givenOn(to, e.By), e.By, at)
			}
		case "created", "listed":
			if e.Event == "created" && has && r.lastAssigned < 0 && t.IsOpen() {
				take(newsGiven, e.By, at)
			} else if r.added(i, at) {
				take(newsAdded, e.By, at)
			}
		case "done", "wontdo":
			if r.told(at) && !t.IsOpen() {
				take(newsClosed, e.By, at)
			}
		case "reopened":
			if r.told(at) && t.IsOpen() {
				take(newsReopened, e.By, at)
			}
		case "mentioned":
			if to == user {
				take(newsMention, e.By, at)
			}
		case "due":
			if r.told(at) {
				take(newsDue, e.By, at)
			}
		case "described":
			if r.told(at) {
				take(newsDescribed, e.By, at)
			}
		case "start":
			// When someone else plans a task they have (their Today moves),
			// not for who made it or follows it: a start is the assignee's
			// planning.
			if has {
				take(newsStart, e.By, at)
			}
		}
	}
	return all
}

// withoutGivenParts: all but a date or description that came with giving
// the task to the user (by the same person, in the same minute), which is
// part of the task given.
func withoutGivenParts(all []News) []News {
	given := map[News]bool{}
	for _, n := range all {
		if n.Kind == newsGiven {
			given[News{By: n.By, At: n.At}] = true
		}
	}
	return slices.DeleteFunc(all, func(n News) bool {
		return lesserNews(n.Kind) && given[News{By: n.By, At: n.At}]
	})
}

// withoutListedParts: all, but of a task filed into the list and given to the
// user in one go (by the same person, in the same minute) only that it was
// given, and of one its filer took in one go only that it was added, as a new
// task's "created" says both; who made or follows the task is told who has it.
func (r newsReader) withoutListedParts(all []News) []News {
	if r.lastListed < 0 {
		return all
	}
	with := func(n News, kind string) bool { return slices.Contains(all, News{Kind: kind, By: n.By, At: n.At}) }
	var out []News
	for _, n := range all {
		if n.Kind == newsAdded && with(n, newsGiven) || n.Kind == newsTaken && !r.made && with(n, newsAdded) {
			continue
		}
		out = append(out, n)
	}
	return out
}

// ofComments: the comments that are news to the user, the oldest first:
// someone else's, told to them, after their own last one and after their
// last entry in the history (within its minute, unless that was a look).
// When the look named the last comment it saw, and the task still has it
// (or had none then), what comes after it is news, whatever the minute.
func (r newsReader) ofComments() []News {
	var all []News
	comments := r.t.Comments
	from, after := r.myComment+1, r.sawComment == NoComment
	if i := slices.IndexFunc(comments, func(c taskmodel.Comment) bool { return c.ID != "" && c.ID == r.sawComment }); i >= 0 {
		from, after = max(from, i+1), true
	}
	for _, c := range comments[from:] {
		if at := minuteOf(c.At); c.By != "" && c.By != r.user && r.told(at) && (after || r.myAct == "" || at > r.myAct || at == r.myAct && !r.sawIt) {
			all = append(all, News{Kind: NewsComment, By: c.By, At: at, Text: c.Text})
		}
	}
	return all
}

// MentionRE: @name in a text: a user's name after a space, a bracket or the
// text's start (not the @ of a mail address).
var MentionRE = regexp.MustCompile(`(?:^|[\s(\[{>,;:])@([a-z0-9][a-z0-9-]*)`)

// UUID4 is a random (version 4) UUID, in its usual 36-character form.
func UUID4() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// UUID4RE: an id as UUID4 makes them.
var UUID4RE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// DaysBetween: the whole days from a to b, two midnights, rounded to the
// nearest day, so a day that a clock change made 23 or 25 hours long is one.
func DaysBetween(a, b time.Time) int {
	return int(math.Round(b.Sub(a).Hours() / 24))
}

// A task's history: what happened and when, newest last, capped. Undo
// sends the old history back with the old fields, so an undone change
// leaves no trace.
var historyEvents = map[string]bool{"created": true, "start": true, "due": true, "done": true,
	"reopened": true, "wontdo": true, "skipped": true, "repeat": true, "private": true, "shared": true, "assigned": true, "seen": true, "mentioned": true, "described": true, "moved": true, "listed": true}

const historyLimit = 30

// CapHistory: h with at most historyLimit entries beside those a task is
// read by for good: who made it ("created"), who has it (the last
// "assigned"), who shared it (the last "shared") and who put it into its
// list (the last "listed"); and the "listed" before that one, which was the
// last entry of all where a write moved the task on: by it the later of two
// copies is told (taskfiles, goesOn). The oldest of the rest go, the ways into
// lists it left first, so a task moved about loses nothing else for it: a
// task's dates moved forty times still says who made it, and its news is
// still right (NewsFor).
func CapHistory(h []taskmodel.HistoryEntry) []taskmodel.HistoryEntry {
	kept := map[int]bool{slices.IndexFunc(h, func(e taskmodel.HistoryEntry) bool { return e.Event == "created" }): true}
	for _, event := range []string{"assigned", "shared", "listed"} {
		kept[lastEvent(h, event)] = true
	}
	if i := lastEvent(h, "listed"); i > 0 {
		kept[lastEvent(h[:i], "listed")] = true
	}
	delete(kept, -1)
	over := len(h) - len(kept) - historyLimit
	if over <= 0 {
		return h
	}
	var left, rest []int // the ways into lists it left, and the others
	for i, e := range h {
		switch {
		case kept[i]:
		case e.Event == "listed":
			left = append(left, i)
		default:
			rest = append(rest, i)
		}
	}
	gone := append(left, rest...)[:over]
	out := make([]taskmodel.HistoryEntry, 0, len(h)-over)
	for i, e := range h {
		if !slices.Contains(gone, i) {
			out = append(out, e)
		}
	}
	return out
}

// lastEvent: where the last entry of event is in the history h, -1 for none.
func lastEvent(h []taskmodel.HistoryEntry, event string) int {
	for i, e := range slices.Backward(h) {
		if e.Event == event {
			return i
		}
	}
	return -1
}

// CleanHistory validates a history list from a request or snapshot.
func CleanHistory(raw json.RawMessage) []taskmodel.HistoryEntry {
	out := []taskmodel.HistoryEntry{}
	for _, e := range jsonobj.List(raw) {
		at, isStr := jsonobj.As[string](e["at"])
		event, isStrEvent := jsonobj.As[string](e["event"])
		if !isStr || !isStrEvent || !historyEvents[event] {
			continue
		}
		by, _ := jsonobj.As[string](e["by"])
		entry := taskmodel.HistoryEntry{At: mdtext.RunePrefix(at, 16), Event: event, By: byUser(by)}
		if taskmodel.DatedEvents[event] {
			if s, ok := jsonobj.As[string](e["from"]); ok && tasksyntax.IsoDateRE.MatchString(s) {
				entry.From = s
			}
			if s, ok := jsonobj.As[string](e["to"]); ok && tasksyntax.IsoDateRE.MatchString(s) {
				entry.To = s
			}
		}
		if taskmodel.NamedEvents[event] {
			from, _ := jsonobj.As[string](e["from"])
			to, _ := jsonobj.As[string](e["to"])
			entry.From, entry.To = byUser(from), byUser(to)
		}
		out = append(out, entry)
	}
	return CapHistory(out)
}

// A task's comments: markdown, a line or several, oldest first, {id, at, by, text}
// (by: who wrote it), as many as are written; undo of other changes leaves
// them alone. commentMax: the most characters a comment is written with
// (CommentText); one already in a file may be longer. COMMENT_MAX in
// public/tasks-core.js is the browser's.
const commentMax = 2000

// NewCommentID: a new comment's id, eight hex digits of a UUID4.
func NewCommentID() string { return strings.ReplaceAll(UUID4(), "-", "")[:8] }

// CleanComments validates a comment list from a request or snapshot.
func CleanComments(raw json.RawMessage) []taskmodel.Comment {
	var cs []taskmodel.Comment
	for _, c := range jsonobj.List(raw) {
		text, _ := jsonobj.As[string](c["text"]) // none: dropped there too
		at, _ := jsonobj.As[string](c["at"])
		id, _ := jsonobj.As[string](c["id"])
		by, _ := jsonobj.As[string](c["by"])
		if !SnapshotRefRE.MatchString(id) {
			id = "" // a new one (CleanCommentList)
		}
		cs = append(cs, taskmodel.Comment{ID: id, At: at, By: byUser(by), Text: text})
	}
	return CleanCommentList(cs)
}

// NamedComments: cs as the API tells them, each with an id. One that has none
// in its file (written by hand) goes by one made from its time and text as they
// are there, the same at each reading; two alike go by one.
func NamedComments(cs []taskmodel.Comment) []taskmodel.Comment {
	out := slices.Clone(cs)
	for i, c := range out {
		if c.ID == "" {
			sum := sha256.Sum256([]byte(strconv.Quote(c.At) + strconv.Quote(c.Text)))
			out[i].ID = hex.EncodeToString(sum[:8])
		}
	}
	return out
}

// CleanCommentList: comments with text, each with an id of its own, the
// time to the minute ("" for one written by hand without), the text
// stripped and never cut: these are there already, or come back. One without
// an id keeps the one it went by (NamedComments). An id several go by names
// none of them any more, a stored one neither: a page that has it may mean
// another of them.
func CleanCommentList(cs []taskmodel.Comment) []taskmodel.Comment {
	out := []taskmodel.Comment{}
	named := slices.DeleteFunc(NamedComments(cs), func(c taskmodel.Comment) bool { return strings.TrimSpace(c.Text) == "" })
	times := map[string]int{}
	for _, c := range named {
		times[c.ID]++
	}
	for _, c := range named {
		if times[c.ID] > 1 {
			c.ID = NewCommentID()
		}
		out = append(out, taskmodel.Comment{ID: c.ID, At: mdtext.RunePrefix(c.At, 16), By: c.By,
			Text: strings.TrimSpace(c.Text)})
	}
	return out
}

// UntouchedSpawn: the occurrence task spawned is still as the spawn made it
// (where it was put, its history with it: spawnLeftAlone; its title, notes,
// tags, importance, comments and repetition are task's, and no one follows it
// who doesn't follow task); only such a spawn may go when task is reopened.
// was: task as the write read it, before its own move.
func UntouchedSpawn(spawn, task, was *taskmodel.Task) bool {
	if spawn.Keep || !spawnLeftAlone(spawn, was) {
		return false
	}
	if spawn.Title != task.Title || spawn.Description != task.Description || !slices.Equal(spawn.Tags, task.Tags) ||
		spawn.Importance != task.Importance || !sameRepetition(spawn.Recurrence, task.Recurrence) {
		return false
	}
	for _, name := range spawn.Followers {
		if !slices.Contains(task.Followers, name) {
			return false
		}
	}
	for _, c := range spawn.Comments {
		if !slices.Contains(task.Comments, c) {
			return false
		}
	}
	return true
}

// spawnLeftAlone: spawn is on the day its "repeat" says (a file edited by hand
// or before its import logs no change), and its history ends with that, but for
// moves and a sharing that were was's too, as with their list, and left both in
// one list.
// In another list than was's it is taken as moved by itself, unless it is a
// shared one and was's history says that was went: a move between private
// lists is in no history, so which of the two somebody moved can't be told.
func spawnLeftAlone(spawn, was *taskmodel.Task) bool {
	h := spawn.History
	if spawn.Owner == was.Owner && spawn.List == was.List {
		if made := beforePlacings(h); len(lacking(h[len(made):], was.History)) == 0 {
			h = made
		}
	} else if spawn.Owner.Personal() || !placedSinceClosed(was) {
		return false
	}
	if len(h) == 0 || h[len(h)-1].Event != "repeat" {
		return false
	}
	day := h[len(h)-1].To
	return day == "" || day == cmp.Or(spawn.DueDate, spawn.StartDate)
}

// placedSinceClosed: t's history says that it was put into another list or
// space (isPlacing) since its last closing.
func placedSinceClosed(t *taskmodel.Task) bool {
	for _, e := range slices.Backward(t.History) {
		if isPlacing(e) {
			return true
		}
		if isClosing(e) || e.Event == "repeat" {
			return false
		}
	}
	return false
}

// sameRepetition: a and b repeat alike. Not their day of month and lead,
// which a spawn sets by itself.
func sameRepetition(a, b *taskmodel.Recurrence) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Type == b.Type && a.Interval == b.Interval && a.From == b.From
}

// RenamedTags: tags with old (lowercase) as name, first spelling kept if the
// task has both; changed: they differ from tags.
func RenamedTags(tags []string, old, name string) (out []string, changed bool) {
	out = slices.Clone(tags)
	for i, t := range out {
		if strings.ToLower(t) == old {
			out[i] = name
		}
	}
	out = taskmodel.CleanTags(out)
	return out, !slices.Equal(out, tags)
}

// FindTaskBacklinks: those of the open tasks (a user's: Content.OpenTasksFor)
// whose title or notes link to the page slug (a wikilink, or a markdown
// link to /page/<slug>), each link resolved from its task's text (from:
// place.FromOwner of its owner): a wikilink names the page where any of
// its candidates is slug (place.LinkCandidates: where both pages are
// there, both list it), a markdown link where place.ResolveHref says so.
// A wikilink embed says is an embed in a task's text ([[task:<id>]]: the
// pages' Kinds.IsEmbed, inline) names no page.
func FindTaskBacklinks(open []*taskmodel.Task, slug string, from func(*taskmodel.Task) place.From, embed func(link string) bool) []tasksyntax.TaskLink {
	var out []tasksyntax.TaskLink
	for _, t := range open {
		f := from(t)
		text := t.Title + "\n" + t.Description
		found, section, anchor := false, "", ""
		for _, m := range mdtext.WikilinkRE.FindAllStringSubmatch(text, -1) {
			l := mdtext.ParseWikilink(m[0])
			page, sec := strings.TrimSpace(l.Page), strings.TrimSpace(l.Section)
			if page != "" && !embed(m[0]) && slices.Contains(place.LinkCandidates(f, page), slug) {
				found = true
				if sec != "" && section == "" {
					section, anchor = sec, render.SectionAnchor(sec)
				}
			}
		}
		for _, m := range tasksyntax.MdLinkRE.FindAllStringSubmatch(text, -1) {
			page, frag, _ := strings.Cut(m[2], "#")
			if rel, _, ok := place.ResolveHref(f, "/page/"+page); ok && rel == slug {
				found = true
				if frag != "" && section == "" {
					section, anchor = strings.ReplaceAll(frag, "-", " "), render.HeadingID(frag)
				}
			}
		}
		if found {
			out = append(out, tasksyntax.TaskLink{ID: t.ID, Title: t.Title, List: t.List, Owner: t.Owner, Section: section, Anchor: anchor, Comments: len(t.Comments)})
		}
	}
	return out
}

// What a snapshot's ids and times may be (tasks' sanitizeSnapshot): a
// task's id as its files' folder takes it (place.TaskFolderRE, the one
// rule: a UUID as Zonewiki makes them, or a word of letters, digits, -
// and _ as a file written by hand may have it, never starting with - or
// _); an id that names no folder as a file written by hand may have it
// (SnapshotRefRE: a comment's, the task a spawn came from), a time as
// Timestamp() writes it, or its day alone.
var (
	SnapshotIDRE   = place.TaskFolderRE
	SnapshotRefRE  = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
	SnapshotTimeRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(T\d{2}:\d{2}(:\d{2})?)?$`)
)

// byUser: who a snapshot's history entry or comment says it is by, if that
// could be a user's name; else no one.
func byUser(by string) string {
	if place.UserNameRE.MatchString(by) {
		return by
	}
	return ""
}

// TaskCounts is what the Tasks module links show.
type TaskCounts struct {
	Count   int `json:"count"`   // overdue and due today together
	Overdue int `json:"overdue"` // due before today (TaskOverdue)
	Today   int `json:"today"`   // due today
	Focus   int `json:"focus"`   // in Focus: started, or due today or earlier (TaskFocus)
	// New: the tasks with news for the user (UpdatesFor). No Tasks link or
	// pill shows it: the news is the bell's, which counts it with the rest
	// (updatesCount). Such a task often has no date, and may not be the
	// user's to do, so it is in neither of the counts above.
	New   int    `json:"new,omitempty"`
	Title string `json:"title,omitempty"` // the counts in words, the links' tooltip
}

// UserCounts: a user's TaskCounts as the wiki keeps them (Content.KeptCountsFor),
// with what they were counted under: the tasks' stamp, the day and the
// settings; Counts by the view's key.
type UserCounts struct {
	Stamp, Day string
	Set        *people.Settings
	Counts     map[string]TaskCounts
}

// TaskFocus: the task is for today (the Today tab, the Tasks links' count):
// started, or due today or earlier. TaskOverdue: its due date has passed.
// The browser's rule is TasksCore.isFocus and isOverdue: both run through
// go/testdata/focus_cases.json.
func TaskFocus(t *taskmodel.Task, day string) bool {
	return t.StartDate != "" && t.StartDate <= day || t.DueDate != "" && t.DueDate <= day
}

// TaskOverdue: t was due before day (YYYY-MM-DD, the wiki's today). Due on
// day is not overdue yet, and a task without a due date never is.
func TaskOverdue(t *taskmodel.Task, day string) bool { return t.DueDate != "" && t.DueDate < day }

// NoComment: what a look names as the last comment of a task without one.
const NoComment = "-"
