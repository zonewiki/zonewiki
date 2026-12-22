// What the log was told already (Said), for a failure that lasts longer
// than the request that met it.

package oplog

import "sync"

// Said: what the log was last told of things that may go on failing (a
// store that can't be read, asked at every request), so that each failure
// is logged once per cause: again when its cause changes, or once it
// answered in between. In memory; the zero Said has said nothing.
type Said struct {
	mu   sync.Mutex
	last map[string]map[string]string // of → what was asked of it → the last line
}

// Failed: of couldn't answer what (the kind of question, as one kind may
// answer where another fails), logged with line, which holds the cause,
// but where the log has it: it is the last line said of it for what, or for
// another kind that hasn't answered since.
func (s *Said) Failed(of, what, line string) {
	s.mu.Lock()
	was := s.last[of]
	said := false
	for _, l := range was {
		said = said || l == line
	}
	if was == nil {
		if s.last == nil {
			s.last = map[string]map[string]string{}
		}
		was = map[string]string{}
		s.last[of] = was
	}
	was[what] = line
	s.mu.Unlock()
	if !said {
		Logf("%s", line)
	}
}

// Answered: of answered what: its next failure is logged, the same cause's
// too, whichever kind meets it: a cause it failed by is over for the other
// kinds that met it.
func (s *Said) Answered(of, what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.last[of]
	line, failed := was[what]
	if !failed {
		return
	}
	for kind, l := range was {
		if l == line {
			delete(was, kind)
		}
	}
}
