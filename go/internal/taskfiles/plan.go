// This file: a task write planned for a landing another package makes
// (PlanLocked): a move's landing takes the task files whose links it
// re-points with its pages.

package taskfiles

import (
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
)

// TaskLanding: a task write planned (PlanLocked), for a landing the
// caller makes with its own writes: the task files' writes in their
// order, barriers kept (Durable), with what goes along with the tasks
// filed under another owner (Carry) after them; the stamps they rest on;
// Placing, the landing's (the view held while the store places them);
// Settle, called once with what the landing returned (the parse cache
// and the read basis after it); and the ids of the tasks it changes, for
// the commit's trailers (Touched).
type TaskLanding struct {
	Writes  []storage.Write
	Expect  []storage.Expect
	Placing func() (placed func())
	Settle  func(d storage.Landed, err error)
	Touched []string
}

// PlanLocked plans the write of the open tasks and, withClosed, of every
// closed task (as WriteBothLocked does: writeLocked, refused whole where
// user doesn't write in a space whose files it changes), not landing it:
// the caller lands TaskLanding's writes with its own, in one landing
// whose Placing is TaskLanding's, then calls Settle, all under Lock. A
// view held is given back first, as landTasks does. A write that changes
// no file gives no writes.
func (s *Store) PlanLocked(user asker.Asker, active, closed []*Task, withClosed bool) (TaskLanding, error) {
	if err := s.mayWrite(user); err != nil {
		return TaskLanding{}, err
	}
	tl, err := s.writeLocked(user, active, closed, withClosed)
	if err != nil {
		s.Touched()
		return TaskLanding{}, err
	}
	s.Release()
	carried, err := s.carry(tl, s.moved())
	touched := s.Touched()
	if err != nil {
		return TaskLanding{}, err
	}
	return TaskLanding{
		Writes:  append(tl.writes, carried...),
		Expect:  tl.expect,
		Placing: s.placing(tl),
		Settle:  func(d storage.Landed, err error) { s.settle(tl, d, err) },
		Touched: touched,
	}, nil
}
