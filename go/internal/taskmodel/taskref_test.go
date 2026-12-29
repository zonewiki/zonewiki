package taskmodel

import "testing"

// A reference by the id alone may mean any owner's task of it; one that names
// an owner means that one's alone, and no one's where the owner is none.
func TestTaskRefs(t *testing.T) {
	t.Parallel()
	dev, ops := SpaceOwner("dev"), SpaceOwner("ops")
	bare, inDev, nowhere := TaskRef{ID: "x"}, TaskRef{ID: "x", Owner: dev, Copy: true}, TaskRef{ID: "x", Copy: true}
	for _, c := range []struct {
		name           string
		refs           TaskRefs
		dev, ops, none bool
		leftOver       int // references left once dev's x is dropped
	}{
		{name: "by its id", refs: RefsOf(map[string]bool{"x": true}), dev: true, ops: true, none: true},
		{name: "dev's", refs: TaskRefs{inDev: true}, dev: true},
		{name: "a space there is none of", refs: TaskRefs{nowhere: true}, leftOver: 1},
		{name: "both, and another id", refs: TaskRefs{bare: true, inDev: true, {ID: "y"}: true}, dev: true, ops: true, none: true, leftOver: 1},
		{name: "none", refs: RefsOf(nil)},
	} {
		if d, o, n := c.refs.Has("x", dev), c.refs.Has("x", ops), c.refs.Has("x", Owner{}); d != c.dev || o != c.ops || n != c.none {
			t.Errorf("%s: names dev's %v, ops's %v, no owner's %v; want %v, %v, %v", c.name, d, o, n, c.dev, c.ops, c.none)
		}
		if c.refs.Drop("x", dev); len(c.refs) != c.leftOver || c.refs.Has("x", dev) {
			t.Errorf("%s: %v left once dev's is dropped, want %d", c.name, c.refs, c.leftOver)
		}
	}
}
