package history

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
)

// trailersOfIDs: n task ids, as TaskTrailers takes them.
func trailersOfIDs(n int) []string {
	var ids []string
	for i := range n {
		ids = append(ids, fmt.Sprintf("t%02d", i))
	}
	return ids
}

// trailersOfCases: commit messages whose trailers TrailersOf reads as git
// does: those trailers_test.go writes, and the edges of git's rules.
func trailersOfCases() []string {
	mcp := "Update notes " + AssistantMark
	return []string{
		"", "Update notes", "Update notes\n", mcp, mcp + "\n",
		mcp + CommitTrailers("", ""), mcp + CommitTrailers("Claude", "a mail\n\nAssistant: Gemini"),
		string(WithTrailers("Update task", []string{"Task: a"})),
		string(WithTrailers(commitwords.Subject(mcp+CommitTrailers("claude", "https://x.example/a")), TaskTrailers(trailersOfIDs(TaskTrailersMost+5)))),
		"Update notes: Assistant: me",
		"Assistant: Claude",
		"Update notes\n\nA body.\nNote: a colon line\nand one without",
		"Update notes\n\nA body.\nNote: a colon line\n\nAssistant: Claude\nSource: https://x.example/a",
		"Update notes\r\n\r\nAssistant: Claude\r\nTask: a\r\n",
		"Update notes\n\nAssistant: Claude\n\n",
		"Update notes\n\nAssistant: Claude\n  the second line\n\tand a third\nTask: a",
		"Update notes\n\nTask: a\n continued\nno trailer\n x\nTask: b",
		"Update notes\n\nSigned-off-by: A <a@x.example>\nfree text\nmore text\nTask: a",
		"Update notes\n\nSigned-off-by: A <a@x.example>\none\ntwo\nthree\nfour\nTask: a",
		"Update notes\n\nSigned-off-by: A <a@x.example>\none\ntwo\nthree\nfour\nfive\nsix\nseven\nTask: a",
		"Update notes\n\nSigned-off-by: A <a@x.example>\none\ntwo\nthree\nfour\nfive\nsix\nTask: a",
		"Update notes\n\n(cherry picked from commit abc)\nTask: a\nfree text",
		"Update notes\n\nfree text\n x\n y\n z\nSigned-off-by: A <a@x.example>",
		"Update notes\n\nTask: a\n# a comment\n continued\n",
		"Update notes\n\nTask: a\n\n# a comment\n\n",
		"Update notes\n\nTask: a\n# a comment\nTask: b\n# another\n",
		"Update notes\n\nTask: a\n# ------------------------ >8 ------------------------\nTask: b",
		"Update notes\n\nTask: a\n---\nTask: b",
		"Update notes\n\nCo-authored-by: bob <bob@zone>\nco-authored-by: carol <carol@zone>\nCo-authored-by: dave <dave@leaf>",
		"Update notes\n\nAssistant: Claude\nCo-authored-by: bob <bob@zone>\nCo-authored-by: bob <bob@zone>\nCo-authored-by: eve\n <eve@zone>",
		"Update notes\n\nCo-authored-by: bob <bob@zone>\nfree text",
		"Update notes\n\nTask: a\n\nConflicts:\n\tnotes.md\n",
		"Update notes\n\nassistant: claude\nTASK: x\nmore-tasks: 2",
		"Update notes\n\nKey  : v\nOther key: v\n-dash: v\n: no key\nTask:a",
		"Update notes\n\n  Task: indented\nTask: b",
		"# a comment\nUpdate notes\n\nTask: a",
		"Update notes\n\nTask: a\nTask: a\nMore-Tasks: x\nMore-Tasks: 3",
		"Update notes\n\nhttps://x.example/a: b\nTask: a",
		"Update notes\n\nTask: é\nAssistant: ünïcode name",
		"\nAssistant: Claude\nTask: a", "  \r\n\t\nAssistant: Claude", "\n\nTask: a\n\nTask: b",
		"Update notes\n\nMore-Tasks:\nMore-Tasks: 3", "Update notes\n\nAssistant:\nAssistant: Claude\nTask:\nTask: a",
		"Move a\n\nZone-Move: 0123456789abcdef\nTask: a\nCo-authored-by: bob <bob@zone>",
		"Rename tag\n\nZone-Step: fedcba9876543210", "Move a\n\nzone-move: 0123456789abcdef\nZone-Move: 1123456789abcdef",
		"Move a\n\nZone-Move: 0123456789ABCDEF", "Move a\n\nZone-Move:  0123456789abcdef \nZone-Step:",
		"Move a\n\nZone-Move:", "Move a\n\nZone-Step:\nZone-Step:", "Move a\n\nZone-Move: 01234567\n 89abcdef\nTask: a",
	}
}

// trailersOfURLLine: a line whose key runs straight into "://", which
// git 2.56 reads as a URL and no trailer, and git 2.43 as a trailer.
var trailersOfURLLine = regexp.MustCompile(`(?m)^[^\s:]+://`)

// trailersOfCasesFor: trailersOfCases for the git under test. TrailersOf
// reads as git 2.43 does, the git of Ubuntu's image Zonewiki runs in; a
// newer git (the tools image's) no longer takes a URL line for a trailer,
// so there the cases with one are left out, and
// TestTrailersOfKeepsGit243sURLLine holds TrailersOf to 2.43's reading.
func trailersOfCasesFor(t *testing.T, git func(input string, args ...string) string) []string {
	t.Helper()
	if git("S\n\nhttps://x.example\nTask: a\n", "interpret-trailers", "--parse", "--no-divider") != "" {
		return trailersOfCases()
	}
	t.Log("this git reads a URL line as no trailer, unlike git 2.43: its cases left out")
	return slices.DeleteFunc(trailersOfCases(), trailersOfURLLine.MatchString)
}

// TrailersOf reads a line whose key runs straight into "://" as a trailer,
// as git 2.43 does, whatever git the tests run with.
func TestTrailersOfKeepsGit243sURLLine(t *testing.T) {
	got := TrailersOf("Update notes\n\nhttps://x.example/a: b\nTask: a")
	if want := []Trailer{{"https", "//x.example/a: b"}, {"Task", "a"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("TrailersOf = %q, want %q", got, want)
	}
	if !slices.ContainsFunc(trailersOfCases(), trailersOfURLLine.MatchString) {
		t.Error("no case has a URL line: trailersOfCasesFor leaves nothing out")
	}
}

// trailersOfRepo: an empty git repository to run git in, as Zonewiki
// does (gitrepo), with the trailer config Zonewiki's repositories have.
func trailersOfRepo(t *testing.T) func(input string, args ...string) string {
	t.Helper()
	repo := gitrepo.Repo{Dir: t.TempDir()}
	git := func(input string, args ...string) string {
		t.Helper()
		r := repo.Run(context.Background(), gitrepo.Call{Timeout: time.Minute, Input: input}, args...)
		if r.Code != 0 {
			t.Fatalf("git %q: %s", args, r.Stderr)
		}
		return r.Stdout
	}
	git("", "init", "-q")
	return git
}

// trailersOfSaid: trailers as git interpret-trailers writes them, a line
// each; with unfold, a folded value on one line, as its --parse does.
func trailersOfSaid(trailers []Trailer, unfold bool) string {
	var b strings.Builder
	for _, tr := range trailers {
		v := tr.Value
		if unfold {
			v = trailersOfUnfold(tr.Value)
		}
		b.WriteString(tr.Key + ": " + v + "\n")
	}
	return b.String()
}

// trailersOfUnfold: a value's continuation lines joined with one space
// (git's unfold_value).
func trailersOfUnfold(v string) string {
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] != '\n' {
			b.WriteByte(v[i])
			continue
		}
		for i+1 < len(v) && gitSpace(v[i+1]) {
			i++
		}
		b.WriteByte(' ')
	}
	return gitTrim(b.String())
}

// TrailersOf reads what git reads: git interpret-trailers --parse (no
// divider, as git log's %(trailers)) is its oracle, folded and unfolded.
func TestTrailersOfReadsAsGit(t *testing.T) {
	t.Parallel()
	git := trailersOfRepo(t)
	for _, msg := range trailersOfCasesFor(t, git) {
		if msg != "" && blankLine(msg, 0) {
			continue // git log skips a message's leading blank lines, interpret-trailers doesn't: TestMarksOfAMessageAreGitFormats has them
		}
		got := TrailersOf(msg)
		if want := git(msg, "interpret-trailers", "--parse", "--no-divider"); trailersOfSaid(got, true) != want {
			t.Errorf("TrailersOf(%q) unfolded:\n%q\nwant (git --parse):\n%q", msg, trailersOfSaid(got, true), want)
		}
		if want := git(msg, "interpret-trailers", "--only-trailers", "--only-input", "--no-divider"); trailersOfSaid(got, false) != want {
			t.Errorf("TrailersOf(%q):\n%q\nwant (git):\n%q", msg, trailersOfSaid(got, false), want)
		}
	}
	if got := TrailersOf("Update task" + CommitTrailers("Claude", "a.md")); !reflect.DeepEqual(got,
		[]Trailer{{"Assistant", "Claude"}, {"Source", "a.md"}}) {
		t.Errorf("an assistant's commit: %q", got)
	}
}

// trailersOfKinds: the messages of each kind of commit Zonewiki writes:
// every subject of commitwords' as a person's, an assistant's (by a token,
// by a client with a source), with tasks, and an assistant's with more
// tasks than a commit names.
func trailersOfKinds() []string {
	var msgs []string
	many := TaskTrailers(append(trailersOfIDs(TaskTrailersMost+3), "bad id"))
	for subject := range oldSubjectLabels {
		mcp := subject + " " + AssistantMark
		msgs = append(msgs, subject, mcp+CommitTrailers("", ""), mcp+CommitTrailers("Claude", "https://x.example/a"),
			string(WithTrailers(commitwords.Subject(subject), TaskTrailers([]string{"a1", "b2"}))),
			string(WithTrailers(commitwords.Subject(mcp+CommitTrailers("Claude", "")), many)))
	}
	slices.Sort(msgs)
	return msgs
}

// trailersOfCommitRaw: a commit with this message exactly, as git
// commit -m wouldn't make it (a message starting with a blank line, say)
// but a hand-made or imported commit can be; its id.
func trailersOfCommitRaw(git func(input string, args ...string) string, msg string) string {
	head := "tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\nauthor t <t@zone> 0 +0000\ncommitter t <t@zone> 0 +0000\n\n"
	return git(head+msg, "hash-object", "-t", "commit", "-w", "--literally", "--stdin")
}

// trailersOfMarksRead: compares the marks of each message with those git
// log's formats give for its commit (records: %B or "", a \x00, then
// MarkFormat and TasksFormat; a message of msgs where %B is ""); the
// number of commits marked as an assistant's, and of tasks read.
func trailersOfMarksRead(t *testing.T, out string, msgs []string) (assistants, tasks, coWriters int) {
	t.Helper()
	records := strings.Split(out, "\x1e")[1:]
	if len(records) != len(msgs) {
		t.Fatalf("%d commits read, %d made", len(records), len(msgs))
	}
	for i, record := range records {
		message, formats, _ := strings.Cut(record, "\x00")
		if message == "" {
			message = msgs[i]
		}
		f := strings.Split(strings.TrimSuffix(formats, "\n"), "\x1f")
		if len(f) != 7 {
			t.Fatalf("record %q", record)
		}
		if got, want := CommitMarkOfMessage(message), CommitMarkOf(f[0], f[1], f[2], f[3], f[4]); !reflect.DeepEqual(got, want) {
			t.Errorf("CommitMarkOfMessage(%q) = %+v, git's %+v", message, got, want)
		}
		got, want := TaskMarkOfMessage(message), TaskMarkOf(f[5], f[6])
		if !reflect.DeepEqual(got, want) {
			t.Errorf("TaskMarkOfMessage(%q) = %+v, git's %+v", message, got, want)
		}
		assistants += min(len(CommitMarkOfMessage(message).Assistant), 1)
		coWriters += len(CommitMarkOfMessage(message).With)
		tasks += len(got.Tasks)
	}
	return assistants, tasks, coWriters
}

// The marks read from a commit's message are those git log's formats give
// (MarkFormat, TasksFormat), for every kind of commit Zonewiki writes and
// for the edges of git's rules: each committed as Zonewiki commits, and
// the edges committed raw too, then read both ways.
func TestMarksOfAMessageAreGitFormats(t *testing.T) {
	t.Parallel()
	git := trailersOfRepo(t)
	cases := trailersOfCasesFor(t, git)
	msgs := append(trailersOfKinds(), cases...)
	for _, msg := range msgs {
		git("", "-c", "user.name=t", "-c", "user.email=t@zone", "commit", "-q", "--allow-empty", "--allow-empty-message", "-m", msg)
	}
	formats := MarkFormat + "\x1f" + TasksFormat
	assistants, tasks, coWriters := trailersOfMarksRead(t, git("", "log", "--reverse", "--format=%x1e%B%x00"+formats), msgs)
	if assistants < 3*len(oldSubjectLabels) || tasks < len(oldSubjectLabels)*(2+TaskTrailersMost) {
		t.Errorf("only %d assistants' commits and %d tasks read: the kinds weren't written", assistants, tasks)
	}
	if coWriters < 3 {
		t.Errorf("only %d co-writers read: the cases weren't written", coWriters)
	}
	var ids strings.Builder
	for _, msg := range cases {
		ids.WriteString(trailersOfCommitRaw(git, msg))
	}
	trailersOfMarksRead(t, git(ids.String(), "log", "--no-walk=unsorted", "--stdin", "--format=%x1e%x00"+formats), cases)
}

// A commit's Zone-Move and Zone-Step trailers give its mark the
// sequence's id, read alike from git log's format (MarkFormat) and from
// the message: one trailer of 16 lowercase hex digits, the key in any
// case (as git matches it). One there that names no one id (two, a
// Zone-Move beside a Zone-Step, another length or case, text after it,
// an empty or folded value) is unreadable, never "no mark", and gives no
// id; a line outside the trailer block (the subject, a middle paragraph,
// a last one with free text) is no mark at all.
func TestCommitMarkReadsZoneMoveAndZoneStep(t *testing.T) {
	t.Parallel()
	const id = "0123456789abcdef"
	type want struct {
		move, step string
		unreadable bool
	}
	cases := []struct {
		msg string
		want
	}{
		{string(WithTrailers("Move a", []string{MoveTrailerKey + ": " + id})), want{move: id}},
		{string(WithTrailers(commitwords.Subject("Rename tag"+CommitTrailers("Claude", "")), []string{StepTrailerKey + ": " + id})), want{step: id}},
		{"Move a\n\nzone-move: " + id + "\nTask: a", want{move: id}},
		{"Move a\n\nZone-Move: " + id + "\nZone-Move: " + id, want{unreadable: true}},
		{"Move a\n\nZone-Move: " + id + "\nZone-Step: " + id, want{unreadable: true}},
		{"Move a\n\nZone-Move: 0123456789ABCDEF", want{unreadable: true}},
		{"Move a\n\nZone-Move: 0123456789abcde", want{unreadable: true}},
		{"Move a\n\nZone-Move: 0123456789abcdeg", want{unreadable: true}},
		{"Move a\n\nZone-Move: " + id + " x", want{unreadable: true}},
		{"Move a\n\nZone-Move:", want{unreadable: true}},
		{"Move a\n\nZone-Step:\nTask: a", want{unreadable: true}},
		{"Move a\n\nZone-Move: 01234567\n 89abcdef", want{unreadable: true}},
		{"Move a\n\nZone-Move: " + id + "\nfree text", want{}},
		{"Zone-Move: " + id, want{}},
		{"Move a\n\nZone-Move: " + id + "\n\nA last paragraph.", want{}},
		{"Move a", want{}},
	}
	git := trailersOfRepo(t)
	for _, c := range cases {
		git("", "-c", "user.name=t", "-c", "user.email=t@zone", "commit", "-q", "--allow-empty", "-m", c.msg)
	}
	records := strings.Split(git("", "log", "--reverse", "--format=%x1e"+MarkFormat), "\x1e")[1:]
	if len(records) != len(cases) {
		t.Fatalf("%d commits read, %d made", len(records), len(cases))
	}
	for i, c := range cases {
		f := strings.Split(strings.TrimSuffix(records[i], "\n"), "\x1f")
		if len(f) != 5 {
			t.Fatalf("record %q", records[i])
		}
		for how, m := range map[string]CommitMark{"git": CommitMarkOf(f[0], f[1], f[2], f[3], f[4]), "message": CommitMarkOfMessage(c.msg)} {
			if got := (want{m.Move, m.Step, m.SequenceUnreadable}); got != c.want {
				t.Errorf("%s of %q: %+v, want %+v", how, c.msg, got, c.want)
			}
		}
	}
	if b, err := json.Marshal(CommitMarkOfMessage(cases[0].msg)); err != nil || strings.Contains(string(b), id) {
		t.Errorf("the mark as JSON: %s, %v, want no id", b, err)
	}
}

// A version's co-writers are the names of its Co-authored-by trailers
// (the key in any case, as git matches it) whose address is the one
// Zonewiki writes for the name, each once, in order; another address, a
// name without one, or a line outside the trailer block names none.
func TestCoWritersOfAMessage(t *testing.T) {
	t.Parallel()
	for msg, want := range map[string][]string{
		"Update a\n\nCo-authored-by: bob <bob@zone>\nCo-authored-by: carol <carol@zone>": {"bob", "carol"},
		"Update a\n\nCO-AUTHORED-BY: bob <bob@zone>\nCo-authored-by: bob <bob@zone>":     {"bob"},
		"Update a\n\nAssistant: Claude\nCo-authored-by: bob <bob@zone>":                  {"bob"},
		"Update a\n\nCo-authored-by: bob <bob@leaf>":                                     nil,
		"Update a\n\nCo-authored-by: bob <carol@zone>":                                   nil,
		"Update a\n\nCo-authored-by: bob":                                                nil,
		"Update a\n\nCo-authored-by: <@zone>":                                            nil,
		"Update a\n\nCo-authored-by: bob<bob@zone>":                                      nil,
		"Update a\n\nCo-authored-by: bob\n <bob\n @zone>":                                nil,
		"Update a\n\nCo-authored-by: bob <bob@zone>\nfree text":                          nil,
		"Co-authored-by: bob <bob@zone>":                                                 nil,
		"Update a":                                                                       nil,
	} {
		if got := CommitMarkOfMessage(msg).With; !slices.Equal(got, want) {
			t.Errorf("With of %q: %q, want %q", msg, got, want)
		}
	}
	if got := CommitMarkOfMessage(string(WithTrailers("Update a", []string{storage.CoWriterTrailer("bob")}))).With; !slices.Equal(got, []string{"bob"}) {
		t.Errorf("the trailer LandWrites writes for bob reads as %q", got)
	}
	if m := CommitMarkOfMessage("Update a\n\nAssistant: Claude\nCo-authored-by: bob <bob@zone>"); m.Assistant != "Claude" {
		t.Errorf("a co-written assistant's commit: %+v, want Claude's", m)
	}
}

// TrailersOf reads a trailer's continuation lines in time linear in the
// message: no copy of the trailer so far for each (a hand-made commit of
// 64 KB took 87 ms, 2026-12-12).
func TestTrailersOfCopiesNoTrailerPerLine(t *testing.T) {
	msg := "Update notes\n\nTask: a\n" + strings.Repeat(" x\n", 21000)
	if allocs := testing.AllocsPerRun(3, func() { TrailersOf(msg) }); allocs > 50 {
		t.Errorf("%v allocations for one trailer of 21000 lines", allocs)
	}
}
