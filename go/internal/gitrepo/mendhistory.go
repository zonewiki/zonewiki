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
}

// HistoryState: what MendHistory found and did.
type HistoryState int

const (
	// HistoryWhole: nothing to do.
	HistoryWhole HistoryState = iota
	// HistoryMended: the branch is as it was; torn objects it doesn't need
	// were set aside, or an index naming a lost one was built anew.
	HistoryMended
	// HistoryBack: the branch was taken back to its newest whole commit.
	HistoryBack
	// HistoryCantTell: the history isn't whole, or that can't be told, and
	// the branch, the packs and the index are as they were.
	HistoryCantTell
)

const (
	tornFolder = "zonewiki-torn" // in .git: the torn objects set aside
	// landingTakes: the branch's file is taken for a landing's own up to so
	// many seconds after its line.
	landingTakes = 60
	// lostSpan: the commits a cut takes lie no further apart (seconds).
	lostSpan = 10 * 60
)

// historyMend: one run of MendHistory. The branch's part is readBranch's.
type historyMend struct {
	Repo
	ctx      context.Context
	timeout  time.Duration
	landings []SavedLanding          // the oldest first
	stop     func(step string) error // a test's stop after a step
	children map[string][]string     // the whole loose commits that name an id as a parent

	ref     string // refs/heads/…
	id      string // the branch's, "" where its file is torn
	torn    bool
	written time.Time // the branch's file; zero where only packed-refs has it
}

// MendHistory takes the branch HEAD names back to its newest whole commit
// where a power cut broke its history, by the saved note's landings (the
// oldest first; none: only by the commits' own parents), and says what it
// did, or why it left it ("" where all is whole). Each git runs for timeout
// at most. For a start, before anything reads the history or writes there;
// no file of the working tree is changed.
func (r Repo) MendHistory(ctx context.Context, timeout time.Duration, landings []SavedLanding) (HistoryState, string) {
	return r.mendHistory(ctx, timeout, landings, func(string) error { return nil })
}

func (r Repo) mendHistory(ctx context.Context, timeout time.Duration, landings []SavedLanding, stop func(string) error) (HistoryState, string) {
	m := &historyMend{Repo: r, ctx: ctx, timeout: timeout, landings: landings, stop: stop}
	if m.check("--cache", "HEAD").Code == 0 {
		return HistoryWhole, ""
	}
	state, said, err := m.mend()
	if err != nil {
		return HistoryCantTell, fmt.Sprintf("the history in %s isn't whole, or that can't be told, and was left as it is (%v): saves there may not be committed; "+
			"torn objects, if any, are in %s; where git fsck shows that the newest commits are lost, this goes back to a whole one: git -C %s update-ref %s COMMIT",
			r.Dir, err, m.path(tornFolder), r.Dir, cmp.Or(m.ref, "HEAD"))
	}
	return state, said
}

// path: a path in the repository's .git.
func (m *historyMend) path(names ...string) string {
	return filepath.Join(append([]string{m.Dir, ".git"}, names...)...)
}

// mend: MendHistory where the check isn't 0. An error: can't be told.
func (m *historyMend) mend() (HistoryState, string, error) {
	if err := m.plainLayout(); err != nil {
		return 0, "", err
	}
	torn, err := m.readLoose()
	if err == nil {
		err = m.setAside(torn)
	}
	if err != nil {
		return 0, "", err
	}
	if m.check("HEAD").Code == 0 {
		return m.mendIndexed(torn)
	}
	if err := m.readBranch(); err != nil {
		return 0, "", err
	}
	to, err := m.wayBack()
	if err != nil {
		return 0, "", err
	}
	if err := m.stop("found"); err != nil {
		return 0, "", err
	}
	if m.check("HEAD").Code == 0 { // another git was at work, and is done
		return m.mendIndexed(torn)
	}
	said, err := m.goBack(to)
	if err != nil {
		return 0, "", err
	}
	was := "of the commits given up"
	index := m.path("index")
	b, err := os.ReadFile(index)
	switch {
	case err == nil:
		said += "; " + m.buildIndex(m.ctx, m.timeout, index, was, keepDamagedAs(index, was, b))
	case errors.Is(err, fs.ErrNotExist):
		said += "; " + m.buildIndex(m.ctx, m.timeout, index, "missing", "")
	default:
		said += fmt.Sprintf("; git's index was left as it is: %v", err)
	}
	if m.check("HEAD").Code != 0 {
		said += "; git fsck still finds a fault there"
	}
	return HistoryBack, said, nil
}

// mendIndexed: mend where HEAD is whole without torn: the index is built
// anew where it names an object that is lost, also one an earlier run set
// aside or whose commit it gave up. Any other fault of it is MendIndex's.
func (m *historyMend) mendIndexed(torn []string) (HistoryState, string, error) {
	state, said := HistoryWhole, []string(nil)
	if len(torn) > 0 {
		state = HistoryMended
		said = append(said, fmt.Sprintf("set %d torn objects of %s aside in %s: its last commit doesn't need them", len(torn), m.Dir, m.path(tornFolder)))
	}
	lost, err := m.lost(missingIn(m.check("--cache", "HEAD")))
	if err != nil {
		return 0, "", err
	}
	if len(lost) > 0 {
		index, was := m.path("index"), "naming a file whose text is lost"
		b, err := os.ReadFile(index)
		if err != nil {
			return 0, "", err
		}
		state = HistoryMended
		said = append(said, m.buildIndex(m.ctx, m.timeout, index, was, keepDamagedAs(index, was, b)))
	}
	return state, strings.Join(said, "; "), nil
}

// ask: a git of the repair's own: nothing but the objects themselves
// answers it (no commit-graph, no index over the packs, no replaced ones).
func (m *historyMend) ask(args ...string) Result {
	return m.Run(m.ctx, Call{Timeout: m.timeout, Env: []string{"LC_ALL=C", "GIT_NO_REPLACE_OBJECTS=1"}},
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

// missingRe: an object missing for what was checked, or a folder's for the
// index (its cache-tree).
var missingRe = regexp.MustCompile(`(?m)^(?:missing \S+ ([0-9a-f]+)$|error: ([0-9a-f]+): invalid sha1 pointer in cache-tree)`)

// missingIn: the ids a check calls missing: git's word alone, for lost to
// look at.
func missingIn(checked Result) (ids []string) {
	for _, m := range missingRe.FindAllStringSubmatch(checked.Stdout+"\n"+checked.Stderr, -1) {
		if id := m[1] + m[2]; fullIDRe.MatchString(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// plainLayout: an error unless the repository keeps all it has in its own
// .git, on a branch, in files Go reads, and no lock is there: a git may be
// writing. Sets ref.
func (m *historyMend) plainLayout() error {
	for _, dir := range []string{".", "objects", "objects/pack"} {
		if st, err := os.Lstat(m.path(dir)); err != nil || !st.IsDir() {
			return fmt.Errorf("%s is no folder of its own (%v)", m.path(dir), err)
		}
	}
	ref, _ := HeadID(m.path())
	if !strings.HasPrefix(ref, "refs/heads/") || !filepath.IsLocal(ref) {
		return errors.New("HEAD names no branch")
	}
	m.ref = ref
	for _, odd := range []string{"reftable", "objects/info/alternates", "info/grafts", "shallow",
		"index.lock", ref + ".lock", "packed-refs.lock"} {
		if _, err := os.Lstat(m.path(odd)); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("there is a %s, or that can't be told", m.path(odd))
		}
	}
	return nil
}

var looseFolderRe = regexp.MustCompile(`^[0-9a-f]{2}$`)

// readLoose: the ids of the loose objects whose bytes aren't their name's.
// Counts the whole commits' parents (children). An error where a folder or
// file can't be read.
func (m *historyMend) readLoose() (torn []string, err error) {
	m.children = map[string][]string{}
	folders, err := os.ReadDir(m.path("objects"))
	if err != nil {
		return nil, err
	}
	for _, folder := range folders {
		if !looseFolderRe.MatchString(folder.Name()) {
			continue
		}
		files, err := os.ReadDir(m.path("objects", folder.Name()))
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			id := folder.Name() + file.Name()
			if !fullIDRe.MatchString(id) {
				continue // git's temp file
			}
			if err := m.ctx.Err(); err != nil {
				return nil, err
			}
			b, err := os.ReadFile(m.path("objects", folder.Name(), file.Name()))
			if err != nil {
				return nil, err
			}
			parents, whole := readObject(id, b)
			if !whole {
				torn = append(torn, id)
			}
			for _, p := range parents {
				m.children[p] = append(m.children[p], id)
			}
		}
	}
	return torn, nil
}

// readObject: whether b is the loose object id, and a commit's parents.
func readObject(id string, b []byte) (parents []string, whole bool) {
	z, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, false
	}
	h := hash.Hash(sha1.New())
	if len(id) == 2*sha256.Size {
		h = sha256.New()
	}
	text := bufio.NewReader(io.TeeReader(z, h))
	kind, err := text.ReadString(0)
	var commit []byte
	if err == nil && strings.HasPrefix(kind, "commit ") {
		commit, err = io.ReadAll(text)
	} else if err == nil {
		_, err = io.Copy(io.Discard, text)
	}
	if err != nil || hex.EncodeToString(h.Sum(nil)) != id {
		return nil, false
	}
	parents, _ = commitHeader(string(commit))
	return parents, true
}

var committerRe = regexp.MustCompile(`^committer .* (\d+) [+-]\d+$`)

// commitHeader: a commit's parents and its committer's time, 0 where it
// has none that can be read.
func commitHeader(commit string) (parents []string, at int64) {
	head, _, _ := strings.Cut(commit, "\n\n")
	for line := range strings.Lines(head) {
		line = strings.TrimSuffix(line, "\n")
		if p, ok := strings.CutPrefix(line, "parent "); ok {
			parents = append(parents, p)
		} else if c := committerRe.FindStringSubmatch(line); c != nil {
			at, _ = strconv.ParseInt(c[1], 10, 64)
		}
	}
	return parents, at
}

// setAside moves the torn loose objects to .git/zonewiki-torn: left in
// place, the same text saved again would be taken for them. Never over one
// set aside before.
func (m *historyMend) setAside(torn []string) error {
	if len(torn) == 0 {
		return nil
	}
	if err := os.Mkdir(m.path(tornFolder), 0o777); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	for _, id := range torn {
		to := m.path(tornFolder, id)
		for n := 1; ; n++ {
			if _, err := os.Lstat(to); errors.Is(err, fs.ErrNotExist) {
				break
			} else if err != nil {
				return err
			}
			to = m.path(tornFolder, fmt.Sprintf("%s.%d", id, n))
		}
		if err := os.Rename(m.path("objects", id[:2], id[2:]), to); err != nil {
			return err
		}
		if err := m.stop("moved"); err != nil {
			return err
		}
	}
	return m.stop("aside")
}

// lost: those of ids that are in no loose file and in no pack's index; an
// error where one of these can't be read or isn't whole.
func (m *historyMend) lost(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	left := map[string][]byte{}
	for _, id := range ids {
		raw, err := hex.DecodeString(id)
		if err != nil {
			return nil, err
		}
		switch _, err := os.Lstat(m.path("objects", id[:2], id[2:])); {
		case errors.Is(err, fs.ErrNotExist):
			left[id] = raw
		case err != nil:
			return nil, err
		}
	}
	indexes, err := m.packIndexes()
	if err != nil {
		return nil, err
	}
	lost := make([]string, 0, len(left))
	for id, raw := range left {
		// By chance too, across two ids: then it isn't called lost.
		if !slices.ContainsFunc(indexes, func(index []byte) bool { return bytes.Contains(index, raw) }) {
			lost = append(lost, id)
		}
	}
	return lost, nil
}

// packIndexes: the bytes of every pack's index; an error where one of them
// or its pack is gone, can't be read or isn't whole.
func (m *historyMend) packIndexes() ([][]byte, error) {
	files, err := os.ReadDir(m.packDir())
	if err != nil {
		return nil, err
	}
	has := map[string]int{} // a pack's name without its ending -> 1 its .pack, 2 its .idx, 3 both
	for _, f := range files {
		stem, ext := strings.TrimSuffix(f.Name(), filepath.Ext(f.Name())), filepath.Ext(f.Name())
		switch ext {
		case ".pack":
			has[stem]++
		case ".idx":
			has[stem] += 2
		case ".promisor":
			return nil, errors.New("a pack of a partial clone")
		}
	}
	indexes := make([][]byte, 0, len(has))
	for stem, files := range has {
		if files != 3 {
			return nil, fmt.Errorf("the pack %s lacks its index, or an index its pack", stem)
		}
		index, err := wholePackIndex(filepath.Join(m.packDir(), stem))
		if err != nil {
			return nil, err
		}
		indexes = append(indexes, index)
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
	st, err := pack.Stat()
	if err != nil {
		return nil, err
	}
	for _, h := range []hash.Hash{sha1.New(), sha256.New()} {
		n := h.Size()
		if len(index) < 2*n || st.Size() < int64(n) {
			continue
		}
		h.Write(index[:len(index)-n])
		if !bytes.Equal(h.Sum(nil), index[len(index)-n:]) {
			continue
		}
		end := make([]byte, n)
		if _, err := pack.ReadAt(end, st.Size()-int64(n)); err != nil {
			return nil, err
		}
		if bytes.Equal(end, index[len(index)-2*n:len(index)-n]) {
			return index, nil
		}
	}
	return nil, fmt.Errorf("the pack %s or its index isn't whole", stem)
}

// readBranch reads the branch: its id, or that its file is torn (empty or
// zeros), and when that was written. An error where it is gone, which no
// cut does, or holds anything else.
func (m *historyMend) readBranch() error {
	m.id, m.torn, m.written = "", false, time.Time{}
	file := m.path(m.ref)
	st, err := os.Lstat(file)
	switch {
	case err == nil && !st.Mode().IsRegular():
		return fmt.Errorf("%s is no file", file)
	case err == nil:
		m.written = st.ModTime()
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if _, m.id = HeadID(m.path()); m.id != "" {
		return nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("the branch can't be read: %w", err)
	}
	if len(bytes.Trim(b, "\x00")) > 0 {
		return fmt.Errorf("%s holds no commit's id", file)
	}
	m.torn = true
	return nil
}

// wayBack: the newest whole commit, a step (before) at a time from the
// branch's id, or where its file is torn from what the last landing left.
// An error where a step isn't known, or the commits given up lie more than
// lostSpan apart: no cut's.
func (m *historyMend) wayBack() (string, error) {
	x, at, err := m.id, int64(0), error(nil)
	var times []int64
	if m.torn {
		if x, at, err = m.lastLanding(); err != nil {
			return "", err
		}
		if at != 0 {
			times = append(times, at)
		}
	}
	seen := map[string]bool{}
	for {
		if seen[x] {
			return "", errors.New("the saved note leads round in a circle")
		}
		checked := m.check(x)
		if checked.Code == 0 {
			return x, nil
		}
		to, at, err := m.before(x, checked)
		if err != nil {
			return "", err
		}
		if times = append(times, at); slices.Max(times)-slices.Min(times) > lostSpan {
			return "", errors.New("the commits that would be given up lie more than 10 minutes apart")
		}
		seen[x] = true
		x = to
	}
}

// before: the one step back from the commit x, which isn't whole (checked),
// and x's time. Only where Go finds that x, or an object git misses for
// it, is lost.
func (m *historyMend) before(x string, checked Result) (to string, at int64, err error) {
	lost, err := m.lost(append(missingIn(checked), x))
	if err != nil {
		return "", 0, err
	}
	if len(lost) == 0 {
		return "", 0, fmt.Errorf("git fsck ended with code %d for %s, and no object is shown to be lost: %s", checked.Code, x, strings.TrimSpace(checked.Stderr))
	}
	if !slices.Contains(lost, x) {
		read := m.ask("cat-file", "-p", x)
		parents, at := commitHeader(read.Stdout)
		if read.Code != 0 || at == 0 || len(parents) == 0 {
			return "", 0, fmt.Errorf("the commit %s has no parent, or can't be read: %s", x, strings.TrimSpace(read.Stderr))
		}
		return parents[0], at, nil
	}
	for _, l := range slices.Backward(m.landings) {
		if l.Made == x {
			if l.Head == "" {
				return "", 0, fmt.Errorf("the lost commit %s was the first, or its parent isn't known", x)
			}
			return l.Head, l.At, nil
		}
	}
	if n := len(m.landings); n > 0 && x == m.id && !m.landings[n-1].Closed && m.landings[n-1].Head != x {
		return m.lastLanding()
	}
	return "", 0, fmt.Errorf("the lost commit %s isn't Zonewiki's, or not known to be", x)
}

// lastLanding: where the last landing says the branch was, whose file is
// torn or names a lost commit no line of the note does; and its time where
// a commit of its is given up so, else 0. The file's time tells which:
//   - a torn one written before the landing held what that found, its Head,
//     however it ended: what was written since never reached the disk.
//     (Head is Made's parent: a person's commit made in between, then,
//     which is newer than what the file held, and no step too far back.)
//   - up to a minute after: the commit it made, or Head where that isn't
//     known;
//   - else, or once a landing made none, someone else wrote it: an error.
//
// An error too where something shows someone else's commit (othersWork).
func (m *historyMend) lastLanding() (to string, at int64, err error) {
	if len(m.landings) == 0 {
		return "", 0, errors.New("the branch's last commit is lost, and there is no saved note")
	}
	last := m.landings[len(m.landings)-1]
	none := last.Closed && last.Made == ""
	written := m.written.Unix()
	switch {
	case m.written.IsZero():
		return "", 0, errors.New("the branch has no file of its own, so when it was written isn't known")
	case written < last.At && m.torn:
		to = last.Head
	case written < last.At || written > last.At+landingTakes:
		return "", 0, errors.New("the branch wasn't written by the last save")
	case none:
		return "", 0, errors.New("the branch was written after the last save, which made no commit")
	default:
		to = cmp.Or(last.Made, last.Head)
	}
	if to == "" {
		return "", 0, errors.New("the last save doesn't say where the branch was")
	}
	if !none && to != last.Made {
		at = last.At
	}
	return to, at, m.othersWork(last, to)
}

var logLineRe = regexp.MustCompile(`[0-9a-f]{40,64} ([0-9a-f]{40,64}) .*> \d+ [+-]\d{4}(\t.*)?\n$`)

// othersWork: an error where something shows a commit since to that isn't
// the landing last's: a whole loose one on to, or on the landing's own, or
// the branch's log. The landing's own is Made, or where how it ended isn't
// known the one on to. A log that only ends earlier lost its end in the cut.
func (m *historyMend) othersWork(last SavedLanding, to string) error {
	on, own := m.children[to], last.Made
	if !last.Closed && len(on) == 1 {
		own = on[0]
	}
	if slices.ContainsFunc(on, func(c string) bool { return c != own }) || len(m.children[own]) > 0 {
		return fmt.Errorf("someone else's commit stands on %s", to)
	}
	end, after, err := m.logEnd(last.Made)
	if err != nil {
		return err
	}
	known := slices.ContainsFunc(m.landings, func(l SavedLanding) bool { return end == l.Made || end == l.Head })
	if after || end != "" && !known {
		return fmt.Errorf("the branch's log ends at %s, which isn't Zonewiki's", end)
	}
	return nil
}

// logEnd: the last id in the whole lines of the branch's log ("": none), and
// whether it comes after a line that names made.
func (m *historyMend) logEnd(made string) (end string, after bool, err error) {
	b, err := os.ReadFile(m.path("logs", m.ref))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", false, err
	}
	for line := range strings.Lines(string(b)) {
		if l := logLineRe.FindStringSubmatch(line); l != nil {
			after = l[1] != made && (after || made != "" && end == made)
			end = l[1]
		}
	}
	return end, after, nil
}

// goBack puts the branch at to, on disk before it returns: torn by a
// second cut its file would have this run's time, which lastLanding
// refuses. The commit-graph, which may name a lost commit, goes first, so
// that a stop between them leaves none.
func (m *historyMend) goBack(to string) (said string, err error) {
	if m.HasGraph() {
		said = m.removeGraph()
	}
	if err := m.stop("graph"); err != nil {
		return "", err
	}
	file, was := m.path(m.ref), m.id
	if m.torn {
		// git can't write over a torn one.
		was = "a torn file"
		if err = m.readBranch(); err == nil && !m.torn {
			err = errors.New("another git wrote the branch meanwhile")
		}
		if err == nil {
			err = atomicfile.WriteDurable(file, to+"\n", 0)
		}
	} else {
		synced := *m
		synced.Sync = true
		if res := synced.ask("update-ref", "-m", "zonewiki: back to the newest whole commit", m.ref, to, m.id); res.Code != 0 {
			err = fmt.Errorf("git update-ref: %s", strings.TrimSpace(res.Stderr))
		}
	}
	if err != nil {
		return "", err
	}
	said = fmt.Sprintf("a power cut broke the history in %s: %s went back from %s to %s, its newest whole commit; the files are as they were%s", m.Dir, m.ref, was, to, said)
	if err := atomicfile.SyncDirs(m.path(), file); err != nil {
		said += fmt.Sprintf(" (not known to be on disk: %v)", err)
	}
	return said, m.stop("ref")
}
