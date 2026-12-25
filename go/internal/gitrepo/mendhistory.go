// A repository's history that a power cut broke, taken back to its newest
// whole commit: loose objects and the branch's file may be torn or lost.
//
// The rule over all others: only what Go itself has shown to be torn or
// missing leads to a change. A git's exit code or message, a file that
// can't be read and every case not thought of is "can't be told", and then
// the branch, the packs and the index stay as they were. Nothing is
// deleted: a torn object goes to .git/zonewiki-torn, the index to
// index.damaged. Each step reads the disk afresh, so the next run finishes
// one that was stopped.

package gitrepo

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/zlib"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
)

// SavedLanding: what the saved note (gitstore.SavedLine) says of a landing's
// commit.
type SavedLanding struct {
	At     int64  // unix seconds, before git was asked
	Head   string // the branch's id before it, Made's parent where Made is known; "": none, or not known
	Closed bool   // how it ended is known: the commit Made, or none ("")
	Made   string
	// Files: what git was asked to commit, all written before At: a path in
	// the repository -> its mtime (ns) and size; nil: not there.
	Files map[string]*[2]int64
}

// newest: the newest time of its files, but for those later than At's
// second, set by hand; zero: none.
func (l SavedLanding) newest() (newest time.Time) {
	for _, f := range l.Files {
		if f == nil { // removed
			continue
		}
		if at := time.Unix(0, f[0]); at.Unix() <= l.At && at.After(newest) {
			newest = at
		}
	}
	return newest
}

// HistoryState: what MendHistory found and did.
type HistoryState int

const (
	HistoryWhole    HistoryState = iota // nothing to do
	HistoryMended                       // the branch is as it was; torn objects it doesn't need set aside, or an index naming a lost one built anew
	HistoryForward                      // the branch, whole but its file an older one, put at the newer commit its log ends at
	HistoryBack                         // the branch taken back to its newest whole commit
	HistoryCantTell                     // not whole, or that can't be told: the branch, the packs and the index are as they were
)

const (
	tornFolder   = "zonewiki-torn" // in .git: the torn objects set aside
	landingTakes = 60              // seconds after a landing's line in which the branch's file is taken for its own
	lostSpan     = 10 * 60         // seconds between the commits a cut takes, at most
	wentBack     = "zonewiki: back to the newest whole commit"
)

// historyMend: one run of MendHistory. The branch's part is readBranch's.
type historyMend struct {
	Repo
	ctx      context.Context
	timeout  time.Duration
	landings []SavedLanding          // the oldest first; the last's Made also ownCommit's
	stop     func(step string) error // a test's stop after a step
	commits  map[string]commit       // the whole commits: the loose ones, and packed's
	begun    []string                // those without a parent that beside left out
	broken   []string                // those broken by themselves that beside left out
	leftBy   []string                // those the branch had gone back from, as its log says, that beside left out
	onNone   []string                // those left on no ref where the branch's log may have lost its end (onNoRef)
	sunk     []string                // the landings' and a person's lost ones under the commits given up (broughtIn)
	stale    []string                // the broken ones an earlier start gave up (givenUpBefore), which beside leaves out
	passed   string                  // the last landing's own by the note alone (passOver), which beside leaves out; "": none
	guess    string                  // the last landing's Made as the log or the branch's file shows it (ownCommit), not the note; "": none
	lines    []logLine               // the branch's log, as ownCommit read it
	steps    []backStep              // the way back's
	landed   bool                    // the way back started at a commit of the note's
	place    string                  // where the way by the branch's log leads (walk); "": it wasn't taken
	placeAt  int64                   // since when a commit beside place may be one the branch had
	ahead    int                     // how many landings the way has not yet passed (prior)
	byLog    bool                    // a step of the way was the log's, not the note's
	older    bool                    // the branch's file is from before the commit made by hand at which its log ends (byHand)
	anyAge   bool                    // a step was taken without a line that shows it: every whole commit beside counts
	unknown  bool                    // more may have been lost there than is known

	ref     string // refs/heads/…
	id      string // the branch's, "" where its file is torn
	torn    bool
	written time.Time // the branch's file; zero where only packed-refs has it
	loss    bool      // something is shown to be lost
	undone  bool      // something of the repair is left, as its words say
	forward bool      // the branch goes forward (goForward), not back
}

// commit: a commit's parents and its committer's time, 0 where it has none
// that can be read.
type commit struct {
	parents []string
	at      int64
}

// MendHistory takes the branch HEAD names back to its newest whole commit
// where a power cut broke its history, by the saved note's landings (the
// oldest first; none: only by the commits' own parents), a whole one forward
// where its file is an older one (goForward), and says what it
// did, or why it left it ("" where all is whole). done: nothing is left to
// look at again, as it is where the state can't be told, or where the index
// couldn't be built anew, the commit-graph removed, the branch synced or
// its log mended.
// Each git runs for timeout
// at most. For a start, before anything reads the history or writes there;
// no file of the working tree is changed.
func (r Repo) MendHistory(ctx context.Context, timeout time.Duration, landings []SavedLanding) (state HistoryState, done bool, said string) {
	return r.mendHistory(ctx, timeout, landings, func(string) error { return nil })
}

func (r Repo) mendHistory(ctx context.Context, timeout time.Duration, landings []SavedLanding, stop func(string) error) (state HistoryState, done bool, said string) {
	m := &historyMend{Repo: r, ctx: ctx, timeout: timeout, landings: landings, stop: stop}
	if m.check("--cache", "HEAD").Code != 0 {
		var err error
		if state, said, err = m.mend(); err != nil {
			return HistoryCantTell, false, m.cantTell(err)
		}
	}
	if state == HistoryWhole || state == HistoryMended {
		moved, ahead := m.goForward()
		if moved {
			state = HistoryForward
		}
		said = joined(said, ahead)
	}
	said = joined(said, m.offHeadsLog(said)) // before mendLogs takes lines out
	said = joined(said, m.mendLogs())
	return state, !m.undone, said
}

// joined: those of said that say something, as one.
func joined(said ...string) string {
	return strings.Join(slices.DeleteFunc(said, func(s string) bool { return s == "" }), "; ")
}

// cantTell: the log's words for err, and what helps.
func (m *historyMend) cantTell(err error) string {
	risk, move := "", ""
	if m.loss {
		risk = ": saves there may not be committed"
	}
	_, id := HeadID(m.path())
	if _, err := os.ReadFile(m.path(m.ref)); err == nil && id == "" { // git can't write over a torn one
		move = fmt.Sprintf("mv %s ELSEWHERE (out of .git), and then ", quoted(m.path(m.ref)))
	}
	return fmt.Sprintf("the history in %s isn't whole, or that can't be told, and was left as it is (%v)%s; torn objects, if any, are in %s; "+
		"to look, stop Zonewiki and any git there, then git -C %s fsck --no-reflogs (if git fsck stops at the index, first mv %s ELSEWHERE, out of .git); "+
		"where it shows that the newest commits are lost, this goes back to a whole one: %sgit -C %s update-ref %s COMMIT",
		m.Dir, err, risk, m.path(tornFolder), quoted(m.Dir), quoted(m.path("index")), move, quoted(m.Dir), quoted(cmp.Or(m.ref, "HEAD")))
}

// quoted: s as one word for a shell.
func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// path: a path in the repository's .git.
func (m *historyMend) path(names ...string) string {
	return filepath.Join(append([]string{m.Dir, ".git"}, names...)...)
}

// mend: MendHistory where the check isn't 0. An error: can't be told.
func (m *historyMend) mend() (HistoryState, string, error) {
	if err := m.mendable(); err != nil {
		return 0, "", err
	}
	torn, err := m.tornAside()
	if err != nil {
		return 0, "", err
	}
	if m.check("HEAD").Code == 0 || m.newBranch() {
		return m.mendIndexed(torn)
	}
	if err := m.readBranch(); err != nil {
		return 0, "", err
	}
	if err := m.ownCommit(); err != nil {
		return 0, "", err
	}
	to, given, err := m.wayBack()
	if err == nil {
		err = m.beside(to, given)
	}
	if err != nil {
		return 0, "", err
	}
	for _, id := range slices.Concat(m.sunk, m.stale) {
		if !slices.Contains(given, id) { // the branch may name it
			given = append(given, id)
		}
	}
	if err := m.stop("found"); err != nil {
		return 0, "", err
	}
	if m.check("HEAD").Code == 0 { // another git was at work, and is done
		return m.mendIndexed(torn)
	}
	said, err := m.goBack(to, given)
	if err != nil {
		return 0, "", err
	}
	return HistoryBack, said, nil
}

// mendIndexed: mend where HEAD is whole without torn: the index is built
// anew where it names an object that is lost, also one an earlier run set
// aside or whose commit it gave up. In its own bytes: git's check reads the
// linked worktrees' too. Any other fault of it is MendIndex's.
func (m *historyMend) mendIndexed(torn []string) (HistoryState, string, error) {
	state, said := HistoryWhole, []string(nil)
	if len(torn) > 0 {
		state = HistoryMended
		said = append(said, fmt.Sprintf("set %d torn objects of %s aside in %s: its last commit doesn't need them", len(torn), m.Dir, m.path(tornFolder)))
	}
	checked := m.check("--cache", "HEAD")
	lost, err := m.lost(checked)
	if err != nil {
		return 0, "", err
	}
	index := m.path("index")
	b, err := os.ReadFile(index)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, "", err
	}
	named := missingRe.MatchString(checked.Stdout + "\n" + checked.Stderr)
	died := checked.Code < 0 || checked.Code >= 128 // killed, or its own fatal error
	// One without its own checksum is damaged itself: MendIndex's.
	if checked.Code == TimedOut || died && !named && ownSum(b) > 0 {
		return 0, "", fmt.Errorf("the check of the index ended with code %d (%s)", checked.Code, cmp.Or(strings.TrimSpace(checked.Stderr), "it said nothing"))
	}
	if slices.ContainsFunc(lost, func(id string) bool { return holds(b, id) }) {
		state = HistoryMended
		said = append(said, m.indexAnew("naming a file whose text is lost", ""))
	}
	return state, strings.Join(said, "; "), nil
}

// ask: a git of the repair's own: nothing but the objects themselves
// answers it (no commit-graph, no index over the packs, no replaced ones).
func (m *historyMend) ask(args ...string) Result { return m.askOf("", args...) }

// askOf: ask with input to read.
func (m *historyMend) askOf(input string, args ...string) Result {
	return m.Run(m.ctx, Call{Timeout: m.timeout, Input: input, Env: []string{"LC_ALL=C", "GIT_NO_REPLACE_OBJECTS=1"}},
		append([]string{"-c", "core.commitGraph=false", "-c", "core.multiPackIndex=false"}, args...)...)
}

// check: git fsck of what heads reach (an id, HEAD, --cache the index) and
// of every loose object, a pack's only as far as they are there. Code 0 is
// whole; any other only says to look closer.
func (m *historyMend) check(heads ...string) Result {
	fsck := []string{"fsck", "--no-full", "--no-dangling", "--no-reflogs", "--no-progress"}
	res := m.ask(slices.Concat(fsck, []string{"--no-references"}, heads)...)
	if res.Code == 129 { // a git that doesn't know it, nor looks at the refs' files
		res = m.ask(slices.Concat(fsck, heads)...)
	}
	return res
}

// plainLayout: the branch HEAD names; an error unless the repository keeps
// all it has in its own .git, on a branch, in files Go reads: no other is
// mended after a power cut, so git syncs all of it there itself (env).
func (r Repo) plainLayout() (ref string, err error) {
	path := func(name string) string { return filepath.Join(r.Dir, ".git", name) }
	for _, dir := range []string{".", "objects", "objects/pack"} {
		if st, err := os.Lstat(path(dir)); err != nil || !st.IsDir() {
			return "", fmt.Errorf("%s is no folder of its own (%v)", path(dir), err)
		}
	}
	ref, _ = HeadID(path(""))
	if !strings.HasPrefix(ref, "refs/heads/") || !filepath.IsLocal(ref) {
		return "", errors.New("HEAD names no branch")
	}
	return ref, noneThere(path, "reftable", "objects/info/alternates", "info/grafts", "shallow")
}

// plain: whether the repository is of the plain layout; not where that
// can't be told.
func (r Repo) plain() bool {
	_, err := r.plainLayout()
	return err == nil
}

// noneThere: an error for a file of names that is there, or may be.
func noneThere(path func(name string) string, names ...string) error {
	for _, name := range names {
		if _, err := os.Lstat(path(name)); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("there is a %s, or that can't be told", path(name))
		}
	}
	return nil
}

// mendable: an error unless the repository is of the plain layout and no
// lock is there: a git may be writing. Sets ref.
func (m *historyMend) mendable() error {
	ref, err := m.plainLayout()
	if err != nil {
		return err
	}
	m.ref = ref
	return m.unlocked()
}

// unlocked: an error where a lock of git's is there: a git may be writing, or
// one was stopped.
func (m *historyMend) unlocked() error {
	return noneThere(func(name string) string { return m.path(name) }, "index.lock", "HEAD.lock", m.ref+".lock", "packed-refs.lock")
}

// loose: where the loose object id is.
func (m *historyMend) loose(id string) string { return m.path("objects", id[:2], id[2:]) }

// tornAside moves the loose objects whose bytes aren't their name's to
// .git/zonewiki-torn, and gives their ids: left in place, the same text
// saved again would be taken for them. Keeps what the whole commits say
// (commits). An error, and none moved, where a folder or file can't be read.
func (m *historyMend) tornAside() (torn []string, err error) {
	m.commits = map[string]commit{}
	err = filepath.WalkDir(m.path("objects"), func(file string, f fs.DirEntry, err error) error {
		if err = cmp.Or(err, m.ctx.Err()); err != nil {
			return err
		}
		id := filepath.Base(filepath.Dir(file)) + f.Name()
		if f.IsDir() || !fullIDRe.MatchString(id) { // a pack, git's temp file
			return nil
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		c, whole := readObject(id, b)
		if !whole {
			torn = append(torn, id)
		} else if c.at != 0 || len(c.parents) > 0 {
			m.commits[id] = c
		}
		return nil
	})
	if err != nil || len(torn) == 0 {
		return nil, err
	}
	if err := os.Mkdir(m.path(tornFolder), 0o777); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	for _, id := range torn {
		if _, err := renameFree(m.loose(id), m.path(tornFolder, id)); err != nil {
			return nil, err
		}
		if err := m.stop("moved"); err != nil {
			return nil, err
		}
	}
	return torn, m.stop("aside")
}

// readObject: whether b is the loose object id, and what a commit's header
// says.
func readObject(id string, b []byte) (c commit, whole bool) {
	z, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return c, false
	}
	h := hash.Hash(sha1.New())
	if len(id) == 2*sha256.Size {
		h = sha256.New()
	}
	text := bufio.NewReader(io.TeeReader(z, h))
	kind, err := text.ReadString(0)
	var body []byte
	if err == nil && strings.HasPrefix(kind, "commit ") {
		body, err = io.ReadAll(text)
	} else if err == nil {
		_, err = io.Copy(io.Discard, text)
	}
	if err != nil || hex.EncodeToString(h.Sum(nil)) != id {
		return c, false
	}
	return commitHeader(string(body)), true
}

var committerRe = regexp.MustCompile(`^committer .* (\d+) [+-]\d+$`)

// commitHeader: what a commit's text says in its header.
func commitHeader(text string) (c commit) {
	head, _, _ := strings.Cut(text, "\n\n")
	for line := range strings.SplitSeq(head, "\n") {
		if p, ok := strings.CutPrefix(line, "parent "); ok {
			c.parents = append(c.parents, p)
		} else if by := committerRe.FindStringSubmatch(line); by != nil {
			c.at, _ = strconv.ParseInt(by[1], 10, 64)
		}
	}
	return c
}

// missingRe: an object missing for what was checked, or for the index's cache-tree.
var missingRe = regexp.MustCompile(`(?m)^(?:missing \S+ |error: )([0-9a-f]+)(?:$|: invalid sha1 pointer in cache-tree)`)

// lost: those of ids, and of the ones a check calls missing, that are in no
// loose file and in no pack's index; an error where one of these can't be
// read or isn't whole.
func (m *historyMend) lost(checked Result, ids ...string) (lost []string, err error) {
	for _, missing := range missingRe.FindAllStringSubmatch(checked.Stdout+"\n"+checked.Stderr, -1) {
		if fullIDRe.MatchString(missing[1]) {
			ids = append(ids, missing[1])
		}
	}
	for _, id := range ids {
		if _, err := os.Lstat(m.loose(id)); errors.Is(err, fs.ErrNotExist) {
			lost = append(lost, id)
		} else if err != nil {
			return nil, err
		}
	}
	if len(lost) == 0 {
		return nil, nil
	}
	indexes, err := m.packIndexes()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(lost, func(id string) bool {
		return slices.ContainsFunc(slices.Collect(maps.Values(indexes)), func(index []byte) bool { return holds(index, id) })
	}), nil
}

// holds: whether an index names id. By chance too, across two ids: a lost
// object in no pack then isn't called lost.
func holds(index []byte, id string) bool {
	raw, err := hex.DecodeString(id)
	return err == nil && bytes.Contains(index, raw)
}

// repackIndexRe: the index of a pack a repack hasn't yet given its name, and
// that pack's then.
var repackIndexRe = regexp.MustCompile(`^\.tmp-\d+-(pack-[0-9a-f]+)\.idx$`)

// packIndexes: the bytes of each pack's index, by the pack's name; an error
// where one of them or its pack is gone, can't be read or isn't whole.
func (m *historyMend) packIndexes() (map[string][]byte, error) {
	files, err := os.ReadDir(m.packDir())
	if err != nil {
		return nil, err
	}
	indexes := map[string][]byte{}
	for _, f := range files {
		ext := filepath.Ext(f.Name())
		stem := strings.TrimSuffix(f.Name(), ext)
		switch {
		case ext == ".promisor":
			return nil, errors.New("a pack of a partial clone")
		case ext != ".pack" && ext != ".idx" || indexes[stem] != nil:
			continue
		}
		index, err := wholePackIndex(filepath.Join(m.packDir(), stem))
		if ext == ".pack" && strings.HasPrefix(stem, ".tmp-") && errors.Is(err, fs.ErrNotExist) {
			continue // a repack's that was cut off: it took nothing away yet
		}
		if to := repackIndexRe.FindStringSubmatch(f.Name()); to != nil && errors.Is(err, fs.ErrNotExist) {
			if _, err := os.Lstat(filepath.Join(m.packDir(), to[1]+".pack")); err == nil {
				continue // cut off between its renames: the pack has its name, and is looked at by that
			}
		}
		if err != nil {
			return nil, err
		}
		indexes[stem] = index
	}
	return indexes, nil
}

// wholePackIndex: the bytes of the index of the pack stem (its path without
// .pack), which ends in its own checksum and before it the one its pack
// ends in; else an error.
func wholePackIndex(stem string) ([]byte, error) {
	index, err := os.ReadFile(stem + ".idx")
	if err != nil {
		return nil, err
	}
	pack, err := os.Open(stem + ".pack")
	if err != nil {
		return nil, err
	}
	defer func() { _ = pack.Close() }() // read only
	end := make([]byte, ownSum(index))
	if _, err = pack.Seek(-int64(len(end)), io.SeekEnd); err == nil {
		_, err = io.ReadFull(pack, end)
	}
	if err != nil || len(end) == 0 || !bytes.HasSuffix(index[:len(index)-len(end)], end) {
		return nil, fmt.Errorf("the pack %s or its index isn't whole (%v)", stem, err)
	}
	return index, nil
}

// newBranch: whether the branch has no commit yet: no file, no log, and
// nothing in packed-refs, on a HEAD written since the last landing, or in
// its second (headSince): a space's first save may have been cut before it
// had a commit.
func (m *historyMend) newBranch() bool {
	for _, rel := range []string{m.ref, "logs/" + m.ref} {
		if _, err := os.Lstat(m.path(rel)); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
	}
	if _, err := os.ReadFile(m.path("packed-refs")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	_, id := HeadID(m.path())
	return id == "" && (len(m.landings) == 0 || m.headSince())
}

// switched: whether HEAD may name another branch than at the last landing,
// whose line doesn't say which: only a switch writes HEAD, no commit does.
// In the landing's own second, a HEAD older than a file of any landing of that
// second is from before it (the last may have only taken files away); not one
// whose time has no part of a second, as a copy's may. Only the unbroken run
// at the note's end counts: a clock set back brings a second twice.
func (m *historyMend) switched() bool {
	at := m.headWritten()
	if !m.headSince() || at.Nanosecond() == 0 {
		return m.headSince()
	}
	for _, l := range slices.Backward(m.landings) {
		if l.At != m.last().At {
			break
		}
		if at.Before(l.newest()) {
			return false
		}
	}
	return true
}

// headSince: whether HEAD was written in the last landing's second or
// later, or that can't be told.
func (m *historyMend) headSince() bool {
	at := m.headWritten()
	return at.IsZero() || at.Unix() >= m.last().At
}

// headWritten: when HEAD was written, zero where that can't be read.
func (m *historyMend) headWritten() time.Time {
	st, err := os.Lstat(m.path("HEAD"))
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

func (m *historyMend) last() SavedLanding { return m.landings[len(m.landings)-1] }

// readBranch reads the branch: its id, or that its file is torn (empty or
// zeros), and when that was written. An error where it is gone, which no
// cut does, or holds anything else.
func (m *historyMend) readBranch() error {
	m.id, m.torn, m.written = "", false, time.Time{}
	file := m.path(m.ref)
	if st, err := os.Lstat(file); err == nil {
		if !st.Mode().IsRegular() {
			return fmt.Errorf("%s is no file", file)
		}
		m.written = st.ModTime()
	}
	if _, m.id = HeadID(m.path()); m.id != "" {
		return nil
	}
	m.loss = true
	b, err := os.ReadFile(file)
	if err == nil && len(bytes.Trim(b, "\x00")) > 0 {
		err = fmt.Errorf("%s holds no commit's id", file)
	}
	if err != nil {
		return fmt.Errorf("the branch can't be read: %w", err)
	}
	m.torn = true
	return nil
}

// wayStart: where wayBack starts, the branch's id, or where its file is torn
// what the last landing left, and what is given up beside the way: the last
// landing's commit where the branch's file is an older one, or the one
// passed over (passOver; "": not known whether there was one). An error
// where the log shows someone else's work after the last landing's, asked
// wherever the way starts at a commit of the note.
func (m *historyMend) wayStart() (to string, given []string, err error) {
	_, whole := m.commits[m.id]
	switch {
	case m.torn:
		if to, err = m.lastLanding(); err != nil {
			return "", nil, err
		}
		if last := m.last(); last.Made == "" && !last.Closed {
			given = append(given, m.passed)
		}
		return to, given, nil
	case m.noted(m.id):
		m.landed = true
		if err := m.othersInLog(m.last()); err != nil {
			return "", nil, err
		}
		if made := cmp.Or(m.last().Made, m.passed); made != "" && made != m.id {
			given = append(given, made)
		}
	case !whole && m.passed != "": // before asks lastLanding
		given = append(given, m.passed)
	}
	return m.id, given, nil
}

// before: the one step back from the commit x, which isn't whole (checked),
// and x's time: to the commit it amended, else to its parent. Only where Go
// finds that x, or an object git misses for it, is lost, and where x is a
// landing's or broken by itself.
func (m *historyMend) before(x string, checked Result) (to string, at int64, err error) {
	lost, err := m.lost(checked, x)
	if err != nil {
		return "", 0, err
	}
	if len(lost) == 0 {
		return "", 0, fmt.Errorf("git fsck ended with code %d for %s, and no object is shown to be lost: %s", checked.Code, x, strings.TrimSpace(checked.Stderr))
	}
	m.loss = true
	if !slices.Contains(lost, x) {
		return m.beforeReadable(x)
	}
	for _, l := range slices.Backward(m.landings) {
		if l.Made == x {
			if l.Head == "" {
				return "", 0, fmt.Errorf("the lost commit %s was the first, or its parent isn't known", x)
			}
			return l.Head, l.At, nil
		}
	}
	if len(m.landings) > 0 && x == m.id && !m.last().Closed && m.last().Made == "" && m.last().Head != x {
		to, err := m.lastLanding()
		return to, m.last().At, err
	}
	if x == m.id && !m.noted(x) && !m.older { // the start is byHand's, or byPlace's; not where a save's or a later one stands on it
		return "", 0, notKnown(x)
	}
	return m.beforeLost(x)
}

// beforeReadable: before of a commit whose own object is there.
func (m *historyMend) beforeReadable(x string) (to string, at int64, err error) {
	if !m.made(x) {
		if err := m.mayGiveUp(x); err != nil {
			return "", 0, err
		}
	}
	read := m.ask("cat-file", "-p", x)
	c := commitHeader(read.Stdout)
	from := m.amended(x)
	if from == "" && len(c.parents) > 0 {
		from = c.parents[0]
	}
	if read.Code != 0 || c.at == 0 || from == "" {
		return "", 0, fmt.Errorf("the commit %s has no parent, or can't be read: %s", x, strings.TrimSpace(read.Stderr))
	}
	return from, c.at, nil
}

// notKnown: the way back ends at the lost commit x, which no landing made.
func notKnown(x string) error {
	return fmt.Errorf("the lost commit %s isn't Zonewiki's, or not known to be", x)
}

// lastLanding: where the last landing says the branch was, whose file is
// torn or names a lost commit no line of the note made. The file's time
// tells whether it may: a torn one from before the landing, or up to a
// minute after. Then the branch was last at the commit made, or at Head
// where none is known. Any other is someone else's: an error, as where the
// branch may be another one or shows someone else's commit. One made by hand
// in that minute may be lost with its line in the log (unknown).
func (m *historyMend) lastLanding() (to string, err error) {
	if len(m.landings) == 0 { // the file is torn: before asks only with a landing
		return "", errors.New("the branch's file is torn, and no line of a saved note can be read")
	}
	last, written := m.last(), m.written.Unix()
	before := m.torn && written < last.At
	to = cmp.Or(last.Made, last.Head)
	switch {
	case m.written.IsZero():
		return "", errors.New("the branch has no file of its own, so when it was written isn't known")
	case m.switched():
		return "", errors.New("HEAD was written since the last save, so the branch may be another")
	case !before && (written < last.At || written > last.At+landingTakes):
		return "", errors.New("the branch wasn't written by the last save")
	case !before && last.Closed && last.Made == "" && !m.madeInLast(written):
		return "", errors.New("the branch was written after the last save, which made no commit")
	case to == "":
		return "", errors.New("the last save doesn't say where the branch was")
	}
	m.landed, m.unknown = true, true
	return to, m.othersInLog(last)
}

// madeInLast: whether the branch's file, written at written, is of the commit
// the last landing found, and not of someone after it: both of the landing's own
// second. Not where the branch's log or HEAD's goes on from it, or HEAD's can't
// be read. When that commit was made, the landing that made it says, else its
// line in these logs, else itself. Where nothing does, it must be lost, and no
// landing have found it there before.
func (m *historyMend) madeInLast(written int64) bool {
	last := m.last()
	head, err := os.ReadFile(m.path("logs", "HEAD"))
	if written != last.At || last.Head == "" || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	var logged []int64 // when each log says it came there
	for _, lines := range [][]logLine{m.lines, logLines(string(head))} {
		if slices.ContainsFunc(lines, func(l logLine) bool { return l.to == last.Head }) {
			end := lines[len(lines)-1]
			if end.to != last.Head {
				return false
			}
			logged = append(logged, end.at)
		}
	}
	for _, l := range m.landings {
		if l.Made == last.Head || l.Head == last.Head && l.At != last.At {
			return l.At == last.At
		}
	}
	if len(logged) > 0 {
		return !slices.ContainsFunc(logged, func(at int64) bool { return at != last.At })
	}
	if c, there := m.commits[last.Head]; there {
		return c.at == last.At
	}
	lost, err := m.lost(Result{}, last.Head)
	return err == nil && len(lost) > 0
}

// ownCommit finds the commit of the note's last line where that isn't
// closed, and puts it in as Made: the one that a line of the branch's log,
// or its file, shows as made on its Head in its minute, for no other landing.
// An error where two show. None is put in for one that merely lies on Head:
// no file can show that it wasn't another branch's, so it is passed over
// (passOver), or beside refuses for it. Reads the packs' commits (packed) and
// the branch's log too, also without a note, and finds those given up before.
func (m *historyMend) ownCommit() (err error) {
	if err := m.packed(); err != nil {
		return err
	}
	if m.lines, _, err = m.branchLog(); err != nil || len(m.landings) == 0 {
		return err
	}
	last := m.last()
	m.stale = m.givenUpBefore(last)
	if last.Closed {
		return nil
	}
	lines := slices.Clone(m.lines)
	if c := m.commits[m.id]; len(c.parents) > 0 {
		lines = append(lines, logLine{c.parents[0], m.id, c.at, "commit:"})
	}
	for _, l := range lines {
		if !strings.HasSuffix(last.Head, l.from) || !strings.HasPrefix(l.words, "commit:") || l.at < last.At || l.at > last.At+landingTakes ||
			slices.ContainsFunc(m.landings, func(other SavedLanding) bool { return other.Made == l.to }) {
			continue
		}
		if last.Made != "" && last.Made != l.to {
			return fmt.Errorf("%s and %s both show as the last save's commit", last.Made, l.to)
		}
		last.Made = l.to
	}
	m.guess = last.Made
	m.landings = append(slices.Clone(m.landings[:len(m.landings)-1]), last)
	if last.Made == "" {
		m.passed = m.passOver(last)
	}
	return nil
}

// packed adds the packs' commits to the loose ones (commits): a git gc may
// have taken someone's newest there. An error where git can't list or read
// them all, or lists nothing.
func (m *historyMend) packed() error {
	indexes, err := m.packIndexes()
	if err != nil || len(indexes) == 0 {
		return err
	}
	listed := m.ask("cat-file", "--batch-all-objects", "--unordered", "--batch-check=%(objecttype) %(objectname)")
	if listed.Code != 0 || listed.Stdout == "" || strings.Contains(listed.Stdout, " missing\n") {
		return fmt.Errorf("git cat-file didn't list all objects: %s", strings.TrimSpace(listed.Stderr))
	}
	ids := map[string]bool{}
	for line := range strings.Lines(listed.Stdout) {
		if id, ok := strings.CutPrefix(strings.TrimSpace(line), "commit "); ok {
			ids[id] = true
		}
	}
	return m.readCommits(ids)
}

// readCommits adds the commits ids to commits, by git; an error unless it
// reads each. Empties ids.
func (m *historyMend) readCommits(ids map[string]bool) error {
	if len(ids) == 0 {
		return nil
	}
	read := m.askOf(strings.Join(slices.Collect(maps.Keys(ids)), "\n")+"\n", "rev-list", "--no-walk", "--stdin", "--format=%H %ct %P")
	for line := range strings.Lines(read.Stdout) {
		if f := strings.SplitN(line, " ", 3); len(f) == 3 && ids[f[0]] {
			if at, err := strconv.ParseInt(f[1], 10, 64); err == nil || f[1] == "" { // an import's may have no time
				m.commits[f[0]] = commit{strings.Fields(f[2]), at}
				delete(ids, f[0])
			}
		}
	}
	if read.Code != 0 || len(ids) > 0 {
		return fmt.Errorf("git rev-list didn't read %d commits: %s", len(ids), strings.TrimSpace(read.Stderr))
	}
	return nil
}

// branchLog: the lines of the branch's log, none of one that isn't there,
// and the ids of what a cut left of a line at its end, or of the last one's
// words where the next, without words, went on in them; an error where it
// can't be read. A cut line of the commit passed over is left out (cutOfPassed).
func (m *historyMend) branchLog() (lines, cut []logLine, err error) {
	b, err := os.ReadFile(m.path("logs", m.ref))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	log := string(b)
	tail := log[strings.LastIndex(log, "\n")+1:]
	if m.cutOfPassed(tail) {
		log, tail = strings.TrimSuffix(log, tail), ""
	}
	for _, ids := range idsRe.FindAllStringSubmatch(tail, -1) {
		cut = append(cut, logLine{from: ids[1], to: ids[2]})
	}
	if tail != "" && !strings.Contains(tail, " ") { // cut within its first id
		cut = append(cut, logLine{from: tail})
	}
	if lines = logLines(log); len(lines) > 0 {
		end := lines[len(lines)-1]
		for _, ids := range idsRe.FindAllStringSubmatch(end.words, -1) {
			if strings.HasSuffix(end.to, ids[1]) { // no commit's words hold its own id
				cut = append(cut, logLine{from: ids[1], to: ids[2]})
			}
		}
	}
	return lines, cut, nil
}

// cutOfPassed: whether tail, what a cut left of the log's last line, says no
// more than that the commit passed over was made on the last landing's Head:
// both ids whole, and behind them neither another line's nor any words but
// a commit's.
func (m *historyMend) cutOfPassed(tail string) bool {
	if m.passed == "" {
		return false
	}
	rest, ok := strings.CutPrefix(tail, m.last().Head+" "+m.passed)
	by, words, _ := strings.Cut(rest, "\t")
	return ok && (by == "" || by[0] == ' ') && !idsRe.MatchString(by) && strings.HasPrefix("commit:", words)
}

// noted: whether id is one of the note's, or how one of them begins.
func (m *historyMend) noted(id string) bool {
	return slices.ContainsFunc(m.landings, func(l SavedLanding) bool { return strings.HasPrefix(l.Made, id) || strings.HasPrefix(l.Head, id) })
}

// othersInLog: an error where the branch's log ends at a commit the note
// doesn't name, or goes on after last's or since it, be it in a cut line. One
// that only ends earlier lost its end in the cut: older than last, and naming
// neither its commit nor the one it found.
func (m *historyMend) othersInLog(last SavedLanding) error {
	lines, cut, err := m.branchLog()
	if err != nil {
		return err
	}
	for _, l := range cut {
		if err := m.othersCut(l, last); err != nil {
			return err
		}
	}
	if len(lines) == 0 {
		return nil
	}
	names := func(id string) bool {
		return id != "" && slices.ContainsFunc(lines, func(l logLine) bool { return l.to == id || strings.HasSuffix(id, l.from) })
	}
	end := lines[len(lines)-1]
	switch {
	case !m.noted(end.to) && (end.at >= last.At || names(last.Head)):
		return fmt.Errorf("the branch's log ends at %s, which isn't Zonewiki's", end.to)
	case end.to != last.Made && (names(last.Made) || end.at > last.At && end.to != last.Head):
		return fmt.Errorf("the branch's log ends at %s, not at the last save's commit", end.to)
	}
	return nil
}

// othersCut: othersInLog by l, what a cut left of a line. A second id cut
// short on last's Head is compared with the commit passed over; where none
// is, it says nothing, and mendLogs names it.
func (m *historyMend) othersCut(l logLine, last SavedLanding) error {
	switch noted := m.noted(l.to); {
	case len(l.to) >= len(l.from) && !noted, strings.HasSuffix(last.Made, l.from), strings.HasPrefix(last.Made, l.from):
		return fmt.Errorf("the branch's log ends in a cut line from %s to %s, which isn't Zonewiki's", l.from, cmp.Or(l.to, "an id that is lost"))
	case m.passed != "" && strings.HasSuffix(last.Head, l.from) && !noted && !strings.HasPrefix(m.passed, l.to) && !strings.HasPrefix(m.id, l.to):
		return fmt.Errorf("the branch's log ends in a cut line to %s, not to %s, the one commit found on the last save's", l.to, m.passed)
	}
	return nil
}

// goBack puts the branch at to, giving the commits given up (moveBranch).
func (m *historyMend) goBack(to string, given []string) (said string, err error) {
	went := fmt.Sprintf("a power cut broke the history in %s: %s went back from %s to %s, its newest whole commit%s; the files are as they were",
		m.Dir, m.ref, cmp.Or(m.id, "a torn file"), to, m.gaveUp(given))
	more := ""
	if by := m.notNoted(given); len(by) > 0 {
		more += "; not noted as Zonewiki's: " + strings.Join(by, " ") +
			": if somebody committed that by hand, its changes are in the files as they lie; commit them again"
	}
	if m.unknown {
		more += "; the branch's log may have lost its end: what else was lost there isn't known"
	}
	if len(m.begun) > 0 {
		more += "; left out, begun without a parent since: " + strings.Join(m.begun, " ")
	}
	if len(m.leftBy) > 0 {
		short := ""
		if m.logShort() {
			short = ", but may have lost its end"
		}
		more += "; left out, as the branch's log goes back from them" + short + ": " + strings.Join(m.leftBy, " ")
	}
	if len(m.broken) > 0 {
		more += "; not Zonewiki's, broken themselves, and left out: " + strings.Join(m.broken, " ")
	}
	if len(m.onNone) > 0 {
		more += "; on no branch, as they lie, though this one may have had them before the cut: " + newest(m.onNone)
	}
	return m.moveBranch(to, went, more, "of the commits given up")
}

// moveBranch puts the branch at to, on disk before it returns: torn by a second
// cut its file would have this run's time, which lastLanding refuses. The
// commit-graph, which may name a lost commit, goes first, so that a stop
// between them leaves none; then the index, which was was and which any start
// builds anew where it is missing, but which none would know for an old one.
// Put back where the branch can't be written. said: went, what was done with
// the graph, more, and with the index.
func (m *historyMend) moveBranch(to, went, more, was string) (said string, err error) {
	graph := ""
	if m.HasGraph() {
		graph = m.removeGraph()
		m.undone = m.HasGraph()
	}
	if err := m.stop("graph"); err != nil {
		return "", err
	}
	kept, err := m.indexAside()
	if err != nil {
		return "", err
	}
	if err := m.stop("index"); err != nil {
		return "", err
	}
	file := m.path(m.ref)
	if err := m.writeBranch(to); err != nil {
		return "", errors.Join(err, m.indexBack(kept))
	}
	said = went + graph + more
	if err := atomicfile.SyncDirs(m.path(), file); err != nil {
		said += fmt.Sprintf(" (not known to be on disk: %v)", err)
		m.undone = true
	}
	if err := m.stop("ref"); err != nil || kept == "" { // a missing one is MendIndex's
		return said, err
	}
	return said + "; " + m.indexAnew(was, kept), nil
}

// writeBranch: setBranch; no error where that failed only once the branch was
// written: then it has gone back, and the next start looks again.
func (m *historyMend) writeBranch(to string) error {
	err := m.setBranch(to)
	if _, id := HeadID(m.path()); err != nil && id == to {
		m.undone = true
		return nil
	}
	return err
}

// setBranch: the branch's file set to to, on disk; going forward under git's
// own lock on it, but without a line in its log, which has the commit's own.
func (m *historyMend) setBranch(to string) error {
	if !m.torn && !m.forward {
		m.syncRefs = true
		if res := m.ask("update-ref", "-m", wentBack, m.ref, to, m.id); res.Code != 0 {
			return fmt.Errorf("git update-ref: %s", strings.TrimSpace(res.Stderr))
		}
		return nil
	}
	if m.forward { // a git may write this one meanwhile
		lock := m.path(m.ref) + ".lock"
		held, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err != nil {
			return err
		}
		defer func() { _ = errors.Join(held.Close(), os.Remove(lock)) }() // one left is said and taken away as any git's
	}
	was := m.id
	if err := m.readBranch(); err != nil { // git can't write over a torn one
		return err
	} else if m.id != was {
		return errors.New("another git wrote the branch meanwhile")
	}
	return atomicfile.WriteDurable(m.path(m.ref), to+"\n", 0)
}

// notNoted: those of the commits given up that no landing made, but for the one
// passed over and the ones an earlier start gave up.
func (m *historyMend) notNoted(given []string) []string {
	return slices.DeleteFunc(slices.Clone(given), func(id string) bool {
		return id == "" || id == m.passed || m.made(id) || slices.Contains(m.stale, id)
	})
}

// gaveUp: how many commits, and those known by their ids: the branch's log
// won't name them any more (mendLogs).
func (m *historyMend) gaveUp(given []string) string {
	if len(given) == 0 {
		return ""
	}
	known := slices.DeleteFunc(slices.Clone(given), func(id string) bool { return id == "" })
	most := ""
	if len(known) < len(given) {
		most = "at most "
	}
	return strings.TrimSuffix(fmt.Sprintf("; commits given up: %s%d: %s", most, len(given), strings.Join(known, " ")), ": ")
}
