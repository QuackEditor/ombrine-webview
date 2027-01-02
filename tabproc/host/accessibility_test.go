package host

import (
	"browser/a11y"
	"browser/internal/geom"
	"browser/tabproc/proto"
	"image"
	"strings"
	"testing"
	"time"
)

func axFixture() proto.AX {
	return proto.AX{Session: 1, Epoch: 1, Update: &a11y.Update{Reset: true, Root: 1, Scale: 1, Nodes: []a11y.Node{
		{ID: 1, Role: a11y.RoleRootWebArea, Children: []a11y.NodeID{2}},
		{ID: 2, Parent: 1, Role: a11y.RoleTextField, Name: "Address and search bar", Bounds: geom.RectXYWH(-100, -100, 1000, 1000)},
	}}}
}
func TestAXValidation(t *testing.T) {
	vp := image.Rect(0, 0, 300, 200)
	u, old, root, err := validateAX(axFixture(), nil, 0, 0, vp)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range u.Nodes {
		if n.ID == 2 && (n.Bounds != geom.RectXYWH(0, 0, 300, 200) || n.Name != "Address and search bar") {
			t.Fatalf("unscoped node %+v", n)
		}
	}
	cases := map[string]func(*proto.AX){
		"tiny scale":    func(a *proto.AX) { a.Update.Scale = 1e-300 },
		"unknown child": func(a *proto.AX) { a.Update.Nodes[0].Children = []a11y.NodeID{3} },
		"cycle":         func(a *proto.AX) { a.Update.Nodes[1].Children = []a11y.NodeID{1} },
		"chrome role":   func(a *proto.AX) { a.Update.Nodes[1].Role = a11y.RoleWindow },
		"tree graft":    func(a *proto.AX) { a.Update.Nodes[1].ChildTree = 42 },
		"state":         func(a *proto.AX) { a.Update.Nodes[1].States = 1 << 63 },
		"role":          func(a *proto.AX) { a.Update.Nodes[1].Role = 65535 },
		"focus":         func(a *proto.AX) { a.Update.Focus = 7 },
		"duplicate":     func(a *proto.AX) { a.Update.Nodes = append(a.Update.Nodes, a.Update.Nodes[1]) },
		"parent":        func(a *proto.AX) { a.Update.Nodes[1].Parent = 99 },
		"removal":       func(a *proto.AX) { a.Update.Removed = []a11y.NodeID{99} },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			a := axFixture()
			f(&a)
			if _, _, _, err := validateAX(a, nil, 0, 0, vp); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	delta := proto.AX{Session: 1, Epoch: 1, Update: &a11y.Update{Scale: 1, Nodes: []a11y.Node{{ID: 2, Parent: 99, Role: a11y.RoleButton}}}}
	if _, _, _, err := validateAX(delta, old, root, 1, vp); err == nil {
		t.Fatal("invalid reparent accepted")
	}
	for _, count := range []int{proto.MaxAXDepth + 1, proto.MaxAXNodes + 1} {
		a := axFixture()
		a.Update.Nodes = nil
		for i := 1; i <= count; i++ {
			n := a11y.Node{ID: a11y.NodeID(i), Parent: a11y.NodeID(i - 1), Role: a11y.RoleGeneric}
			if i == 1 {
				n.Role = a11y.RoleRootWebArea
			}
			if i < count {
				n.Children = []a11y.NodeID{a11y.NodeID(i + 1)}
			}
			a.Update.Nodes = append(a.Update.Nodes, n)
		}
		if _, _, _, err := validateAX(a, nil, 0, 0, vp); err == nil {
			t.Fatal("oversized tree accepted")
		}
	}
}

func TestAXMemoryAndEpoch(t *testing.T) {
	a := axFixture()
	_, old, root, err := validateAX(a, nil, 0, 0, image.Rect(0, 0, 300, 200))
	if err != nil {
		t.Fatal(err)
	}
	a.Epoch = 2
	a.Update.Reset = false
	if _, _, _, err := validateAX(a, old, root, 1, image.Rect(0, 0, 300, 200)); err == nil {
		t.Fatal("wrong document epoch")
	}
	a = axFixture()
	for i := 3; i < 800; i++ {
		a.Update.Nodes[0].Children = append(a.Update.Nodes[0].Children, a11y.NodeID(i))
		a.Update.Nodes = append(a.Update.Nodes, a11y.Node{ID: a11y.NodeID(i), Parent: 1, Role: a11y.RoleStaticText, Name: strings.Repeat("x", proto.MaxAXString)})
	}
	if _, _, _, err := validateAX(a, nil, 0, 0, image.Rect(0, 0, 300, 200)); err == nil {
		t.Fatal("memory limit not enforced")
	}
}
func TestAXRate(t *testing.T) {
	s := accessibilityState{}
	now := time.Now()
	for range 4 {
		if !s.allowUpdate(now) {
			t.Fatal("bounded burst rejected")
		}
	}
	if s.allowUpdate(now) {
		t.Fatal("flood accepted")
	}
	if !s.allowUpdate(now.Add(time.Second)) {
		t.Fatal("rate did not recover")
	}
}
