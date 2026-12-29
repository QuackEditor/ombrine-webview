package tab

import (
	"testing"

	"browser/tabproc/proto"
)

// A PermState older than the one applied last (a KPermState handled
// after a document's head that carried a newer one) is ignored.
func TestPermStateOrder(t *testing.T) {
	tb := &tab{}
	newer := proto.PermState{Origin: "https://a.example", Notifications: proto.DecisionAllow, Seq: 5}
	older := proto.PermState{Origin: "https://a.example", Notifications: proto.DecisionBlock, Seq: 4}
	tb.permState(newer)
	tb.permState(older)
	if tb.perm.state != newer {
		t.Fatalf("state %+v", tb.perm.state)
	}
	next := proto.PermState{Origin: "https://b.example", Seq: 6}
	tb.permState(next)
	if tb.perm.state != next {
		t.Fatalf("state %+v", tb.perm.state)
	}
}
