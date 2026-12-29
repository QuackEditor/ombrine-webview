package js

import "testing"

func TestNumericPropertyUpdate(t *testing.T) {
	for _, tc := range []struct{ name, script, want string }{
		{"scaleAndMove", `
    function step(p){'use strict';p.v *= 0.5;p.x += p.v;p.y -= p.v}
    let p={x:1,y:2,v:4},log=[];
    for(let i=0;i<80;i++){p.v=4;step(p)}
    log.push(p.x,p.y,p.v);
    p.v=-0;step(p);log.push(Object.is(p.v,-0));
    p.v={valueOf(){log.push("value");return 8}};step(p);
    log.push(p.x,p.y,p.v);
    Object.defineProperty(p,"v",{get(){log.push("read");return 8},set(n){log.push("set"+n)}});
    step(p);log.push(p.x,p.y);
    Object.freeze(p);try{step(p)}catch(e){log.push(e.name)}
    log.join()`, "161,-158,2,true,value,165,-162,4,read,set4,read,read,173,-170,read,set4,read,TypeError"},
		{"results", `
    function step(x,y,z){ let v=z; x.f++; --x.g; let old=x.f--; let now=++x.g; x.f+=x.f; let sum=(x.f+=y.g); x.g*=v; x.g-=1; x.g/=2; return [old,now,sum,x.f,x.g].join() }
    let a={f:3,g:4}, b={g:2};
    for(let i=0;i<60;i++){a.f=3;a.g=4;step(a,b,3)}
    a.f=3;a.g=4;step(a,b,3)`, "4,4,8,8,5.5"},
		{"numeric", `
    function inc(x){return x.n++}
    let o={n:0};for(let i=0;i<60;i++)inc(o);
    o.n=-0;let r=[Object.is(inc(o),-0),o.n];
    o.n=Infinity;r.push(inc(o),o.n);
    o.n=NaN;r.push(inc(o),o.n);
    o.n="2";r.push(inc(o),o.n);
    o.n=3n;r.push(inc(o),o.n,typeof o.n);r.join()`, "true,1,Infinity,Infinity,NaN,NaN,2,3,3,4,bigint"},
		{"setter", `
    function add(x,y){'use strict';return x.n+=y.n}
    let log=[],o={n:1},p={n:2};for(let i=0;i<60;i++)add(o,p);
    o.n=1;
    Object.defineProperty(p,"n",{get(){log.push("right");Object.defineProperty(o,"n",{set(v){log.push("set"+v)},configurable:true});return 4}});
    log.push(add(o,p));
    Object.defineProperty(o,"n",{value:2,writable:false});
    try{add(o,{n:1})}catch(e){log.push(e.name)}
    log.join()`, "right,set5,5,TypeError"},
		{"fallback", `
    let r=[],a={n:1};
    function inc(x){return x.n++}
    for(let i=0;i<30;i++)inc(a);
    a.n={valueOf(){r.push("convert");return 9}};
    r.push(inc(a),a.n);
    Object.defineProperty(a,"n",{get(){r.push("read");return 3},set(n){r.push("write"+n)},configurable:true});
    r.push(inc(a));
    let proto={n:4}, b=Object.create(proto);
    r.push(inc(b),b.n,proto.n);
    let p=new Proxy({n:5},{get(o,k){r.push("get");return o[k]},set(o,k,v){r.push("set"+v);return true}});
    r.push(inc(p));r.join()`, "convert,9,10,read,write4,3,4,5,4,get,set6,5"},
		{"rhs", `
    let calls=0,o={n:1},p={n:2};
    function sub(x,y){return x.n-=y.n}
    function add(x,v){return x.n+=v}
    function call(x,f){return x.n+=f()}
    function shift(x){return x.n+=this.n}
    for(let i=0;i<60;i++){sub(o,p);add(o,2);call(o,()=>0);shift.call(p,o)}
    o.n=3;let r=[shift.call(p,o),sub(o,p),add(o,"7")];
    o.n=4;r.push(call(o,()=>{calls++;o.n=99;return 3}),o.n,calls);
    try{call(o,()=>{throw 'side'})}catch(e){r.push(e)}
    r.join()`, "5,3,37,7,7,1,side"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := New()
			got, err := rt.RunScript("update.js", tc.script)
			if err != nil {
				t.Fatal(err)
			}
			if text := rt.ToGoString(got); text != tc.want {
				t.Fatalf("got %q, want %q", text, tc.want)
			}
		})
	}
}

// Exercise the successful path and a guard miss with live interpreter caches.
func TestNumericPropertyUpdateGuard(t *testing.T) {
	rt := New()
	fn, err := rt.RunScript("update.js", "(function(o){return o.x++})")
	if err != nil {
		t.Fatal(err)
	}
	obj, err := rt.RunScript("initial.js", "({x:4})")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rt.Call(fn, Undefined, obj); err != nil {
		t.Fatal(err)
	}
	fc := fn.obj().fn.code
	if len(fc.code) < 14 || fc.code[2] != opDup || fc.code[3] != opGetProp {
		t.Fatal(fc.disassemble())
	}
	f := frame{code: fc}
	stack := []Value{obj, obj}
	c := fc.code[2:]
	put := &fc.ics[c[10]]
	put.version++
	if n, _ := numericPropertyUpdate(&f, c, stack, 2); n != 0 || stack[1].kind != KindObject || obj.obj().slots[put.slot].num != 5 {
		t.Fatal("write guard changed state")
	}
	put.version--
	if n, p := numericPropertyUpdate(&f, c, stack, 2); n != 12 || p != 0 || stack[1].kind != KindNumber || stack[1].num != 5 || obj.obj().slots[put.slot].num != 6 {
		t.Fatal("postfix hit", n, p, stack[1])
	}
}

func TestQuickPropertyUpdateGuards(t *testing.T) {
	rt := New()
	got, err := rt.RunScript("quick.js", `
    function inc(x){'use strict';x.n++}
    function add(x,y){x.n+=y}
    function dec(x){x.n--}
    let r=[],a={n:1};
    for(let i=0;i<60;i++){inc(a);dec(a);add(a,1)}
    r.push(a.n);a.n="1";inc(a);r.push(a.n);
    add(a,{valueOf(){r.push("value");return 2}});r.push(a.n);
    Object.defineProperty(a,'n',{get(){r.push("read");return 4},set(v){r.push(v)}, configurable:true});
    inc(a);add(a,3);delete a.n;Object.setPrototypeOf(a,{n:9});dec(a);r.push(a.n);
    Object.freeze(a);try{inc(a)}catch(e){r.push(e.name)}
    let p=new Proxy({n:1},{get(t,k){r.push(k);return t[k]},set(t,k,v){r.push(v);return true}});
    inc(p);r.join()`)
	if err != nil {
		t.Fatal(err)
	}
	if text := rt.ToGoString(got); text != "61,2,value,4,read,5,read,7,8,TypeError,n,2" {
		t.Fatal(text)
	}
}

func TestQuickPropertyUpdateSameReceiver(t *testing.T) {
	rt := New()
	fn, err := rt.RunScript("move.js", "(function(p){p.x += p.v})")
	if err != nil {
		t.Fatal(err)
	}
	obj, err := rt.RunScript("point.js", "({x:1,v:2})")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rt.Call(fn, Undefined, obj); err != nil {
		t.Fatal(err)
	}
	fc := fn.obj().fn.code
	if len(fc.code) < 16 || fc.code[2] != opDup || fc.code[6] != opFArgGetProp {
		t.Fatal(fc.disassemble())
	}
	c := fc.code[2:]
	f := frame{code: fc}
	stack := []Value{obj}
	read := &fc.ics[c[8]]
	dst := &obj.obj().slots[fc.ics[c[12]].slot]
	read.version++
	if n := quickPropertyUpdate(obj.obj(), &f, c, stack); n != 0 || dst.num != 3 {
		t.Fatal("stale source cache changed state")
	}
	read.version--
	if n := quickPropertyUpdate(obj.obj(), &f, c, stack); n != 14 || dst.num != 5 {
		t.Fatal("same receiver hit", n, dst.num)
	}
}

func TestThisStoreAndUpdateGuards(t *testing.T) {
	rt := New()
	v, err := rt.RunScript("receiver.js", `
 let log=[],defaults=0;
 class Point {
   constructor(x=++defaults,y=x+1,z=0){this.x=x;this.y=y;this.z=z}
   move(d){this.x+=d;this.y-=d;this.z++;return this}
 }
 for(let i=0;i<100;i++)new Point(i,2,3).move(2);
 let p=new Point(undefined).move(3);
 log.push(defaults,p.x,p.y,p.z,new Point(null,0).x===null);
 Object.defineProperty(Point.prototype,"x",{set(v){log.push("set"+v)},configurable:true});
 let q=new Point(8); log.push(q.y);
 Object.defineProperty(p,"x",{get(){log.push("read");return 2},set(v){log.push("write"+v)}});
 p.move({valueOf(){log.push("convert");return 4}});
 log.push(p.y,p.z);
 Object.freeze(q);
 try{q.move(1)}catch(e){log.push(e.name)}
 log.join()`)
	if err != nil || v.Export() != "1,4,-1,1,true,set8,9,read,convert,write6,convert,-5,2,setNaN,TypeError" {
		t.Fatalf("%v %v", v, err)
	}
}
