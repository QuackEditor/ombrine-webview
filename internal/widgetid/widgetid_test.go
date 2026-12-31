package widgetid

import (
	"strings"
	"testing"
)

func TestNewLocal(t *testing.T) {
	seen := map[ID]bool{}
	for range 1000 {
		id := NewLocal()
		if !id.Valid() || id.Library() || len(id) != localLen {
			t.Fatalf("bad local ID %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate ID %q", id)
		}
		seen[id] = true
	}
}

func TestFromShortName(t *testing.T) {
	id, ok := FromShortName("rain-or-not")
	if !ok || !id.Valid() || !id.Library() || len(id) != libraryLen || id[0] != 's' {
		t.Fatalf("library ID %q, %v", id, ok)
	}
	if again, _ := FromShortName("rain-or-not"); again != id {
		t.Fatal("library ID not stable")
	}
	if other, _ := FromShortName("rain-or-no"); other == id {
		t.Fatal("two short names share an ID")
	}
	if id.Origin() != "app://"+string(id) {
		t.Fatal(id.Origin())
	}
}

func TestValidShortName(t *testing.T) {
	for _, s := range []string{"abc", "star-miner-2", "a2c", strings.Repeat("a", 30)} {
		if !ValidShortName(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"", "ab", "2ab", "-ab", "ab-", "a--b", "Abc", "a_b", "a.b", "ab c", "é-ab", strings.Repeat("a", 31)} {
		if ValidShortName(s) {
			t.Errorf("%q accepted", s)
		}
		if _, ok := FromShortName(s); ok {
			t.Errorf("%q gave an ID", s)
		}
	}
}

func TestValid(t *testing.T) {
	good := []string{
		"k3vqm7xdprtuwyzbcefghjn4a5",
		"s" + strings.Repeat("a", 32),
		strings.Repeat("2", 26),
	}
	for _, s := range good {
		if !Valid(s) {
			t.Errorf("%q refused", s)
		}
	}
	bad := []string{
		"",
		"k3vqm7xdprtuwyzbcefghjn4a",   // 25
		"k3vqm7xdprtuwyzbcefghjn4a5a", // 27
		"K3vqm7xdprtuwyzbcefghjn4a5",  // upper case
		"k3vqm7xdprtuwyzbcefghjn4a1",  // 1 is not base32
		"k3vqm7xdprtuwyzbcefghjn4a8",
		"k3vqm7xdprtuwyzbcefghjn4a.",
		"t" + strings.Repeat("a", 32), // 33 characters must start with s
		"s" + strings.Repeat("a", 31),
		"k3vqm7xdprtuwyzbcefghjn4a\x00",
		"k3vqm7xdprtuwyzbcefghjn4é",
	}
	for _, s := range bad {
		if Valid(s) {
			t.Errorf("%q accepted", s)
		}
		if _, ok := Parse(s); ok {
			t.Errorf("Parse(%q) accepted", s)
		}
	}
}

func FuzzValid(f *testing.F) {
	f.Add("k3vqm7xdprtuwyzbcefghjn4a5")
	f.Add("s" + strings.Repeat("b", 32))
	f.Fuzz(func(t *testing.T, s string) {
		if !Valid(s) {
			return
		}
		if len(s) != localLen && len(s) != libraryLen || strings.ToLower(s) != s {
			t.Fatalf("accepted %q", s)
		}
	})
}
