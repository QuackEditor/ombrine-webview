package css

import (
	"math"
	"testing"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// letter-spacing and word-spacing: normal interpolates as zero, so a
// transition from normal starts.
func TestInterpolateSpacingNormal(t *testing.T) {
	for _, name := range []string{"letter-spacing", "word-spacing"} {
		a, b := InitialStyle(), InitialStyle()
		set := func(cs *ComputedStyle, l Length) {
			if name == "letter-spacing" {
				cs.LetterSpacing = l
			} else {
				cs.WordSpacing = l
			}
		}
		get := func(cs *ComputedStyle) Length {
			if name == "letter-spacing" {
				return cs.LetterSpacing
			}
			return cs.WordSpacing
		}
		set(a, Length{Unit: UnitNormal})
		set(b, Length{Value: 10, Unit: UnitPx})
		if !Interpolable(name, a, b) {
			t.Errorf("%s: normal to 10px not interpolable", name)
		}
		out := InitialStyle()
		InterpolateProperty(name, a, b, out, 0.3)
		if got := get(out); got.Unit != UnitPx || !approx(got.Value, 3) {
			t.Errorf("%s at 0.3: %+v, want 3px", name, got)
		}
	}
}

// tab-size: a number of spaces and a length do not interpolate.
func TestInterpolateTabSizeMixed(t *testing.T) {
	a, b := InitialStyle(), InitialStyle()
	a.TabSize = Length{Value: 1, Unit: UnitNumber}
	b.TabSize = Length{Value: 10, Unit: UnitPx}
	if Interpolable("tab-size", a, b) {
		t.Error("number to length interpolable")
	}
	out := InitialStyle()
	InterpolateProperty("tab-size", a, b, out, 0.3)
	if out.TabSize != a.TabSize {
		t.Errorf("at 0.3: %+v, want %+v", out.TabSize, a.TabSize)
	}
	out = InitialStyle()
	InterpolateProperty("tab-size", a, b, out, 0.6)
	if out.TabSize != b.TabSize {
		t.Errorf("at 0.6: %+v, want %+v", out.TabSize, b.TabSize)
	}
	b.TabSize = Length{Value: 4, Unit: UnitNumber}
	InterpolateProperty("tab-size", a, b, out, 0.5)
	if out.TabSize.Unit != UnitNumber || !approx(out.TabSize.Value, 2.5) {
		t.Errorf("numbers at 0.5: %+v, want 2.5", out.TabSize)
	}
}

// Iteration accumulation of a numeric tab-size stays a number: 2 + 2 × 4
// spaces is 10.
func TestAccumulateTabSizeNumber(t *testing.T) {
	a, b := interpStyles(t, "tab-size:2", "tab-size:4")
	out := a.Clone()
	AccumulateIteration("tab-size", a, b, out, 2)
	if got := out.GetPropertyValue("tab-size"); got != "10" {
		t.Errorf("got %s, want 10", got)
	}
}

// Adding normal spacing adds zero.
func TestCompositeSpacingNormal(t *testing.T) {
	for _, name := range []string{"letter-spacing", "word-spacing"} {
		a, b := interpStyles(t, name+":10px", name+":normal")
		out := a.Clone()
		CompositeProperty(name, a, b, out, CompositeAdd)
		if got := out.GetPropertyValue(name); got != "10px" {
			t.Errorf("%s: got %s, want 10px", name, got)
		}
	}
}
