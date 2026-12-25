//go:build unix

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
)

// transferStopAlive: the process pid runs (not gone, not a zombie).
func transferStopAlive(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) && !errors.Is(err, os.ErrNotExist)
	}
	_, rest, _ := strings.Cut(string(b), ") ")
	return !strings.HasPrefix(rest, "Z")
}

// An export or import stopped (^C) stops the git it runs before its
// cleanup removes the folder git writes in: git runs in a process group
// of its own (gitrepo), out of the terminal's reach, and went on
// writing, unseen, into the stage being removed. Here the command is the
// test binary again, its git one that starts a sleep and waits on it.
func TestTransferStopsItsGitWhenStopped(t *testing.T) {
	if dir := os.Getenv("ZONE_TRANSFER_STOP_TEST"); dir != "" {
		stop, end := onInterrupt(func() { _ = os.WriteFile(filepath.Join(dir, "cleaned"), nil, 0o666) })
		defer end()
		transferGit(stop, gitrepo.Repo{Dir: dir}, "-c", "alias.wait=!echo $$ > pid; exec sleep 60", "wait")
		return
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTransferStopsItsGitWhenStopped$")
	cmd.Env = append(os.Environ(), "ZONE_TRANSFER_STOP_TEST="+dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := 0
	for deadline := time.Now().Add(30 * time.Second); pid == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(dir, "pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if pid == 0 {
		_ = cmd.Process.Kill()
		t.Fatal("git's sleep didn't start")
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	_ = cmd.Process.Signal(os.Interrupt)
	err := cmd.Wait()
	if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || exit.ExitCode() != 130 {
		t.Errorf("the command ended %v, want exit 130", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cleaned")); err != nil {
		t.Errorf("no cleanup: %v", err)
	}
	for deadline := time.Now().Add(5 * time.Second); transferStopAlive(pid) && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if transferStopAlive(pid) {
		t.Error("git's sleep runs on after the command was stopped")
	}
}

// The stop's cleanup waits for the git that writes the export's own index
// into the folder cleanup removes (unmarkedIndex), which the stop ends.
func TestExportStoppedInItsOwnIndexWaitsForGit(t *testing.T) {
	wk := transferR6Wiki(t)
	transferSpacesGit(t, filepath.Join(wk.Store.Cfg.Data, "dev"), "update-index", "--assume-unchanged", "b.md")
	dir := cutGit(t, `case " $* " in *" update-index "*) echo $$ > "$dir/pid.new"; mv "$dir/pid.new" "$dir/pid"; exec sleep 60;; esac`)
	ctx, cancel := context.WithCancel(t.Context())
	stop, tmp := &transferStop{ctx: ctx}, t.TempDir()
	go func() { _, _ = notInGit(wk, stop, tmp) }() // waits for the exit, which never comes here
	pid := 0
	for deadline := time.Now().Add(30 * time.Second); pid == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(dir, "pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if pid == 0 {
		t.Fatal("git update-index didn't start")
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	cancel()
	stop.running.Lock() // as onInterruptExit before its cleanup
	defer stop.running.Unlock()
	if transferStopAlive(pid) {
		t.Error("git update-index runs on beside the cleanup")
	}
}

// An export stopped while it writes its archive leaves nothing beside the
// target: the half-written file holds everyone's private pages. The file
// archived is a sparse one that takes far longer than the stop.
func TestExportStoppedInItsArchiveLeavesNoHalfOfIt(t *testing.T) {
	if dir := os.Getenv("ZONE_EXPORT_STOP_TEST"); dir != "" {
		tmp := filepath.Join(dir, "tmp")
		r := &exportRun{output: filepath.Join(dir, "w.tar.gz"), tmp: tmp, clone: filepath.Join(tmp, "clone"), repos: []exportRepo{{}}}
		defer r.removeWhenStopped()()
		if err := r.writeArchive(); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	transferSpacesWrite(t, dir, map[string]string{"tmp/clone/big.bin": ""})
	if err := os.Truncate(filepath.Join(dir, "tmp", "clone", "big.bin"), 1<<38); err != nil {
		t.Skipf("no sparse files: %v", err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestExportStoppedInItsArchiveLeavesNoHalfOfIt$")
	cmd.Env = append(os.Environ(), "ZONE_EXPORT_STOP_TEST="+dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	var half []string
	for deadline := time.Now().Add(30 * time.Second); len(half) == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		half, _ = filepath.Glob(filepath.Join(dir, ".w.tar.gz.*"))
	}
	if len(half) == 0 {
		t.Fatal("the export wrote no archive")
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	err := cmd.Wait()
	if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || exit.ExitCode() != 130 {
		t.Errorf("the command ended %v, want exit 130", err)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("left after the stop: %v %v", left, err)
	}
}
