package js

import "testing"

func TestNumericPowerDispatch(t *testing.T) {
	rt := New()
	v, err := rt.RunScript("power.js", `
function p(x, y) { return x ** y; }
function square(x) { return x ** 2; }
for (const x of [0,-0,NaN,Infinity,-Infinity,-2,1.5,1e-200,1e200]) {
    if (!Object.is(square(x),x*x)) throw "square "+x;
    for (const y of [0,-0,NaN,Infinity,-Infinity,-3,2,0.5,7.5]) {
        if (!Object.is(p(x,y),Math.pow(x,y))) throw "power "+x+" "+y;
    }
}
let log = "";
const lhs = { valueOf(){ log += "x"; return -3; } };
const rhs = { valueOf(){ log += "y"; return 3; } };
if (p(lhs,rhs)!==-27 || log!=="xy") throw "conversion order";
if (p(2n,9n)!==512n) throw "bigint";
try { p(2n, -1n); throw "must throw"; }
catch (e) { if (!(e instanceof RangeError)) throw e; }
try { square(2n); throw "must throw"; }
catch (e) { if (!(e instanceof TypeError)) throw e; }
"ok"`)
	if err != nil || rt.ToGoString(v) != "ok" {
		t.Fatalf("power result %v, error %v", v, err)
	}
}

func TestSquaredDifference(t *testing.T) {
	rt := New()
	v, err := rt.RunScript("distance.js", `
 function distance(x,y){ return (x-y)**2 }
 function cube(x,y){ return (x-y)**3 }
 function sum(x,y){ return (x-y)+2 }
 let nums=[0,-0,NaN,Infinity,-Infinity,-2,1.5,1e-160,1e200];
 for (const x of nums) for (const y of nums) {
   const d=x-y;
   if (!Object.is(distance(x,y),d*d)) throw "square";
   if (!Object.is(cube(x,y),Math.pow(d,3))) throw "cube";
   if (!Object.is(sum(x,y),d+2)) throw "sum";
 }
 let seen="";
 const x={valueOf(){seen+="x";return 2}},y={valueOf(){seen+="y";return 5}};
 if(distance(x,y)!==9 || seen!=="xy") throw "coercion";
 try {distance(3n,2n);throw "expected mixed power error"} catch(e){if(!(e instanceof TypeError))throw e}
 "ok"`)
	if err != nil || rt.ToGoString(v) != "ok" {
		t.Fatalf("squared difference got %v, error %v", v, err)
	}
}
