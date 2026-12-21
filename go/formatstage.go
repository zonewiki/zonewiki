// zonewiki format's stage (design-6c section 4, P1 to P5): the commit of
// what was left uncommitted, the journal, the new wiki built as a copy
// under .zone/format (each space's files, their links rewritten, as a git
// repository with its first commit; the new .zone state files) and its
// check against the old head. Until P5 nothing live changes but P1's
// commit: a stop (a signal, --max-time, an error) removes the stage and
// the journal and exits 4. The switch that puts the stage in place is
// 6c3b's; until it is built a real run removes the stage it verified.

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

// formatJournal: the format's journal (.zone/format.json, design-6c 4),
// written whole at each step.
type formatJournal struct {
	From    int    `json:"from"`
	To      int    `json:"to"`
	Step    string `json:"step"`
	At      int64  `json:"at"` // fixed at the first write: every first commit's date, so a second stage makes the same shas
	Head    string `json:"head"`
	Version string `json:"version"`
	// Renames: the switch's renames (switchRenames), listed at P5
	// before the tombstone, which the next run takes on.
	Renames []formatRename `json:"renames,omitempty"`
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

// stageDir: the stage's folder (.zone/format: new/<key> each space's
// repository, state/ the new .zone's files), or a path in it.
func (r *formatRun) stageDir(parts ...string) string {
	return filepath.Join(append([]string{store.StateDirIn(r.data), store.FormatStageDirName}, parts...)...)
}

// journalPath: the format's journal.
func (r *formatRun) journalPath() string {
	return filepath.Join(store.StateDirIn(r.data), store.FormatJournalName)
}

// runStage: the stage, once nothing refuses, under the settings lock,
// then the switch; its exit code. A signal before the switch removes the
// stage and exits 4, in it lets it finish (onSignal); a stop (stage's
// error) before the switch removes the stage, exit 4.
func (r *formatRun) runStage() int {
	done := r.onSignal()
	defer done()
	staged, err := r.stage()
	if err != nil {
		return r.stopped(err)
	}
	if r.dryRun {
		r.unstage()
		r.sayRun("dry-run", staged)
		return 0
	}
	return r.switchFromStage(staged, staged.journal)
}

// onSignal: SIGTERM, SIGINT and SIGHUP (where not ignored, as nohup does)
// taken for the run (onInterruptExit; r.stop its stop): before the
// switch they remove the stage and exit 4; once switching is set (under
// the stage's write lock, with the tombstone) the switch is finished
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

// zonewikiCommitter: the environment of a commit the format makes: by
// Zonewiki's own (as setCommitter's), at the journal's at.
func zonewikiCommitter(at int64) []string {
	date := strconv.FormatInt(at, 10) + " +0000"
	return []string{"GIT_AUTHOR_NAME=" + store.AppName, "GIT_AUTHOR_EMAIL=zonewiki@localhost", "GIT_COMMITTER_NAME=" + store.AppName,
		"GIT_COMMITTER_EMAIL=zonewiki@localhost", "GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}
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
	if err := r.going("repos"); err != nil {
		return nil, err
	}
	if staged.firstShas, err = r.stageRepos(j.At); err != nil {
		return nil, err
	}
	if err := r.going("state"); err != nil {
		return nil, err
	}
	in := reformat.StateIn{Plan: r.plan, Old: os.DirFS(store.StateDirIn(r.data)), FirstShas: staged.firstShas, Now: time.Now(), OldHead: head, LeftoversTouchedTasks: tasksLeft}
	if err := r.stageState(in, staged); err != nil {
		return nil, err
	}
	if err := r.stageLastChange(files, staged.firstShas); err != nil {
		return nil, err
	}
	if err := r.going("verify"); err != nil {
		return nil, err
	}
	if err := r.verify(files); err != nil {
		return nil, err
	}
	return staged, r.going("verified")
}

// commitLeftovers: P1: what is uncommitted in the old repository
// committed, one commit (commitwords.SavedBeforeFormat), so that its head
// holds every file the plan lays out; a dry run commits nothing (it
// stages the files as they are, which are the same). Whether a task file
// is among them: the first start checks them all then.
func (r *formatRun) commitLeftovers() (tasks bool, err error) {
	if err := r.writing(func() error { history.ExcludeState(r.data); return nil }); err != nil { // as the start does before its own: .zone's files never into the history
		return false, err
	}
	res := r.git(r.data, nil, "status", "--porcelain", "-z", "--untracked-files=all", "--no-renames")
	if res.Code != 0 {
		return false, formatStop("git", "git status fails in the wiki: %s", strings.TrimSpace(res.Stderr))
	}
	var left []string
	for _, entry := range strings.Split(res.Stdout, "\x00") {
		if len(entry) > 3 {
			left = append(left, entry[3:])
		}
	}
	if i := slices.IndexFunc(left, func(p string) bool { return strings.HasPrefix(p, people.StateDirName+"/") }); i >= 0 { // the exclude not written (history.ExcludeState says nothing of it): fail closed
		return false, formatStop("state", "%s is left uncommitted and not ignored: .zone's files never go into the history (their exclude rule, which a start writes, is missing)", left[i])
	}
	tasks = slices.ContainsFunc(left, tasksyntax.IsTaskFile)
	if len(left) == 0 || r.dryRun {
		return tasks, nil
	}
	return tasks, r.writing(func() error { return r.commitLeft(len(left)) })
}

// commitLeft: P1's commit of the n files left uncommitted, its git let
// finish (a signal waits for it, writing) rather than killed in the live
// repository, where it would leave .git/index.lock behind.
func (r *formatRun) commitLeft(n int) error {
	r.committingLeft.Store(true)
	defer r.committingLeft.Store(false)
	repo := gitrepo.Repo{Dir: r.data, Env: zonewikiCommitter(time.Now().Unix()), Sync: r.sync}
	for _, args := range [][]string{{"add", "-A", "--", "."}, {"commit", "-q", "--no-verify", "-m", commitwords.SavedBeforeFormat.Say(strconv.Itoa(n))}} {
		if res := repo.Run(context.Background(), gitrepo.Call{Timeout: transferTimeout}, args...); res.Code != 0 {
			return formatStop("git", "the files left uncommitted can't be committed (git %s): %s", args[0], strings.TrimSpace(res.Stderr+" "+res.Stdout))
		}
	}
	r.committedLeft = true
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

// headFiles: the old head's sha and the files the stage lays out: the
// head's (git ls-tree, P1's commit in it), a dry run's the files as they
// are (rels, from git ls-files), which P1 would commit. Never the
// stage's own walk: what verify checks the stage against.
func (r *formatRun) headFiles() (string, []string, error) {
	res := r.git(r.data, nil, "rev-parse", "--verify", "-q", "HEAD")
	head := strings.TrimSpace(res.Stdout)
	if res.Code != 0 || head == "" {
		return "", nil, formatStop("git", "the wiki's repository has no head: %s", strings.TrimSpace(res.Stderr))
	}
	if r.dryRun {
		return head, r.rels, nil
	}
	res = r.git(r.data, nil, "ls-tree", "-r", "-z", "--name-only", "--full-tree", head)
	if res.Code != 0 {
		return "", nil, formatStop("git", "the files of the wiki's head can't be listed: %s", strings.TrimSpace(res.Stderr))
	}
	files := strings.Split(strings.TrimSuffix(res.Stdout, "\x00"), "\x00")
	return head, slices.DeleteFunc(files, func(rel string) bool { return rel == "" }), nil
}

// writeJournal: P2: the journal says stage, its at kept from a journal a
// stage cut off left (the same first commits, the same shas), else now;
// a leftover stage removed.
func (r *formatRun) writeJournal(head string) (formatJournal, error) {
	j := formatJournal{From: store.TabsFormat, To: store.ReposFormat, Step: store.FormatJournalStage, At: time.Now().Unix(), Head: head, Version: store.Version}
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
// though the plan places them: the root's format file, the wiki's and
// the tombstone's (O8: in no repo), kept in the archive's tree.
func formatStaysOut(rel string) bool { return rel == store.FormatFileName }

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
		err := r.writing(func() error {
			if err := os.MkdirAll(dir, 0o777); err != nil {
				return err
			}
			gitignore := filepath.Join(dir, ".gitignore")
			if _, err := os.Lstat(gitignore); errors.Is(err, fs.ErrNotExist) {
				return os.WriteFile(gitignore, nil, 0o666)
			}
			return nil
		})
		if err != nil {
			return nil, formatStop("stage", "the folder of %s can't be made (%v)", sp.Key, err)
		}
		if res := r.git(dir, nil, "init", "-q"); res.Code != 0 {
			return nil, formatStop("git", "git init in the stage of %s fails: %s", sp.Key, strings.TrimSpace(res.Stderr))
		}
		if err := r.writing(func() error { history.ExcludeState(dir); return nil }); err != nil {
			return nil, err
		}
		msg := commitwords.SpaceHistoryStarted.Say() + "\n\n" + history.SpaceTrailerKey + ": " + sp.Key
		for _, args := range [][]string{{"config", "user.email", "zonewiki@localhost"}, {"config", "user.name", store.AppName}, {"add", "-A", "--", "."}, {"commit", "-q", "--no-verify", "--allow-empty", "-m", msg}} {
			if res := r.git(dir, zonewikiCommitter(at), args...); res.Code != 0 {
				return nil, formatStop("git", "the repository of %s can't be made (git %s): %s", sp.Key, args[0], strings.TrimSpace(res.Stderr+" "+res.Stdout))
			}
		}
		res := r.git(dir, nil, "rev-parse", "HEAD")
		if res.Code != 0 {
			return nil, formatStop("git", "the first commit of %s can't be read: %s", sp.Key, strings.TrimSpace(res.Stderr))
		}
		shas[sp.Key] = strings.TrimSpace(res.Stdout)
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
		return r.logOld(storage.LogAsk{In: storage.Whole(), Files: true}, func(c storage.Change) bool {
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

// verify: P5: each space's repository's first commit holds exactly the
// files of the old head the plan places there (files, but the orphans and
// formatStaysOut) and the .gitignore stageRepos made: a file missing or
// one more stops the run, before anything live changes.
func (r *formatRun) verify(files []string) error {
	want := map[string]bool{}
	for _, rel := range files {
		if to, ok := r.plan.Moved(rel); ok && !formatStaysOut(rel) {
			want[to] = true
		}
	}
	var missing, more []string
	for _, sp := range r.plan.Spaces {
		res := r.git(r.stageDir("new", filepath.FromSlash(sp.Key)), nil, "ls-tree", "-r", "-z", "--name-only", "--full-tree", "HEAD")
		if res.Code != 0 {
			return formatStop("verify", "the files of %s's first commit can't be listed: %s", sp.Key, strings.TrimSpace(res.Stderr))
		}
		for _, f := range strings.Split(strings.TrimSuffix(res.Stdout, "\x00"), "\x00") {
			if f == "" {
				continue
			}
			rel := path.Join(sp.Key, f)
			switch {
			case want[rel]:
				delete(want, rel)
			case f != ".gitignore":
				more = append(more, rel)
			}
		}
	}
	missing = slices.Sorted(maps.Keys(want))
	if len(missing)+len(more) == 0 {
		return nil
	}
	return formatStop("verify", "the stage doesn't hold the old head's files: %d missing (%s), %d more (%s)",
		len(missing), strings.Join(firstOfNames(missing), ", "), len(more), strings.Join(firstOfNames(more), ", "))
}

// firstOfNames: the first formatShownMax of names.
func firstOfNames(names []string) []string { return names[:min(len(names), formatShownMax)] }

// stageMain: after the checks, the settings lock held from here to the
// run's end (LockSettingsForFormat: no settings or space's file changes
// under the stage), the settings read again under it, then the stage.
func (r *formatRun) stageMain(wk *wiki.Wiki) int {
	h, err := wk.Store.LockSettingsForFormat()
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki format: the settings' lock can't be had (%v)\n", err)
		return formatExitFailed
	}
	defer h.Unlock()
	r.refused, r.plan = nil, nil
	r.logOld = wk.Store.LogKeptWhole
	r.checkSpaceFiles()
	r.makePlan()
	if len(r.refused) > 0 {
		return r.sayRefused()
	}
	return r.runStage()
}
