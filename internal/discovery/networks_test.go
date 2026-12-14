package discovery

import (
	"testing"
	"time"
)

// A released network must stay the same: instances that run different releases
// find each other through it.
func TestReleasedNetworks(t *testing.T) {
	released := map[string]string{"2026-12": "2c896d11b23cb7be"}
	networks, err := Networks()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range networks {
		if released[n.Trained] != n.ID {
			t.Errorf("the network of %s is %s, want %q", n.Trained, n.ID, released[n.Trained])
		}
	}
}

func TestInstancesWithoutACommonNetwork(t *testing.T) {
	w := newTestWorld(t)
	older, newer := testNetwork("older", 16), testNetwork("newer", 16)
	a := w.add("node0.test", older)
	b := w.add("node1.test", newer)
	for _, n := range []*testNode{a, b} {
		w.post(n, "p", "bread")
	}
	w.rounds(5, 10*time.Minute)
	for _, n := range []*testNode{a, b} {
		st, err := n.Stats(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if st.Nodes != 0 || st.Apart != 1 {
			t.Errorf("%s knows %d instances and %d apart", n.Domain, st.Nodes, st.Apart)
		}
	}
}
