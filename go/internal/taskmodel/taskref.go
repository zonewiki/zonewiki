// A task as a request names it: by its id alone, or one owner's of that id.

package taskmodel

// TaskRef: a task as a request names it: by its id, the first of it, or
// where Copy, Owner's task of that id alone, as two owners may each have one
// (package place reads it from its text and writes it). A Copy of the zero
// Owner, a space there is none of, is no task's.
type TaskRef struct {
	ID    string
	Owner Owner
	Copy  bool
}

// Names: the reference may mean the task id of owner.
func (r TaskRef) Names(id string, owner Owner) bool {
	return r.ID == id && (!r.Copy || r.Owner == owner && owner != Owner{})
}

// TaskRefs: the tasks a read or a write of several is about.
type TaskRefs map[TaskRef]bool

// RefsOf: the tasks ids, each by its id alone.
func RefsOf(ids map[string]bool) TaskRefs {
	refs := TaskRefs{}
	for id := range ids {
		refs[TaskRef{ID: id}] = true
	}
	return refs
}

// Of: those of the references that may mean the task id of owner.
func (rs TaskRefs) Of(id string, owner Owner) (of []TaskRef) {
	for _, r := range [2]TaskRef{{ID: id}, {ID: id, Owner: owner, Copy: true}} {
		if rs[r] && r.Names(id, owner) {
			of = append(of, r)
		}
	}
	return of
}

// Has: one of the references may mean the task id of owner.
func (rs TaskRefs) Has(id string, owner Owner) bool { return len(rs.Of(id, owner)) > 0 }

// Drop takes those off that may mean the task id of owner.
func (rs TaskRefs) Drop(id string, owner Owner) {
	for _, r := range rs.Of(id, owner) {
		delete(rs, r)
	}
}
