package js

import "testing"

func TestOwnDataAt(t *testing.T) {
	// Deleted entries have the empty key, which can also be a live JS name.
	k := StrKey("")
	sym := SymKey(SymIterator)
	sh := &Shape{props: []shapeProp{
		{key: k, flags: pDeleted},
		{key: k},
		{key: sym, flags: pDefault},
		{key: StrKey("lazy"), flags: pLazy | pAccessor},
	}}
	if sh.ownDataAt(-1, k) || sh.ownDataAt(4, k) || sh.ownDataAt(0, k) ||
		!sh.ownDataAt(1, k) || sh.ownDataAt(2, k) || !sh.ownDataAt(2, sym) ||
		sh.ownDataAt(3, StrKey("lazy")) {
		t.Fatal("slot hint must match a live own data descriptor")
	}
}

func TestPolymorphicOwnSlotHint(t *testing.T) {
	v := runProtectorJS(t, New(), `
		function read(a) { return a.x; }
		function here() { return this.x; }
		function chain(a) { return a.obj.x; }
		function local(a) { let b = a.obj; return b.x; }
		function check(o, want) {
			const box = {obj:o};
			if (read(o) !== want || here.call(o) !== want ||
			    chain(box) !== want || local(box) !== want) throw new Error("bad read " + want);
		}
		for (let i = 0; i < 16; ++i) {
			let o = {a:1, x:i};
			o["suffix" + i] = 0;
			check(o, i);
		}
		let calls = 0;
		const proto = { get x() { calls++; return this.a; } };
		let d = Object.create(proto);
		d.a = 37;
		d.x2 = 4;
		Object.defineProperty(d, "x", {value:22, configurable:true});
		check(d, 22);
		delete d.x;
		check(d, 37);
		d = {a:41, x:1};
		for (let j = 0; j < 42; ++j) d["k" + j] = j;
		check(d, 1);
		Object.defineProperty(d, "x", {get() { calls++; return this.a + 1; }});
		check(d, 42);
		delete d.a;
		for (let j = 0; j < 40; ++j) delete d["k" + j];
		d.a = 31;
		check(d, 32);
		check(new Proxy({a:5, x:29}, {get() { calls++; return 17; }}), 17);
		check({}, undefined);
		check(Object.freeze({a:0, x:99}), 99);
		String(calls)
	`)
	if got := v.StringValue(); got != "16" {
		t.Fatalf("got %s accessor/proxy calls, want 16", got)
	}
}

func TestDictionaryWriteHint(t *testing.T) {
	rt := New()
	fn := runProtectorJS(t, rt, `(function put(o,v) { "use strict"; o.x = v; })`)
	a := runProtectorJS(t, rt, `({x:1})`)
	b := runProtectorJS(t, rt, `({x:2})`)
	a.obj().ensureDict()
	b.obj().ensureDict()
	put := func(o Value, n int) {
		t.Helper()
		if _, err := rt.Call(fn, Undefined, o, Int(n)); err != nil {
			t.Fatal(err)
		}
	}
	put(a, 3)
	fc := fn.obj().fn.code
	if len(fc.ics) != 1 || fc.ics[0].shape != a.obj().shape {
		t.Fatal(fc.disassemble())
	}
	put(b, 4)
	// A hint hit leaves the original monomorphic cache in place.
	if fc.ics[0].shape != a.obj().shape || a.obj().slots[0].num != 3 || b.obj().slots[0].num != 4 {
		t.Fatal("expected a direct write to the second dictionary")
	}
}

func TestDictionaryWriteFallback(t *testing.T) {
	got := runProtectorJS(t, New(), `
		function put(o,v) { "use strict"; o.x = v; }
		function dict(o) { delete o.tmp; return o; }
		const a=dict({x:1,tmp:0}), b=dict({x:2,tmp:0});
		const log=[];
		put(a,3);
		put(b,4);
		const other=dict({y:5,x:6,tmp:0});
		put(other,7);
		log.push(other.y,other.x);
		put(a,8);
		Object.defineProperty(b,"x",{set(v){log.push("set"+v)}});
		put(b,9);
		delete b.x;
		Object.setPrototypeOf(b,{set x(v){log.push("proto"+v)}});
		put(b,10);
		Object.freeze(a);
		try { put(a,11); } catch(e) { log.push(e.name); }
		log.push(a.x);
		put(new Proxy(b,{set(t,k,v){log.push(k+v);return true}}),12);
		log.join()
	`)
	if got.StringValue() != "5,7,set9,proto10,TypeError,8,x12" {
		t.Fatal(got)
	}
}
