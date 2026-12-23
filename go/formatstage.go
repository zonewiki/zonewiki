// zonewiki format's stage (design-6c section 4, P1 to P5): the commit of
// what was left uncommitted, the journal, the new wiki built as a copy
// under .zone/format-stage (each space's files, their links rewritten,
// checked against the old head; the new .zone state files; then each
// space's git repository with its first commit, which the state files
// then name) and its check. Until P5 nothing live changes but P1's
// commit: a stop (a signal, --max-time, an error) removes the stage and
// the journal and exits 4. The switch that puts the stage in place is
// formatswitch.go's.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/reformat"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// formatStopped: why a run stopped before the switch (exit 4), a word
// and a text, as a refusal is said: "stopped: WORD: text".
type formatStopped struct{ word, text string }

func (s formatStopped) Error() string { return s.word + ": " + s.text }

// formatStop: a formatStopped of word, its text as format and args say.
func formatStop(word, format string, args ...any) error {
	return formatStopped{word, fmt.Sprintf(format, args...)}
}

// formatJournal: the format's journal (.zone/format-journal.json, design-6c 4),
// written whole at each step.
type formatJournal struct {
	From    int    `json:"from"`
	To      int    `json:"to"`
	Step    string `json:"step"`
	At      int64  `json:"at"` // fixed at the first write: every first commit's date, so a second stage makes the same shas
	Head    string `json:"head"`
	Version string `json:"version"`
	// Renames: the switch's renames (switchRenames), listed at P5
	// before the guard, which the next run takes on.
	Renames []formatRename `json:"renames,omitempty"`
	// Loose: the sources of those renames that hold no file of the
	// wiki's or of .zone (looseEntries), listed with them: one gone
	// since is passed over (switchRename).
	Loose []string `json:"loose,omitempty"`
	// Passed: those of Loose the switch found gone and passed over,
	// written before it went on: what is at such a path afterwards is a
	// later rename's or somebody's, never the old entry.
	Passed []string `json:"passed,omitempty"`
	// Shas: each staged repository's first commit by its key, listed
	// with the renames, for the list of the repositories Zonewiki made
	// (switchedRepos), which the next run writes the same.
	Shas map[string]string `json:"shas,omitempty"`
	// Sums: each staged entry of .zone by its name there, the sum of what
	// it holds (stateSums), listed with the renames: what checkSwitched
	// tells it by from anything else at its place.
	Sums map[string]string `json:"sums,omitempty"`
}

// formatStaged: what the stage made and verified: each space's
// repository's first commit by its key, the old .zone's files that go
// to the archive alone, and what the summary says of it.
type formatStaged struct {
	journal        formatJournal
	firstShas      map[string]string
	archive        []string
	linksRewritten int
	linksLeft      []formatLinkLeft
	linksOut       []string
	watchesDropped int
	report         reformat.StateReport
}

// formatLinkLeft: a link the rewrite left as written, as --json says it.
type formatLinkLeft struct {
	Page string `json:"page"`
	Link string `json:"link"`
}

// formatLinksShown: how many left links the summary names.
const formatLinksShown = 50

// stageDir: the stage's folder (.zone/format-stage: new/<key> each space's
// repository, state/ the new .zone's files, root/ the old format file),
// or a path in it.
func (r *formatRun) stageDir(parts ...string) string {
	return filepath.Join(append([]string{store.StateDirIn(r.data), store.FormatStageDirName}, parts...)...)
}

// journalPath: the format's journal.
func (r *formatRun) journalPath() string {
	return filepath.Join(store.StateDirIn(r.data), store.FormatJournalName)
}

// runStage: the stage, once nothing refuses, under the settings lock,
// then the readers check on what it wrote (checkReaders: a dry run's
// exit, a real run's stop where they don't stay), then the switch; its
// exit code. A signal before the switch removes the
// stage and exits 4, in it lets it finish (onSignal); a stop (stage's
// error) before the switch removes the stage, exit 4.
func (r *formatRun) runStage() int {
	done := r.onSignal()
	defer done()
	staged, err := r.stage()
	if err != nil {
		return r.stopped(err)
	}
	r.checkReaders()
	if r.dryRun {
		r.unstage()
		r.sayRun("dry-run", staged)
		return r.readersExit()
	}
	if err := r.readersStop(); err != nil {
		return r.stopped(err)
	}
	return r.switchFromStage(staged, staged.journal)
}

// onSignal: SIGTERM, SIGINT and SIGHUP (where not ignored, as nohup does)
// taken for the run (onInterruptExit; r.stop its stop): before the
// switch they remove the stage and exit 4; once switching is set (under
// the stage's write lock, before the guard) the switch is finished
// first and the run ends as it would. What it returns ends the watch.
func (r *formatRun) onSignal() func() {
	waiting := func() {
		if r.committingLeft.Load() {
			fmt.Fprintln(r.stderr, "stopping: waiting for the commit of the files left uncommitted…")
		}
	}
	sigs := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // nohup's run goes on once the ssh closes
		sigs = append(sigs, syscall.SIGHUP)
	}
	stop, done := onInterruptExit(formatExitStaged, waiting, func() {
		if r.switching.Load() {
			fmt.Fprintln(r.stderr, "zonewiki format: a signal in the switch: finishing the switch first, which is renames alone…")
			select {} // the run ends when the switch does
		}
		fmt.Fprintln(r.stderr, "stopped: signal: the format was stopped before the switch: "+r.unstageSaid()+", "+r.asWas())
	}, sigs...)
	r.stop = stop
	return done
}

// unstageSaid: unstage, and what it did as a stop says it: the stage
// removed, or left at its path, which can be removed by hand.
func (r *formatRun) unstageSaid() string {
	if r.unstage() {
		return "the stage is removed"
	}
	return "the stage " + r.stageDir() + " is left: remove it by hand"
}

// unstage: the stage and the journal removed, so the wiki is as it was
// (but for P1's commit); what can't be removed said, and false then.
func (r *formatRun) unstage() (removed bool) {
	removed = true
	if err := r.sys.removeAll(r.stageDir()); err != nil {
		fmt.Fprintf(r.stderr, "zonewiki format: the stage %s can't be removed (%v): remove it by hand\n", r.stageDir(), err)
		removed = false
	}
	if err := os.Remove(r.journalPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(r.stderr, "zonewiki format: the journal %s can't be removed (%v): remove it by hand\n", r.journalPath(), err)
		removed = false
	}
	return removed
}

// going: nil where the run may take its next step; a stop where it was
// stopped, its time (--max-time) is up, or a test stops it at step.
func (r *formatRun) going(step string) error {
	if err := atomicfile.Fault("format", step); err != nil {
		return formatStop("fault", "%v", err)
	}
	switch {
	case r.stop.ctx.Err() != nil:
		return formatStop("signal", "stopped at %s", step)
	case r.maxTime > 0 && time.Since(r.started) > r.maxTime:
		return formatStop("max-time", "the run took longer than %v (at %s)", r.maxTime, step)
	case r.atStep != nil:
		return r.atStep(step)
	}
	return nil
}

// writing: write run with stop.running held, so that a signal's cleanup
// never runs beside it (onInterruptExit); a stop where one came first.
func (r *formatRun) writing(write func() error) error {
	r.stop.running.Lock()
	defer r.stop.running.Unlock()
	if r.stop.ctx.Err() != nil {
		return formatStop("signal", "stopped")
	}
	return write()
}

// git: git in the repository of dir, its environment added, stopped with
// the run (transferGit).
func (r *formatRun) git(dir string, env []string, args ...string) store.GitResult {
	return transferGit(r.stop, gitrepo.Repo{Dir: dir, Env: env, Sync: r.sync}, args...)
}

// stage: P1 to P5: what it made and verified, or why it stopped.
func (r *formatRun) stage() (*formatStaged, error) {
	if err := r.going("leftovers"); err != nil {
		return nil, err
	}
	tasksLeft, err := r.commitLeftovers()
	if err != nil {
		return nil, err
	}
	head, files, err := r.headFiles()
	if err != nil {
		return nil, err
	}
	if err := r.going("journal"); err != nil {
		return nil, err
	}
	j, err := r.writeJournal(head)
	if err != nil {
		return nil, err
	}
	if err := r.going("files"); err != nil {
		return nil, err
	}
	staged := &formatStaged{journal: j}
	if err := r.stageFiles(files, staged); err != nil {
		return nil, err
	}
	in := reformat.StateIn{Plan: r.plan, Old: os.DirFS(store.StateDirIn(r.data)), Now: time.Now(), OldHead: head, LeftoversTouchedTasks: tasksLeft}
	if err := r.stageRest(files, in, j.At, staged); err != nil {
		return nil, err
	}
	return staged, r.going("verified")
}

// stageRest: once files are staged (P3), what is made of them: they are
// checked against the old head's (checkStagedFiles), the new .zone is
// staged, then the repositories are made, whose first commits the staged
// .zone then names (bindFirstShas), and checked (P5, verify). The .zone
// comes before the repositories, so that what still has to change on the
// staged wiki can, and is in the first commits.
func (r *formatRun) stageRest(files []string, in reformat.StateIn, at int64, staged *formatStaged) error {
	if err := r.going("state"); err != nil {
		return err
	}
	held, err := r.checkStagedFiles(files)
	if err != nil {
		return err
	}
	if err := r.stageState(in, staged); err != nil {
		return err
	}
	if err := r.going("repos"); err != nil {
		return err
	}
	if staged.firstShas, err = r.stageRepos(at); err != nil {
		return err
	}
	if err := r.going("shas"); err != nil {
		return err
	}
	if err := r.bindFirstShas(staged.firstShas); err != nil {
		return err
	}
	if err := r.stageLastChange(files, staged.firstShas); err != nil {
		return err
	}
	if err := r.going("verify"); err != nil {
		return err
	}
	return r.verify(held)
}

// commitLeftovers: P1: what is uncommitted in the old repository
// committed, one commit (commitwords.SavedBeforeFormat), so that its head
// holds every file the plan lays out; a dry run commits nothing (it
// stages the files as they are, which are the same). Where nothing is, the
// old repository is synced all the same: a run before may have committed it
// and failed at the sync. Whether a task file is among them: the first start
// checks them all then.
func (r *formatRun) commitLeftovers() (tasks bool, err error) {
	if err := r.writing(func() error { history.ExcludeState(r.data); return nil }); err != nil { // as the start does before its own: .zone's files never into the history
		return false, err
	}
	left, err := r.uncommitted()
	if err != nil {
		return false, err
	}
	if i := slices.IndexFunc(left, func(p string) bool { return strings.HasPrefix(p, people.StateDirName+"/") }); i >= 0 { // the exclude not written (history.ExcludeState says nothing of it): fail closed
		return false, formatStop("state", "%s is left uncommitted and not ignored: .zone's files never go into the history (their exclude rule, which a start writes, is missing)", left[i])
	}
	tasks = slices.ContainsFunc(left, tasksyntax.IsTaskFile)
	if r.dryRun {
		return tasks, nil
	}
	if len(left) == 0 {
		return false, r.writing(r.syncOld)
	}
	return tasks, r.writing(func() error { return r.commitLeft(len(left)) })
}

// commitLeft: P1's commit of the n files left uncommitted, its git let
// finish (a signal waits for it, writing) rather than killed in the live
// repository, where it would leave .git/index.lock behind.
func (r *formatRun) commitLeft(n int) error {
	r.committingLeft.Store(true)
	defer r.committingLeft.Store(false)
	repo := gitrepo.Repo{Dir: r.data, Env: store.ZonewikiCommitter(time.Now().Unix()), Sync: r.sync}
	for _, args := range [][]string{{"add", "-A", "--", "."}, {"commit", "-q", "--no-verify", "-m", commitwords.SavedBeforeFormat.Say(strconv.Itoa(n))}} {
		if res := repo.Run(context.Background(), gitrepo.Call{Timeout: transferTimeout}, args...); res.Code != 0 {
			return formatStop("git", "the files left uncommitted can't be committed (git %s): %s", args[0], strings.TrimSpace(res.Stderr+" "+res.Stdout))
		}
	}
	r.committedLeft = true
	return r.syncOld()
}

// syncOld: the old repository whole on disk: a run stopped before the
// switch leaves it the wiki's.
func (r *formatRun) syncOld() error {
	if err := (gitrepo.Repo{Dir: r.data, Sync: r.sync}).SyncWhole(); err != nil {
		return formatStop("state", "the wiki's repository, which holds what was left uncommitted, can't be synced to disk: %v", err)
	}
	return nil
}

// asWas: what a run stopped before the switch leaves: the wiki as it
// was, and P1's commit where it made one.
func (r *formatRun) asWas() string {
	if r.committedLeft {
		return "the wiki is as it was, plus one commit of the files left uncommitted"
	}
	return "the wiki is as it was"
}

// oldHead: the sha of the old repository's head.
func (r *formatRun) oldHead() (string, error) {
	res := r.git(r.data, nil, "rev-parse", "--verify", "-q", "HEAD")
	head := strings.TrimSpace(res.Stdout)
	if res.Code != 0 || head == "" {
		return "", formatStop("git", "the wiki's repository has no head: %s", strings.TrimSpace(res.Stderr))
	}
	return head, nil
}

// headFiles: the old head's sha and the files the stage lays out: the
// head's (git ls-tree, P1's commit in it), which are those the plan was
// made of (checkPlanned), a dry run's the files as they
// are (rels, from git ls-files), which P1 would commit. Never the
// stage's own walk: what verify checks the stage against.
func (r *formatRun) headFiles() (string, []string, error) {
	head, err := r.oldHead()
	if err != nil || r.dryRun {
		return head, r.rels, err
	}
	res := r.git(r.data, nil, "ls-tree", "-r", "-z", "--name-only", "--full-tree", head)
	if res.Code != 0 {
		return "", nil, formatStop("git", "the files of the wiki's head can't be listed: %s", strings.TrimSpace(res.Stderr))
	}
	files := strings.Split(strings.TrimSuffix(res.Stdout, "\x00"), "\x00")
	files = slices.DeleteFunc(files, func(rel string) bool { return rel == "" })
	return head, files, r.checkPlanned(files)
}

// writeJournal: P2: the journal says stage, from the format the wiki is in
// (r.format), its at kept from a journal a
// stage cut off left (the same first commits, the same shas), else now;
// a leftover stage removed.
func (r *formatRun) writeJournal(head string) (formatJournal, error) {
	j := formatJournal{From: r.format, To: store.ReposFormat, Step: store.FormatJournalStage, At: time.Now().Unix(), Head: head, Version: store.Version}
	if b, err := os.ReadFile(r.journalPath()); err == nil {
		var was formatJournal
		if json.Unmarshal(b, &was) == nil && was.Step == store.FormatJournalStage && was.At > 0 {
			j.At = was.At
		}
	}
	b, err := json.Marshal(j)
	if err != nil {
		return j, err
	}
	return j, r.writing(func() error {
		if err := os.RemoveAll(r.stageDir()); err != nil {
			return formatStop("stage", "the stage a run before left can't be removed (%v)", err)
		}
		if err := atomicfile.WriteDurable(r.journalPath(), string(b)+"\n", 0o666); err != nil {
			return formatStop("stage", "the journal can't be written (%v)", err)
		}
		return nil
	})
}

// formatStaysOut: the old head's files no space's repository takes,
// though the plan places them: the old root's format file
// (store.OldFormatFileName; O8: in no repo), kept in the archive's tree.
func formatStaysOut(rel string) bool { return rel == store.OldFormatFileName }

// stageFiles: P3: each of files the plan places copied to its place in
// the stage (new/<key>/<rest>), a page's links rewritten (reformat.Text),
// a task file's texts and a registry's addresses (reformat.TasksFile), a
// link copied as the link it is; an orphan's left to the archive.
func (r *formatRun) stageFiles(files []string, staged *formatStaged) error {
	for i, rel := range files {
		to, ok := r.plan.Moved(rel)
		if !ok || formatStaysOut(rel) {
			continue
		}
		if i%1000 == 999 {
			if err := r.going("files"); err != nil {
				return err
			}
			fmt.Fprintf(r.stderr, "format: stage: %d of %d files\n", i+1, len(files))
		}
		if err := r.writing(func() error { return r.stageFile(rel, to, staged) }); err != nil {
			return err
		}
	}
	return r.findLinksOut(files, staged)
}

// findLinksOut: the links among files, once all are staged, that lead out
// of their space's folder in the stage or to nothing in it
// (staged.linksOut): a space's folder is a repository of its own, so what
// a link reached in another space it no longer does.
func (r *formatRun) findLinksOut(files []string, staged *formatStaged) error {
	roots := map[string]string{}
	for _, rel := range files {
		to, ok := r.plan.Moved(rel)
		if !ok || formatStaysOut(rel) {
			continue
		}
		p := r.stageDir("new", filepath.FromSlash(to))
		switch st, err := os.Lstat(p); {
		case err != nil:
			return stageError(rel, err)
		case st.Mode()&fs.ModeSymlink == 0:
			continue
		}
		i := slices.IndexFunc(r.plan.Spaces, func(sp reformat.Space) bool { return strings.HasPrefix(to, sp.Key+"/") })
		if i < 0 {
			return formatStop("stage", "%s is staged as %s, in no space's folder", rel, to)
		}
		key := r.plan.Spaces[i].Key
		if roots[key] == "" {
			root, err := filepath.EvalSymlinks(r.stageDir("new", filepath.FromSlash(key)))
			if err != nil {
				return stageError(rel, err)
			}
			roots[key] = root
		}
		if linkLeaves(roots[key], p) {
			staged.linksOut = append(staged.linksOut, rel)
		}
	}
	return nil
}

// stageFile: the old rel copied to the new to in the stage, as stageFiles
// says.
func (r *formatRun) stageFile(rel, to string, staged *formatStaged) error {
	from, dst := filepath.Join(r.data, filepath.FromSlash(rel)), r.stageDir("new", filepath.FromSlash(to))
	if err := os.MkdirAll(filepath.Dir(dst), 0o777); err != nil {
		return formatStop("stage", "%v", err)
	}
	st, err := os.Lstat(from)
	if err != nil {
		return formatStop("stage", "%s can't be read (%v)", rel, err)
	}
	if st.Mode()&fs.ModeSymlink != 0 {
		link, err := os.Readlink(from)
		if err == nil {
			err = os.Symlink(link, dst)
		}
		return stageError(rel, err)
	}
	// Its time kept: a file written after its commit is changed since
	// (who changed it isn't known), and the format's first commit holds
	// it as it is staged.
	keepTime := func(err error) error {
		if err == nil {
			err = os.Chtimes(dst, st.ModTime(), st.ModTime())
		}
		return stageError(rel, err)
	}
	page, tasks := formatPage(rel), reformat.IsTasksFile(rel)
	if !page && !tasks {
		return keepTime(copyFormatFile(from, dst, st.Mode().Perm(), r.sync))
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return stageError(rel, err)
	}
	var rep reformat.TextReport
	if page {
		var text string
		text, rep = reformat.Text(r.plan, rel, string(b))
		b = []byte(text)
	} else if b, rep, err = reformat.TasksFile(r.plan, rel, b); err != nil {
		return stageError(rel, err)
	}
	staged.linksRewritten += rep.Rewritten
	for _, link := range rep.Left {
		staged.linksLeft = append(staged.linksLeft, formatLinkLeft{rel, link})
	}
	return keepTime(createFormatFile(dst, b, st.Mode().Perm(), r.sync))
}

// stageError: a stop for err, which staging rel met; nil for nil.
func stageError(rel string, err error) error {
	if err == nil {
		return nil
	}
	return formatStop("stage", "%s can't be staged (%v)", rel, err)
}

// createFormatFile: the new file to, b its content, made here (O_EXCL as
// copyFormatFile): never one staged before, so that two old files the
// plan lays out to one path stop the stage. Synced to disk where sync
// says (Config.Sync): the switch moves it into place by renames alone.
func createFormatFile(to string, b []byte, perm fs.FileMode, sync bool) error {
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = out.Write(b)
	return closeFormatFile(out, err, sync)
}

// closeFormatFile: the staged file f closed, synced first where sync
// says and nothing failed before (err).
func closeFormatFile(f *os.File, err error, sync bool) error {
	if err == nil && sync {
		err = atomicfile.SyncFile(f)
	}
	return errors.Join(err, f.Close())
}

// copyFormatFile: the file from copied to the new file to, mode perm,
// synced as createFormatFile's.
func copyFormatFile(from, to string, perm fs.FileMode, sync bool) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return closeFormatFile(out, err, sync)
}

// formatRepoStop: the format's words for err, why the repository of
// the space key can't be made in the stage (store.RepoMakeError, said
// as before the maker moved to store); any other error as it is.
func formatRepoStop(key string, err error) error {
	var made *store.RepoMakeError
	switch {
	case !errors.As(err, &made):
		return err
	case made.Kind == "folder":
		return formatStop("stage", "%s", made.Err)
	case made.Kind == "init":
		return formatStop("git", "git init in the stage of %s fails: %v", key, made.Cause)
	}
	return formatStop("git", "%s", made.Err)
}

// stageRepos: P4: each row of the spaces table a repository in the stage,
// one with no file too: git init, the exclude rules and a .gitignore
// where it has none (as gitSetup makes them), and one commit of all its
// files by Zonewiki at at (commitwords.SpaceHistoryStarted, its key in
// a trailer, so no two repos share a sha). Its first sha by its key.
func (r *formatRun) stageRepos(at int64) (map[string]string, error) {
	shas := map[string]string{}
	for _, sp := range r.plan.Spaces {
		if err := r.going("repo " + sp.Key); err != nil {
			return nil, err
		}
		dir := r.stageDir("new", filepath.FromSlash(sp.Key))
		sha, err := store.MakeSpaceRepo(dir, sp.Key, at, store.SpaceRepoRun{
			Git:     func(env []string, args ...string) store.GitResult { return r.git(dir, env, args...) },
			Writing: r.writing,
			Sync:    r.sync,
			Ignored: true, // the stage holds the old head's files alone, one .gitignore names among them
		})
		if err != nil {
			return nil, formatRepoStop(sp.Key, err)
		}
		shas[sp.Key] = sha
	}
	return shas, nil
}

// stageState: the new .zone in the stage (state/): the files State
// writes, and every other file of the old .zone byte for byte but those
// it sends to the archive alone and the stage's own or rebuilt ones
// (reformat.StateKept). One State can't carry over stops the run.
func (r *formatRun) stageState(in reformat.StateIn, staged *formatStaged) error {
	out, err := reformat.State(in)
	if err != nil {
		return formatStop("state", "the .zone files can't be carried into the stage (%v): mend that file first", err)
	}
	staged.archive, staged.watchesDropped, staged.report = out.Archive, out.Report.WatchesDropped, out.Report
	if err := r.copyState(out); err != nil {
		var stopped formatStopped
		if errors.As(err, &stopped) {
			return err
		}
		return formatStop("state", "the .zone files can't be copied into the stage (%v)", err)
	}
	for _, name := range slices.Sorted(maps.Keys(out.Write)) {
		if err := r.writing(func() error {
			return writeStateFile(r.stageDir("state", filepath.FromSlash(name)), out.Write[name], r.sync)
		}); err != nil {
			return formatStop("state", "%s can't be written into the stage (%v)", name, err)
		}
	}
	if err := r.writing(func() error { return r.dropEmptied() }); err != nil {
		return formatStop("state", "the folders left empty in the stage can't be removed (%v)", err)
	}
	return nil
}

// dropEmptied: each folder of the stage's state/ that copyState made
// and left empty, everything in the old one (in .zone) gone to
// the archive alone or under a new name, removed, deepest first, so the
// new .zone keeps no empty folder named after what it no longer holds;
// a folder empty in the old .zone too stays.
func (r *formatRun) dropEmptied() error {
	old, state := store.StateDirIn(r.data), r.stageDir("state")
	var dirs []string
	err := filepath.WalkDir(state, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != state {
			dirs = append(dirs, p)
		}
		return err
	})
	for i := len(dirs) - 1; i >= 0 && err == nil; i-- {
		rel, _ := filepath.Rel(state, dirs[i])
		var now, before []os.DirEntry
		if now, err = os.ReadDir(dirs[i]); err != nil || len(now) > 0 {
			continue
		}
		if before, err = os.ReadDir(filepath.Join(old, rel)); err == nil && len(before) > 0 {
			err = os.Remove(dirs[i])
		}
	}
	return err
}

// copyState: each file of the old .zone that State neither writes nor
// archives, and that the stage keeps (walkKeptState), copied into the
// stage's state/, and each folder made there (state/ for .zone itself);
// anything there but a file or a folder an error.
func (r *formatRun) copyState(out reformat.StateOut) error {
	return r.walkKeptState(func(p, name string, d fs.DirEntry) error {
		switch {
		case formatArchived(name, out.Archive):
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case name != "." && !d.IsDir() && !d.Type().IsRegular():
			return fmt.Errorf("%s is no file", p)
		}
		if _, written := out.Write[name]; written {
			return nil
		}
		return r.writing(func() error { return copyStateEntry(p, r.stageDir("state", filepath.FromSlash(name)), d, r.sync) })
	})
}

// walkKeptState: see called for .zone itself (name ".") and each entry
// of the old .zone the stage keeps (reformat.StateKept), its path and
// its slashed name within .zone; a folder not kept skipped whole. The
// walk the stage's copy (copyState) and the disk check (stageNeed) share.
func (r *formatRun) walkKeptState(see func(p, name string, d fs.DirEntry) error) error {
	old := store.StateDirIn(r.data)
	return filepath.WalkDir(old, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(old, p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if rel != "." && !reformat.StateKept(name, d.IsDir()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		return see(p, name, d)
	})
}

// bindFirstShas: the stage's state/ files that name a commit of the old
// history (the watch files, the tasks-checked mark) written anew, naming
// each space's first commit (reformat.BindFirstShas, firstShas by key),
// now that the repositories are made. Owner-only, as writeStateFile's.
func (r *formatRun) bindFirstShas(firstShas map[string]string) error {
	bound, err := reformat.BindFirstShas(r.plan, os.DirFS(r.stageDir("state")), firstShas)
	if err != nil {
		return formatStop("state", "the staged .zone files can't name the spaces' first commits (%v)", err)
	}
	for _, name := range slices.Sorted(maps.Keys(bound)) {
		p := r.stageDir("state", filepath.FromSlash(name))
		if err := r.writing(func() error {
			if err := os.Remove(p); err != nil {
				return err
			}
			return writeStateFile(p, bound[name], r.sync)
		}); err != nil {
			return formatStop("state", "%s can't be written into the stage (%v)", name, err)
		}
	}
	return nil
}

// stageLastChange: the last-change table (reformat.LastChanges: who
// changed each page of files last, from one pass over the old history,
// whose head P1 left and the folder's lock keeps) written into the
// stage's state/, a file a space, bound to the first commit the stage
// gave its repository (firstShas by key); the pass ends at a stop (a signal,
// --max-time), which stops the run.
func (r *formatRun) stageLastChange(files []string, firstShas map[string]string) error {
	if err := r.going("last-change"); err != nil {
		return err
	}
	var pages []string
	for _, rel := range files {
		if formatPage(rel) {
			pages = append(pages, rel)
		}
	}
	var stopped error
	n := 0
	tables, err := reformat.LastChanges(r.plan, pages, firstShas, func(see func(storage.Change) bool) error {
		return store.LogAtRoot(r.data, storage.LogAsk{In: storage.Whole(), Files: true}, func(c storage.Change) bool {
			if n++; n%1000 == 0 {
				if stopped = r.going("last-change"); stopped != nil {
					return false
				}
			}
			return see(c)
		})
	})
	switch {
	case stopped != nil:
		return stopped
	case err != nil:
		return formatStop("git", "who changed the pages last can't be read from the old history (%v)", err)
	}
	for _, name := range slices.Sorted(maps.Keys(tables)) {
		// Its users' names and addresses: for Zonewiki's user alone.
		if err := r.writing(func() error {
			return atomicfile.WriteOwnerOnly(r.stageDir("state", filepath.FromSlash(name)), string(tables[name]))
		}); err != nil {
			return formatStop("state", "%s can't be written into the stage (%v)", name, err)
		}
	}
	return nil
}

// copyStateEntry: the old .zone's file or folder p copied to dst with
// p's mode exactly, whatever the umask, as the live wiki left it (its
// secrets owner-only, usage/counts.json one a host may read): a folder
// made empty, its entries copied after it.
func copyStateEntry(p, dst string, d fs.DirEntry, sync bool) error {
	info, err := d.Info()
	if err != nil {
		return err
	}
	mode := info.Mode().Perm()
	if d.IsDir() {
		err = os.Mkdir(dst, mode)
	} else {
		err = copyFormatFile(p, dst, mode, sync)
	}
	if err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}

// writeStateFile: b written to the new file p of the stage's state/
// (State's), its folders made where copyState made none. Owner-only
// (0o600, new folders 0o700), whatever the umask, as the live wiki keeps
// what State writes: config's and grants' hashes, drafts, watch files.
func writeStateFile(p string, b []byte, sync bool) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return createFormatFile(p, b, 0o600, sync)
}

// formatArchived: name is, or is in, one of archive (State's).
func formatArchived(name string, archive []string) bool {
	return slices.ContainsFunc(archive, func(a string) bool { return name == a || strings.HasPrefix(name, a+"/") })
}

// checkStagedFiles: the files on the stage (new/, by their new paths) are
// exactly those of the old head's files the plan places there (but
// formatStaysOut's), before anything is made of them: one missing or one
// more stops the run. They are what the first commits must hold (verify).
func (r *formatRun) checkStagedFiles(files []string) (map[string]bool, error) {
	want := map[string]bool{}
	for _, rel := range files {
		if to, ok := r.plan.Moved(rel); ok && !formatStaysOut(rel) {
			want[to] = true
		}
	}
	held, err := r.stagedFiles()
	if err != nil {
		return nil, formatStop("verify", "the stage's files can't be listed (%v)", err)
	}
	return held, differingFiles("the stage doesn't hold the old head's files", want, held)
}

// stagedFiles: every file and link in the stage's new/, by its new path;
// none where the wiki has no file.
func (r *formatRun) stagedFiles() (map[string]bool, error) {
	held := map[string]bool{}
	top := r.stageDir("new")
	err := filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == top {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(top, p)
		held[filepath.ToSlash(rel)] = true
		return err
	})
	return held, err
}

// verify: P5: the first commits of the spaces' repositories together hold
// exactly want, the files that were on the stage before the repositories
// (checkStagedFiles), and the .gitignore stageRepos made: a file missing or
// one more stops the run, before anything live changes.
func (r *formatRun) verify(want map[string]bool) error {
	held := map[string]bool{}
	for _, sp := range r.plan.Spaces {
		res := r.git(r.stageDir("new", filepath.FromSlash(sp.Key)), nil, "ls-tree", "-r", "-z", "--name-only", "--full-tree", "HEAD")
		if res.Code != 0 {
			return formatStop("verify", "the files of %s's first commit can't be listed: %s", sp.Key, strings.TrimSpace(res.Stderr))
		}
		for _, f := range strings.Split(strings.TrimSuffix(res.Stdout, "\x00"), "\x00") {
			if rel := path.Join(sp.Key, f); f != "" && (f != ".gitignore" || want[rel]) {
				held[rel] = true
			}
		}
	}
	return differingFiles("the spaces' first commits don't hold the stage's files", want, held)
}

// differingFiles: a stop saying what, with the files of want that held
// lacks and those it has more; nil where they are the same.
func differingFiles(what string, want, held map[string]bool) error {
	lacking := func(in, from map[string]bool) []string {
		return slices.DeleteFunc(slices.Sorted(maps.Keys(from)), func(rel string) bool { return in[rel] })
	}
	missing, more := lacking(held, want), lacking(want, held)
	if len(missing)+len(more) == 0 {
		return nil
	}
	return formatStop("verify", "%s: %d missing (%s), %d more (%s)", what,
		len(missing), strings.Join(firstOfNames(missing), ", "), len(more), strings.Join(firstOfNames(more), ", "))
}

// firstOfNames: the first formatShownMax of names.
func firstOfNames(names []string) []string { return names[:min(len(names), formatShownMax)] }

// stageMain: after the checks, the settings lock held from here to the
// run's end (LockSettingsForFormat: no settings or space's file changes
// under the stage), .zone looked at (seeZone, which the check before the
// switch compares) and then the settings read again under it, then the
// stage.
func (r *formatRun) stageMain(wk *wiki.Wiki) int {
	h, err := wk.Store.LockSettingsForFormat()
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki format: the settings' lock can't be had (%v)\n", err)
		return formatExitFailed
	}
	defer h.Unlock()
	r.refused, r.plan = nil, nil
	if r.zone, err = r.seeZone(); err != nil {
		r.refuse("owner", "the .zone files can't be looked at (%v)", err)
		return r.sayRefused()
	}
	r.checkSpaceFiles()
	r.makePlan()
	if len(r.refused) > 0 {
		return r.sayRefused()
	}
	return r.runStage()
}
