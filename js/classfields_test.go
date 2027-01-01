package js

import "testing"

// Class fields of base classes run from the constructor's own frame
// (opRunFields) and constant-key fields use the define cache
// (opDefineFieldName): the cases either could get wrong.
func TestClassFieldsInline(t *testing.T) {
	rt := New()
	got := mustRun(t, rt, `
		var log = [];
		class A {
			x = (log.push('x:' + new.target), 1);
			y = this.x + 1;
			#p = 3;
			constructor(a = (log.push('param:' + this.y), 0)) { log.push('body'); }
			get p() { return this.#p; }
		}
		class E {}
		class F extends A { z = this.y + this.p; }
		let sum = 0;
		for (let i = 0; i < 50; i++) { const a = new A(); sum += a.x + a.y + a.p; }
		const f = new F();
		const r = Reflect.construct(A, [], E);
		[log.slice(0, 3).join(','), sum, f.z, Object.getPrototypeOf(r) === E.prototype, r.y,
		 Object.keys(new F()).join()].join('|');
	`)
	if s := got.StringValue(); s != "x:undefined,param:2,body|300|5|true|2|x,y,z" {
		t.Fatal(s)
	}

	// A field initializer that makes the instance non-extensible: the next
	// field must throw, also once the define cache has the transition.
	got = mustRun(t, rt, `
		let freeze = false;
		class B { a = (freeze && Object.preventExtensions(this), 1); b = 2; }
		for (let i = 0; i < 20; i++) new B();
		freeze = true;
		let out;
		try { new B(); out = 'no error'; } catch (e) { out = e instanceof TypeError ? 'TypeError' : String(e); }
		out;
	`)
	if s := got.StringValue(); s != "TypeError" {
		t.Fatal(s)
	}

	// A throwing initializer and a default constructor.
	got = mustRun(t, rt, `
		class C { a = 1; b = (() => { throw new RangeError('b'); })(); }
		class D { q = 7; }
		let m;
		try { new C(); } catch (e) { m = e.message; }
		m + new D().q;
	`)
	if s := got.StringValue(); s != "b7" {
		t.Fatal(s)
	}
}
