//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/wiki/wikitest"
)

// eval --sample stopped by a signal (^C, a kill) takes its copy away
// before it ends. Here the command is the test binary again, stopped once
// the copy is a wiki.
func TestEvalSampleCopyGoesWhenStopped(t *testing.T) {
	if sample := os.Getenv("ZONE_EVAL_STOP_TEST"); sample != "" {
		evalStopped(t, sample)
		return
	}
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		sample, tmp := t.TempDir(), t.TempDir()
		if err := os.MkdirAll(filepath.Join(sample, "main"), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sample, "main", "x.md"), []byte("# X\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestEvalSampleCopyGoesWhenStopped$")
		cmd.Env = append(os.Environ(), "ZONE_EVAL_STOP_TEST="+sample, "TMPDIR="+tmp)
		ready, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stuck := time.AfterFunc(time.Minute, func() { _ = cmd.Process.Kill() })
		if n, err := ready.Read(make([]byte, 1)); n != 1 {
			t.Fatalf("no copy made: %v, %v", err, cmd.Wait())
		}
		if made, err := filepath.Glob(filepath.Join(tmp, "zonewiki-eval-*")); err != nil || len(made) != 1 {
			t.Errorf("the copy to stop beside: %v, %v; want one", made, err)
		} else if fi, err := os.Stat(made[0]); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("the folder of the copy: %v, %v; want it its user's alone", fi, err)
		}
		_ = cmd.Process.Signal(sig)
		err = cmd.Wait()
		stuck.Stop()
		if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || exit.ExitCode() != 130 {
			t.Errorf("%v: the command ended %v, want exit 130", sig, err)
		}
		if left, err := filepath.Glob(filepath.Join(tmp, "zonewiki-eval-*")); err != nil || len(left) != 0 {
			t.Errorf("%v: the copy is left: %v, %v", sig, left, err)
		}
	}
}

// evalStopped: eval's copy of sample made, said by a byte on stdout, and
// nothing more until the test stops the process.
func evalStopped(t *testing.T, sample string) {
	t.Helper()
	wk := wikitest.New(t, nil)
	if _, done, err := evalOpen(wk, sample); err != nil {
		done()
		t.Fatal(err)
	}
	_, _ = os.Stdout.WriteString(".")
	time.Sleep(time.Minute)
}
