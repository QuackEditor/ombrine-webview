package js

import (
	"fmt"
	"strings"
	"testing"
)

// TestUpdateExpressionsFused checks ++r, --r, r++ and r-- used as values,
// which run1 runs as one instruction for a Number local or argument
// (opFUpdLocal, opFUpdArg), against the same expressions on a captured
// variable, which are not fused, for values of every kind.
func TestUpdateExpressionsFused(t *testing.T) {
	vals := []string{"0", "-0", "1", "-1", "2.5", "NaN", "Infinity", "2**53", "-(2**53)", "1e300", "'3'", "'x'", "''", "true", "null",
		"undefined", "{valueOf(){ log.push('v'); return 5 }}", "[]", "[7]", "10n", "-1n", "Symbol()"}
	exprs := []string{"[++v, v]", "[--v, v]", "[v++, v]", "[v--, v]", "[v[0], ++v, v++, --v, v--, v]", "[x[++v], x[v--], v]"}
	var sb strings.Builder
	sb.WriteString("var log = [], out = [], x = [10, 11, 12, 13];\nfunction r(f) { try { out.push(String(f())) } catch (e) { out.push(e.name) } }\n")
	for _, e := range exprs {
		for _, a := range vals {
			fmt.Fprintf(&sb, "r(function () { let v = %s; return %s });\n", a, e)                                              // local
			fmt.Fprintf(&sb, "r(function (v) { return %s }.bind(null, %s));\n", e, a)                                          // argument
			fmt.Fprintf(&sb, "r(function () { let v = %s; return (() => %s)() });\n", a, e)                                    // captured
			fmt.Fprintf(&sb, "r(function () { 'use strict'; let v = %s; for (let i = 0; i < 1; i++) %s; return v });\n", a, e) // loop
		}
	}
	sb.WriteString("log.length + '|' + out.join(';')")
	rt := New()
	v, err := rt.RunScript("upd.js", sb.String())
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(v.StringValue(), "|", 2)
	out := strings.Split(parts[1], ";")
	if len(out) != 4*len(exprs)*len(vals) {
		t.Fatalf("%d results, want %d", len(out), 4*len(exprs)*len(vals))
	}
	for i := 0; i < len(out); i += 4 {
		c := i / 4
		e, a := exprs[c/len(vals)], vals[c%len(vals)]
		if out[i] != out[i+2] || out[i+1] != out[i+2] {
			t.Errorf("v = %s; %s: local %q, argument %q, captured %q", a, e, out[i], out[i+1], out[i+2])
		}
	}
	// the fused instructions are used
	rt = New()
	code, err := rt.compileScript("t.js", "function f(a) { let j = 0; return [++j, j--, --a, a++] }")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, fc := range code.funcs {
		rt.ensureCompiled(fc)
		for _, w := range fc.code {
			if w == opFUpdLocal || w == opFUpdArg {
				n++
			}
		}
	}
	if n != 4 {
		t.Errorf("%d fused updates, want 4", n)
	}
}
