// How long what failed waits before it is tried again, the same for all
// that is tried again by itself: the idle saves (wiki's idlesaves.go) and
// the histories the pages' last commits are read from (pages'
// lastchangeagain.go).

package shared

import "time"

// retryFirst: the wait after a first failure; retryMost: the longest.
const (
	retryFirst = time.Minute
	retryMost  = time.Hour
)

// RetryWait: the wait after one more failure, wait the one before it (0:
// none, this is the first): a minute, then twice as long each time, up to
// an hour.
// Open to pages and the wiki as a pure function.
//
//zone:door pages wiki
func RetryWait(wait time.Duration) time.Duration {
	return min(max(2*wait, retryFirst), retryMost)
}
