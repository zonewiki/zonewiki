package tasks

import "testing"

// What a visitor's index must not learn: a [[task:…]]'s words depend on
// who reads (ForReaders), a [[tasks: …]]'s do not, and only the single
// task is read inside a task's notes (Inline).
func TestTheTaskKindsSayWhoReadsAndWhere(t *testing.T) {
	t.Parallel()
	if (tasksKind{}).ForReaders() || (tasksKind{}).Inline() {
		t.Errorf("tasks: ForReaders %v, Inline %v; want false, false", (tasksKind{}).ForReaders(), (tasksKind{}).Inline())
	}
	if !(taskKind{}).ForReaders() || !(taskKind{}).Inline() {
		t.Errorf("task: ForReaders %v, Inline %v; want true, true", (taskKind{}).ForReaders(), (taskKind{}).Inline())
	}
}
