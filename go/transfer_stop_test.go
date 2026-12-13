//go:build unix

package main

import (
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
