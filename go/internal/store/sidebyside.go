// The steps of a start that ask git something of every repository, run
// side by side: a wiki has one for each space and user.

package store

import "sync"

// sideBySide: how many SideBySide runs at once.
const sideBySide = 8

// SideBySide: one(i) for each i below n, a few at once (sideBySide), and
// the error of each at its place, so that a caller says them in order
// whichever ended first (what one logs itself comes as it runs). Every one
// has ended when it returns. For what touches one repository alone; a
// landing goes after another. A panic in one ends the process, as in any
// goroutine.
func SideBySide(n int, one func(i int) error) []error {
	errs := make([]error, n)
	slots := make(chan struct{}, sideBySide)
	var wg sync.WaitGroup
	for i := range n {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			errs[i] = one(i)
		})
	}
	wg.Wait()
	return errs
}
