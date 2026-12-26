package plaintest

import "testing"

// TestAloneStopsAParallelTest: a test that says it runs beside others can't
// take a helper that changes what they share.
func TestAloneStopsAParallelTest(t *testing.T) {
	t.Run("beside others", func(t *testing.T) {
		t.Parallel()
		defer func() {
			if recover() == nil {
				t.Error("Alone let a parallel test go on")
			}
		}()
		Alone(t)
	})
	t.Run("alone", func(t *testing.T) { Alone(t) })
}
