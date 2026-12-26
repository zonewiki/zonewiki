// The throttles that slow a guesser down (Throttle): a client's wrong
// tries of a password, a token or a link, counted per account and in all,
// and how long its next try must wait. The web's server keeps one per
// door (web.Server's loginThrottle, mcpThrottle, welcomeThrottle,
// spaceNameThrottle, reportThrottle); the handlers that check a try ask it (web's
// password.go, login.go, oauth.go …).

package store

import (
	"math"
	"sync"
	"time"
)

// Throttle slows a guesser of passwords (and MCP tokens) down. It counts
// a client's wrong tries for each account they were for (a user's name;
// "" for what names none: the wiki's one password, a token, a link): after
// free failures in a row for one account, each further try for it waits,
// 1 minute, then doubling up to an hour, and a right try clears that
// account's count, no other: signing in as oneself between guesses at
// someone else's password forgets none of them. Beside it the client's
// total over every account, which a right try doesn't clear and which
// drops by one in each leak of time: past totalFree, every try of the
// client waits as above, so guesses sprayed over many names are slowed
// down too. There is no count of an account over all clients: a guesser
// anywhere could lock its owner out. A client quiet for a day is
// forgotten. In memory: a restart forgets.
//
// A try is checked through try, one at a time per client: tries sent at
// once would otherwise all be let in before the first of them counts as a
// failure (a hundred connections, a hundred guesses per wait).
// Open to the doors as a type they are handed or fill.
//
//zone:door
type Throttle struct {
	free, totalFree int
	first, longest  time.Duration
	leak            time.Duration // the time in which a client's total drops by one
	mu              sync.Mutex
	Fails           map[string]failures // by client and account (PairKey)
	Totals          map[string]level    // by client
	Trying          map[string]*clientLock
	swept           time.Time // when the quiet clients were last forgotten
}

// clientLock: one client's tries, one at a time; n: how many hold or wait
// for it.
type clientLock struct {
	sync.Mutex
	n int
}

// Try checks one try of client's for account with check (is the password
// right?): refused unchecked while client must wait for that account (how
// long: wait), else counted as a failure or, right, clearing the
// account's count. client's tries run one after another.
func (t *Throttle) Try(clock interface{ Now() time.Time }, client, account string, check func() bool) (ok bool, wait time.Duration) {
	return t.TryTold(clock, client, account, func() TryOutcome {
		if check() {
			return TryRight
		}
		return TryWrong
	})
}

// TryOutcome: what a try told (TryTold): a wrong guess, a right one, or
// neither (refused for a reason that tells the guesser nothing).
// Open to the doors as a type they are handed or fill.
//
//zone:door
type TryOutcome int

const (
	// TryWrong: a wrong guess, counted as a failure. Open to the doors as a
	// constant.
	//
	//zone:door
	TryWrong TryOutcome = iota
	// TryRight: a right try, which clears the account's count. Open to the
	// doors as a constant.
	//
	//zone:door
	TryRight
	// TryNeither: neither counts nor clears. Open to the doors as a constant.
	//
	//zone:door
	TryNeither
)

// TryTold is Try for a check that may tell neither way (TryNeither): such
// a try leaves the counts as they were. ok: it was right.
func (t *Throttle) TryTold(clock interface{ Now() time.Time }, client, account string, check func() TryOutcome) (ok bool, wait time.Duration) {
	t.mu.Lock()
	if t.Trying == nil {
		t.Trying = map[string]*clientLock{}
	}
	l := t.Trying[client]
	if l == nil {
		l = &clientLock{}
		t.Trying[client] = l
	}
	l.n++
	t.mu.Unlock()
	l.Lock()
	defer func() {
		l.Unlock()
		t.mu.Lock()
		if l.n--; l.n == 0 {
			delete(t.Trying, client)
		}
		t.mu.Unlock()
	}()
	if wait := t.Wait(clock, client, account); wait > 0 {
		return false, wait
	}
	switch check() {
	case TryRight:
		t.Succeeded(client, account)
		return true, 0
	case TryWrong:
		t.Failed(clock, client, account)
	}
	return false, 0
}

type failures struct {
	Count int
	last  time.Time
}

// level: a client's total of wrong tries as it was at its last one (n),
// which drops by one in each leak since (Throttle.Total).
type level struct {
	n    float64
	last time.Time
}

// NewThrottle: a throttle with Zonewiki's numbers: 5 wrong tries free for an
// account and 20 in all, then a minute's wait doubling up to an hour, a
// client's total dropping by one an hour.
// Open to the doors as it asks no Store.
//
//zone:door
func NewThrottle() *Throttle {
	return &Throttle{free: 5, totalFree: 20, first: time.Minute, longest: time.Hour, leak: time.Hour,
		Fails: map[string]failures{}, Totals: map[string]level{}}
}

// PairKey: a client's count for account.
func PairKey(client, account string) string { return client + "\x00" + account }

// Wait is how long client must wait before it may try account again (0:
// now): for the account's count, or for the client's total.
func (t *Throttle) Wait(clock interface{ Now() time.Time }, client, account string) time.Duration {
	t.mu.Lock()
	f, total := t.Fails[PairKey(client, account)], t.Totals[client]
	t.mu.Unlock()
	// The total as whole tries: one less for each full leak (19.98 is 20).
	return max(t.delay(clock, f.Count, t.free, f.last), t.delay(clock, int(math.Ceil(total.n)), t.totalFree, total.last))
}

// delay: the wait after count failures, the last at last, past free.
func (t *Throttle) delay(clock interface{ Now() time.Time }, count, free int, last time.Time) time.Duration {
	if count < free {
		return 0
	}
	d := time.Duration(math.Min(float64(t.first)*math.Pow(2, float64(count-free)), float64(t.longest)))
	return max(0, last.Add(d).Sub(clock.Now()))
}

// Total: client's total at, dropped by one for each leak since its last
// wrong try. The caller holds mu.
func (t *Throttle) Total(client string, at time.Time) float64 {
	l := t.Totals[client]
	return max(0, l.n-float64(at.Sub(l.last))/float64(t.leak))
}

// Failed counts a wrong try of client's for account, in the account's count
// and in the client's total, and now and then forgets the clients quiet for
// a day. It takes mu; Try calls it, after check said no.
func (t *Throttle) Failed(clock interface{ Now() time.Time }, client, account string) {
	n := clock.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	// Now and then, not at every failure: a guesser with many addresses
	// would make each one walk them all.
	if n.Sub(t.swept) >= time.Minute {
		t.swept = n
		for k, f := range t.Fails {
			if n.Sub(f.last) >= 24*time.Hour {
				delete(t.Fails, k)
			}
		}
		for c := range t.Totals {
			if t.Total(c, n) == 0 {
				delete(t.Totals, c)
			}
		}
	}
	key := PairKey(client, account)
	t.Fails[key] = failures{t.Fails[key].Count + 1, n}
	t.Totals[client] = level{t.Total(client, n) + 1, n}
}

// Remembers: some client's wrong tries are still counted (for a day after
// its last one). An account's count is enough to ask: a client's total
// holds no wrong try whose account's count is gone but those a right try
// for that account cleared, its owner's slips, which an exit may forget.
func (t *Throttle) Remembers(clock interface{ Now() time.Time }) bool {
	n := clock.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, f := range t.Fails {
		if n.Sub(f.last) < 24*time.Hour {
			return true
		}
	}
	return false
}

// Succeeded: a right try for account clears client's count for it; the
// client's total stays.
func (t *Throttle) Succeeded(client, account string) {
	t.mu.Lock()
	delete(t.Fails, PairKey(client, account))
	t.mu.Unlock()
}
