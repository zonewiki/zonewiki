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

// No more wait than may, in all and of one user's: one more is refused at
// once. Who got a slot or gave up waits no more, and makes room.
func TestSlotsLetSoManyWait(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := NewQueued(2, 2, 3)
		alice, _ := s.Take("alice")
		_, _ = s.Take("bob")
		ctx, away := context.WithCancel(t.Context())
		got := make(chan error, 8)
		wait := func(ctx context.Context, user string, full bool) {
			t.Helper()
			go func() {
				_, err := s.Wait(ctx, user)
				got <- err
			}()
			synctest.Wait()
			if len(got) == 0 && !full {
				return
			}
			if len(got) == 0 {
				t.Fatalf("%s waits, with %d waiting", user, s.waiting.now)
			}
			if err := <-got; !full || !errors.Is(err, ErrFull) {
				t.Fatalf("%s, with %d waiting: %v", user, s.waiting.now, err)
			}
		}
		wait(t.Context(), "alice", false)
		wait(ctx, "alice", false)
		wait(t.Context(), "alice", true)
		wait(ctx, "bob", false)
		wait(t.Context(), "carol", true)
		alice()
		if err := <-got; err != nil { // one of alice's
			t.Fatalf("a slot given back: %v", err)
		}
		wait(ctx, "carol", false)
		away()
		synctest.Wait()
		for range len(got) {
			if err := <-got; !errors.Is(err, context.Canceled) {
				t.Errorf("gone: %v", err)
			}
		}
		if left := s.waiting; left.now > 1 || len(left.byUser) != left.now { // alice's other, if it was not the one that got the slot
			t.Errorf("%d still waiting, by user %v", left.now, left.byUser)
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
