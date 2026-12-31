// What a user has seen of the tasks' news (Updates in docs/spec/tasks.md):
// kept beside the tasks, in Zonewiki's folder, not in them.

package tasks

import (
	"cmp"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/tasklogic"
)

// lookAfter: how a look names the history entry it came after: a few
// characters that another entry of the task doesn't have. They are kept on
// disk (Look.After), so what is hashed stays in this form, or no look kept
// before finds its entry.
func lookAfter(taskID string, e HistoryEntry) string {
	return sha1Hex(strings.Join([]string{"h", taskID, e.At, e.Event, e.From, e.To, e.By}, "\x00"))[:12]
}

// sha1Hex: the SHA-1 of s, in hex.
func sha1Hex(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// seenKept: how many tasks a user's file names before those known to have
// no news anymore are taken out (withoutNews); it may stay over that.
const seenKept = 300

// Look: when a user looked at a task, the last entry its history had, and
// the last comment it had (its id; tasklogic.NoComment when it had none): a
// comment's time is to the
// minute too, and one written after a look within its minute is news.
// Open to the doors as a type they are handed.
//
//zone:door
type Look struct {
	At      string `json:"at"`
	After   string `json:"after,omitempty"`
	Comment string `json:"comment,omitempty"`
	// Before: the look this one took the place of (an empty one: there
	// was none), without its own Before: what Mark unread puts back
	// (unseeTask). nil: nothing to put back.
	Before *Look `json:"before,omitempty"`
}

// SeenDir: the folder of the users' files of tasks seen (SeenPath);
// exported for content's tests (namehistory_test.go) until T1.
func (tk *Tasks) SeenDir() string { return tk.StatePath("seen") }

// SeenPath: user's file of tasks seen, "" for a name that is no file's;
// other packages' tests reach the file by it rather than spell out its
// place.
func (tk *Tasks) SeenPath(user string) string {
	if user == "" || user != filepath.Base(user) || strings.HasPrefix(user, ".") {
		return ""
	}
	return filepath.Join(tk.SeenDir(), user+".json")
}

// loadSeen reads every user's file, once for a wiki's folder (seenStore
// locked). A file that can't be read is no looks until the user's next one,
// which reads it again (setLook); a folder that can't be listed is said in
// the log.
func (tk *Tasks) loadSeen() {
	dir := tk.SeenDir()
	if tk.seenStore.by != nil && tk.seenStore.dir == dir {
		return
	}
	tk.seenStore.dir, tk.seenStore.by, tk.seenStore.version = dir, map[string]map[string]Look{}, map[string]int64{}
	tk.seenStore.byTask = map[string]map[string]Look{}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		oplog.Logf("tasks: what the users have seen can't be listed; each one's is read again when they next look at a task: %v", err)
	}
	for _, e := range entries {
		user, isJSON := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !isJSON {
			continue
		}
		_ = tk.readSeen(user, filepath.Join(dir, e.Name())) // setLook's to say
	}
}

// readSeen takes user's file at path into seenStore (locked): none where it
// isn't there or holds no looks (a write a crash cut off). An error where it
// can't be read: what is in it isn't known, and nothing is taken.
func (tk *Tasks) readSeen(user, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var seen map[string]Look
	if json.Unmarshal(raw, &seen) != nil || seen == nil {
		return nil
	}
	tk.seenStore.by[user] = seen
	for id, at := range seen {
		tk.noteSeen(id, user, at)
	}
	return nil
}

// noteSeen: user looked at the task id at that time, in byTask (seenStore
// locked).
func (tk *Tasks) noteSeen(id, user string, at Look) {
	if tk.seenStore.byTask[id] == nil {
		tk.seenStore.byTask[id] = map[string]Look{}
	}
	tk.seenStore.byTask[id][user] = at
}

// seenOf: who looked at the task id and when (a copy), nil when no one did.
func (tk *Tasks) seenOf(id string) map[string]Look {
	tk.seenStore.Lock()
	defer tk.seenStore.Unlock()
	tk.loadSeen()
	return maps.Clone(tk.seenStore.byTask[id])
}

// seenVersion: a number that is another one after user looked at a task
// (what their counts are kept by: KeptCountsFor).
func (tk *Tasks) seenVersion(user string) int64 {
	tk.seenStore.Lock()
	defer tk.seenStore.Unlock()
	tk.loadSeen()
	return tk.seenStore.version[user]
}

// MarkSeen: user looked at the task t now. Their file is written; no task
// is. The look they had before is kept in the new one (Look.Before). One
// that can't be kept is only logged: it is noted in passing, as they open
// the task or follow it, and the news they saw stays news.
func (tk *Tasks) MarkSeen(user string, t *access.Task) {
	at := Look{At: tk.Now().Format("2006-01-02T15:04")}
	if n := len(t.History); n > 0 {
		at.After = lookAfter(t.ID, t.History[n-1])
	}
	at.Comment = tasklogic.NoComment
	if n := len(t.Comments); n > 0 && t.Comments[n-1].ID != "" {
		at.Comment = t.Comments[n-1].ID
	}
	tk.setLook(user, t.ID, func(had Look, _ bool) (Look, bool) {
		had.Before = nil
		at.Before = &had
		return at, true
	})
}

// unseeTask: user's last look at the task id is taken back (Mark unread
// and Undo on Updates): the look they had before it is theirs again, or
// none, so the task has the news it had. Nothing for a look that took no
// other's place (one put back already). errUnreadNotKept where it couldn't
// be kept: it was asked for.
func (tk *Tasks) unseeTask(user, id string) error {
	if !tk.setLook(user, id, func(had Look, ok bool) (Look, bool) {
		if !ok || had.Before == nil {
			return had, ok
		}
		return *had.Before, had.Before.At != ""
	}) {
		return errUnreadNotKept
	}
	return nil
}

// setLook changes user's look at the task id: change is given the look
// they have (ok: they have one) and answers the one they have from now on
// (keep false: none). A copy of their looks is changed and written, and
// only then taken into memory. Where none of theirs were loaded the file is
// read first, and one that can't be read is left as it is, the look not
// kept: kept false, as where it can't be written (both logged, once a cause).
func (tk *Tasks) setLook(user, id string, change func(had Look, ok bool) (at Look, keep bool)) (kept bool) {
	path := tk.SeenPath(user)
	if path == "" {
		return false
	}
	tk.seenWrite.Lock()
	defer tk.seenWrite.Unlock()
	tk.seenStore.Lock()
	tk.loadSeen()
	if tk.seenStore.by[user] == nil {
		if err := tk.readSeen(user, path); err != nil {
			tk.seenStore.Unlock()
			tk.seenStore.said.Failed(user, "read", fmt.Sprintf("tasks: what %s has seen can't be read, and isn't written over: %v", user, err))
			return false
		}
		tk.seenStore.said.Answered(user, "read")
		tk.seenStore.version[user]++ // looks just read count, whether or not the change is kept
	}
	looks := maps.Clone(tk.seenStore.by[user])
	tk.seenStore.Unlock() // seenWrite keeps them as they are meanwhile
	if looks == nil {
		looks = map[string]Look{}
	}
	had, ok := looks[id]
	if at, keep := change(had, ok); keep {
		looks[id] = at
	} else {
		delete(looks, id)
	}
	if len(looks) > seenKept {
		old := tk.withoutNews(user, looks) // reads the tasks: not under seenStore's lock
		maps.DeleteFunc(looks, func(id string, _ Look) bool { return old[id] })
	}
	text, err := json.MarshalIndent(looks, "", "  ")
	if err == nil {
		err = atomicfile.WriteOwnerOnly(path, string(text)+"\n")
	}
	if err != nil {
		// The cause alone: err names a temporary file, another each time.
		tk.seenStore.said.Failed(user, "write", fmt.Sprintf("tasks: what %s has seen could not be written to %s: %v", user, path, atomicfile.WithoutPath(err)))
		return false
	}
	tk.seenStore.said.Answered(user, "write")
	tk.seenStore.Lock()
	defer tk.seenStore.Unlock()
	for id := range tk.seenStore.by[user] {
		delete(tk.seenStore.byTask[id], user)
	}
	for id, at := range looks {
		tk.noteSeen(id, user, at)
	}
	tk.seenStore.by[user] = looks
	tk.seenStore.version[user]++
	return true
}

// DropSeenFile: user's file of tasks seen deleted, and their looks in memory
// with it: a removed user's, whose home is deleted for good. That nobody
// living has the name is the caller's to know. None there is none; a link in
// its place goes, never what it leads to. An error: it may be there still,
// after a crash of the host too.
func (tk *Tasks) DropSeenFile(user string) error {
	path := tk.SeenPath(user)
	if path == "" {
		return fmt.Errorf("%q has no file of tasks seen: that is no user's name", user)
	}
	tk.seenWrite.Lock() // no look being written puts the file back
	defer tk.seenWrite.Unlock()
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the file of tasks %s has seen can't be deleted: %w", user, err)
	}
	tk.seenStore.Lock()
	tk.loadSeen()
	for id := range tk.seenStore.by[user] {
		delete(tk.seenStore.byTask[id], user)
	}
	delete(tk.seenStore.by, user)
	tk.seenStore.version[user]++ // never one that counts were kept by
	tk.seenStore.Unlock()
	if err := atomicfile.SyncDirs(tk.Cfg.Data, path); err != nil {
		return fmt.Errorf("the users' files of tasks seen can't be synced: %w", err)
	}
	return nil
}

// withoutNews: the tasks of looks that are known to have no news for user
// any more: those they see that closed over two months ago (news of a closed
// task is told for this month and the last: Store.RecentClosed), and those
// gone for good. A look at one of them is taken out of their file once it
// names more than seenKept tasks. One that can't be seen now (its space
// closed, its list made private) or read isn't among them, whose news would
// all be new again once it can be: a task is gone only where a strict read
// of every space's files, a closed one's too, finds none of its id
// (TakenLocked: under the task files' lock, as every look is kept; asked
// only for the ids the records have nowhere).
func (tk *Tasks) withoutNews(user string, looks map[string]Look) map[string]bool {
	ids := map[string]bool{}
	for id := range looks {
		ids[id] = true
	}
	seen, gone := tk.TasksOfIDs(access.AsUser(user), ids)
	if len(gone) > 0 {
		taken, unread := tk.TaskFiles.TakenLocked(slices.Collect(maps.Keys(gone)))
		maps.DeleteFunc(gone, func(id string, _ bool) bool { return unread != nil || taken[id] })
	}
	since := tk.Now().AddDate(0, -2, 0).Format(time.DateOnly)
	for id, t := range seen {
		if !t.IsOpen() && t.ClosedAt < since {
			gone[id] = true
		}
	}
	return gone
}

// historyWithSeen: the task's history with who looked at it (seenStore), as
// "seen" entries where their time puts them: what the news' rule reads
// (newsOver) and what the API answers, for a task's History ("Seen · anna").
// A "seen" entry in the task's file (written there by hand or by an import)
// is none.
//
//zone:complex 17
func (tk *Tasks) historyWithSeen(t *access.Task) []HistoryEntry {
	if t.Private() {
		return t.History
	}
	seen := tk.seenOf(t.ID)
	isSeen := func(e HistoryEntry) bool { return e.Event == "seen" }
	if len(seen) == 0 && !slices.ContainsFunc(t.History, isSeen) {
		return t.History
	}
	out := make([]HistoryEntry, 0, len(t.History)+len(seen))
	for _, e := range t.History {
		if !isSeen(e) {
			out = append(out, e)
		}
	}
	users := make([]string, 0, len(seen))
	for user := range seen {
		users = append(users, user)
	}
	sort.Slice(users, func(i, j int) bool {
		return cmp.Or(cmp.Compare(seen[users[i]].At, seen[users[j]].At), cmp.Compare(users[i], users[j])) < 0
	})
	for _, user := range users {
		// To: the last comment the look saw, which the news' rule reads.
		at, e := seen[user], HistoryEntry{At: seen[user].At, Event: "seen", By: user, To: seen[user].Comment}
		// Right after the entry that was the last when they looked, when the
		// history still has it; else where its time puts it.
		i := -1
		if at.After != "" {
			for j := len(out) - 1; j >= 0; j-- {
				if out[j].Event != "seen" && out[j].At <= at.At && lookAfter(t.ID, out[j]) == at.After {
					i = j + 1
					break
				}
			}
		}
		if i < 0 {
			out = tasklogic.InsertByTime(out, e)
			continue
		}
		// After the looks of others that are there already.
		for i < len(out) && out[i].Event == "seen" && out[i].At <= at.At {
			i++
		}
		out = slices.Insert(out, i, e)
	}
	return out
}

// sentHistory: a history a client sent for a task (an undo sends the old
// one back whole), as it is kept: without the looks, which are not the
// task's (HistoryWithSeen added them to what the client was answered), but
// with the "seen" entries its file had.
func sentHistory(sent, had []HistoryEntry) []HistoryEntry {
	out := slices.DeleteFunc(sent, func(e HistoryEntry) bool { return e.Event == "seen" })
	for _, e := range had {
		if e.Event == "seen" {
			out = tasklogic.InsertByTime(out, e)
		}
	}
	return tasklogic.CapHistory(out)
}
