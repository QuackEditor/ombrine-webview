package wasm

import (
	"errors"
	"testing"
)

// Recurse with an externref and return it through every frame. Check that
// the extra local starts null before filling it with the argument.
func refRecursion(t testing.TB, cfg Config, typed bool) (*Store, *Func) {
	t.Helper()
	body := []byte{
		1, 1, 0x6f, // local externref
		0x20, 2, 0xd1, 0x04, 0x40, 0x05, 0, 0x0b, // trap if non-null
		0x20, 1, 0x21, 2,
		0x20, 0, 0x04, 0x6f, // if (result externref)
		0x20, 0, 0x41, 1, 0x6b, 0x20, 2, // n-1, local
	}
	if typed {
		body = append(body, 0xd2, 0, 0x14, 0) // ref.func 0, call_ref 0
	} else {
		body = append(body, 0x10, 0)
	}
	body = append(body, 0x05, 0x20, 2, 0x0b, 0x0b)
	m, err := Compile(secModule(
		secSection(1, []byte{1, 0x60, 2, 0x7f, 0x6f, 1, 0x6f}),
		secSection(3, []byte{1, 0}),
		secSection(7, []byte{1, 1, 'f', 0, 0}),
		secSection(10, append([]byte{1, byte(len(body))}, body...)),
	))
	if err != nil {
		t.Fatal(err)
	}
	s := NewStore(cfg)
	inst, err := s.Instantiate(m, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, inst.Export("f").(*Func)
}

func TestRefRecursion(t *testing.T) {
	for _, typed := range []bool{false, true} {
		s, f := refRecursion(t, Config{PollInterval: 7}, typed)
		for _, v := range []any{new(int), nil, new(int)} {
			res, err := f.Call(ValueI32(400), ValueExternRef(v))
			if err != nil || res[0].Ref != v {
				t.Fatalf("typed=%v: got %v, %v, want %v", typed, res, err, v)
			}
			for i, r := range s.refs {
				if r != nil {
					t.Fatalf("reference retained at %d", i)
				}
			}
		}
	}
}

func TestRefRecursionInterrupted(t *testing.T) {
	// Warm the stacks so the second call reaches the poll without growing
	// them. On abort, even frames entered entirely in fast must be cleared.
	stop := errors.New("stop")
	interrupt := false
	s, f := refRecursion(t, Config{PollInterval: 32, Poll: func() error {
		if interrupt {
			return stop
		}
		return nil
	}}, true)
	if _, err := f.Call(ValueI32(64), ValueExternRef(nil)); err != nil {
		t.Fatal(err)
	}
	interrupt = true
	if _, err := f.Call(ValueI32(64), ValueExternRef(new(int))); err != stop {
		t.Fatalf("got %v, want poll interruption", err)
	}
	for i, r := range s.refs {
		if r != nil {
			t.Fatalf("reference retained after interruption at %d", i)
		}
	}
}

func BenchmarkInterpreterCalls(b *testing.B) {
	for _, name := range []string{"direct", "call_ref", "fib"} {
		b.Run(name, func(b *testing.B) {
			var f *Func
			args := []Value{ValueI32(400), ValueExternRef(new(int))}
			if name == "fib" {
				_, inst := smokeInstance(b, Config{})
				f = inst.Export("fib").(*Func)
				args = []Value{ValueI32(14)}
			} else {
				_, f = refRecursion(b, Config{}, name == "call_ref")
			}
			for b.Loop() {
				if _, err := f.Call(args...); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
