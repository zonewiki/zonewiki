package slots

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

// Never more at once than there are slots, nor more than half of them one
// user's; one waiting gets the slot given back, or stops as its caller goes
// away, and then holds none.
func TestSlotsHoldTheWikiAndEachUser(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := New(4)
		take := func(user string, want bool) func() {
			t.Helper()
			free, ok := s.Take(user)
			if ok != want {
				t.Fatalf("a slot for %s: %v, want %v (%d taken)", user, ok, want, s.taken)
			}
			return free
		}
		first := take("alice", true)
		take("alice", true)
		take("alice", false)
		bob := take("bob", true)

		ctx, away := context.WithCancel(t.Context())
		waited := make(chan error, 3)
		wait := func(ctx context.Context, user string) {
			go func() {
				_, err := s.Wait(ctx, user)
				waited <- err
			}()
			synctest.Wait()
		}
		wait(ctx, "alice")
		wait(t.Context(), "alice")
		bob() // no slot of alice's: both wait on
		synctest.Wait()
		if len(waited) != 0 {
			t.Fatal("alice has more than half the slots")
		}
		away()
		if err := <-waited; !errors.Is(err, context.Canceled) {
			t.Errorf("the caller gone: %v", err)
		}
		first()
		if err := <-waited; err != nil {
			t.Errorf("a slot given back: %v", err)
		}
		take("bob", true)
		take("bob", true)
		take("carol", false) // four taken
		if s.taken != 4 || len(s.byUser) != 2 {
			t.Errorf("%d taken by %d users, want 4 by 2", s.taken, len(s.byUser))
		}
	})
}

// Where few cores would give one slot, there are two: a user's one leaves
// one for the others.
func TestSlotsAreTwoAtLeast(t *testing.T) {
	t.Parallel()
	s := New(0)
	for _, c := range []struct {
		user string
		want bool
	}{{"alice", true}, {"alice", false}, {"bob", true}, {"carol", false}} {
		if _, ok := s.Take(c.user); ok != c.want {
			t.Errorf("a slot for %s: %v, want %v", c.user, ok, c.want)
		}
	}
}
