package store

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/plaintest"
)

// No more than sideBySide run at once, and that many do; every one has
// ended when the call returns, its error at its own place.
func TestSideBySideRunsAFewAtOnce(t *testing.T) {
	const n = 5 * sideBySide
	var running, ended atomic.Int64
	full, wait := context.WithTimeout(t.Context(), time.Minute)
	defer wait()
	errs := SideBySide(n, func(i int) error {
		defer ended.Add(1)
		defer running.Add(-1)
		switch now := running.Add(1); {
		case now > sideBySide:
			t.Errorf("%d at once", now)
		case now == sideBySide && i < sideBySide:
			wait()
		}
		<-full.Done()
		if i%2 == 1 {
			return errors.New(strings.Repeat("x", i))
		}
		return nil
	})
	if full.Err() != context.Canceled {
		t.Error("never as many at once as may be")
	}
	if ended.Load() != n || len(errs) != n {
		t.Fatalf("%d of %d ended, %d errors", ended.Load(), n, len(errs))
	}
	for i, err := range errs {
		if i%2 == 0 && err != nil || i%2 == 1 && (err == nil || len(err.Error()) != i) {
			t.Errorf("the error at %d: %v", i, err)
		}
	}
}

// The error told is the first repository's in order, though a later one's
// fails sooner.
func TestTheFirstRepositorysErrorIsTold(t *testing.T) {
	m := newMendStart(t)
	later := make(chan struct{})
	err := m.firstRepoError(func(r *repo) error {
		switch r.key {
		case "dev":
			select {
			case <-later:
			case <-time.After(time.Minute):
				t.Error("plans isn't asked beside dev")
			}
			return errors.New("dev's")
		case "plans":
			defer close(later)
			return errors.New("plans'")
		}
		return nil
	})
	if err == nil || err.Error() != "dev's" {
		t.Errorf("told %v, want dev's", err)
	}
}

// Each step of a start that asks every repository asks them side by side.
func TestAStartAsksTheRepositoriesSideBySide(t *testing.T) {
	m := newMendStart(t)
	for _, key := range []string{"dev", "plans"} {
		m.commitSavedLose(key, m.made[key][0])
	}
	m.mendHistories(time.Minute)
	if err := m.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name, git string
		run       func() error
	}{
		{"WikiFolderError", "--is-bare-repository", m.WikiFolderError},
		{"GitSetup", "config", m.GitSetup},
		{"CommitSaved", "status", func() error { m.CommitSaved(); return nil }},
	} {
		met := plaintest.GitsMeet(t, step.git)
		if err := step.run(); err != nil {
			t.Errorf("%s: %v", step.name, err)
		}
		if !met() {
			t.Errorf("%s asks one repository after the other", step.name)
		}
	}
	for _, key := range []string{"dev", "plans"} {
		if entries, status := m.commitSavedEntries(key, m.made[key][0]); entries != commitSavedSays+" M p.md" || status != "" {
			t.Errorf("%s: %s, left %q", key, entries, status)
		}
	}
}
