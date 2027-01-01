// Package slots: how many of a costly piece of work run at once in the
// whole wiki, and how many of them for one user, so that no user keeps the
// others out. It is handed a user's name and knows nothing of the work.
package slots

import (
	"context"
	"errors"
	"sync"
)

// Slots: the work running now, in all and by user, counted in memory only:
// nothing of it is stored, a start begins with none.
type Slots struct {
	mu        sync.Mutex
	all, each int // the most at once, in all and for one user
	taken     int
	byUser    map[string]int
	freed     chan struct{} // closed, and made anew, when a slot is given back
	waiting   *queue        // nil: as many wait as ask
}

// queue: those in Wait now, in all and by user, and the most of them.
type queue struct {
	all, each int
	now       int
	byUser    map[string]int
}

// ErrFull: no slot is free, and as many wait for one as may.
var ErrFull = errors.New("too many wait for a slot")

// New: all slots, at least two; one user has at most half of them, so
// others always find one that a single user can't take.
func New(all int) *Slots {
	all = max(2, all)
	return &Slots{all: all, each: all / 2, byUser: map[string]int{}, freed: make(chan struct{})}
}

// NewQueued: New, where at most waitAll wait at once, waitEach of them one
// user's. For work that strangers ask for: who waits holds a connection.
func NewQueued(all, waitEach, waitAll int) *Slots {
	s := New(all)
	s.waiting = &queue{all: waitAll, each: waitEach, byUser: map[string]int{}}
	return s
}

// Take: a slot for user, and the function that gives it back; ok false:
// none is free for them (no slot taken).
func (s *Slots) Take(user string) (free func(), ok bool) {
	free, _ = s.take(user)
	return free, free != nil
}

// Wait: Take, waiting for a slot while there is none; ctx's error, and no
// slot taken, once it ends; ErrFull at once where no more may wait.
func (s *Slots) Wait(ctx context.Context, user string) (free func(), err error) {
	for waits := false; ; {
		free, freed := s.take(user)
		if free != nil {
			return free, nil
		}
		if !waits {
			if !s.enter(user) {
				return nil, ErrFull
			}
			defer s.leave(user)
			waits = true
		}
		select {
		case <-freed:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// enter: user is counted among those waiting, until leave; false: no more
// may wait.
func (s *Slots) enter(user string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.waiting
	if q == nil {
		return true
	}
	if q.now >= q.all || q.byUser[user] >= q.each {
		return false
	}
	q.now++
	q.byUser[user]++
	return true
}

// leave: one of user's that entered waits no more.
func (s *Slots) leave(user string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.waiting
	if q == nil {
		return
	}
	q.now--
	if q.byUser[user]--; q.byUser[user] == 0 {
		delete(q.byUser, user)
	}
}

// take: a slot for user, or nil and what is closed once one is given back.
func (s *Slots) take(user string) (free func(), freed chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taken >= s.all || s.byUser[user] >= s.each {
		return nil, s.freed
	}
	s.taken++
	s.byUser[user]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.taken--
		if s.byUser[user]--; s.byUser[user] == 0 {
			delete(s.byUser, user)
		}
		close(s.freed)
		s.freed = make(chan struct{})
	}, nil
}
