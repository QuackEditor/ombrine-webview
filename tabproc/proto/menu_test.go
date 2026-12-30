package proto

import (
	"image"
	"reflect"
	"strings"
	"testing"
)

func TestMenuRoundTrip(t *testing.T) {
	m := ContextMenu{Keyboard: true, AnchorX: 10, AnchorY: -5, ID: 9, PageURL: "https://a.example/", FrameURL: "https://b.example/f",
		LinkURL: "https://c.example/", ImageURL: "https://d.example/i.png", LinkText: "link", Selection: "sel",
		ImageLoaded: true, Editable: true, CanCut: true, CanPaste: true, CanRedo: true, HasMedia: true, MediaVideo: true,
		MediaURL: "https://e.example/v.mp4", MediaCtrl: true, Misspelled: "teh", SpellLang: "en", Suggestions: []string{"the", "tea"}}
	if got, err := DecodeContextMenu(m.Encode()); err != nil || !reflect.DeepEqual(got, m) {
		t.Fatalf("menu: %+v %v", got, err)
	}
	long := ContextMenu{ID: 1, Selection: strings.Repeat("x", 10000), Suggestions: []string{"a", "b", "c", "d", "e", "f", "g"}}
	if got, err := DecodeContextMenu(long.Encode()); err != nil || len(got.Selection) != maxMenuText || len(got.Suggestions) != maxSuggestions {
		t.Fatalf("clipped menu: %d %d %v", len(got.Selection), len(got.Suggestions), err)
	}
	s := TouchSelection{Active: true, Start: image.Rect(1, 2, 3, 40), End: image.Rect(-5, 6, 7, 9_000_000), Editable: true, CanPaste: true, Text: "w"}
	if got, err := DecodeTouchSelection(s.Encode()); err != nil || got != s {
		t.Fatalf("selection: %+v %v", got, err)
	}
	if got, err := DecodeTouchSelection(TouchSelection{Password: true, Text: "secret"}.Encode()); err != nil || got.Text != "" {
		t.Fatalf("password selection text kept: %+v %v", got, err)
	}
	if a, err := DecodeLongPressAck(LongPressAck{Seq: 4, Result: 2}.Encode()); err != nil || a != (LongPressAck{4, 2}) {
		t.Fatalf("long press answer: %+v %v", a, err)
	}
	if h, err := DecodeImageHead(ImageHead{W: 3, H: 2}.Encode()); err != nil || h != (ImageHead{3, 2}) {
		t.Fatalf("image head: %+v %v", h, err)
	}
	for _, c := range []struct {
		b    []byte
		want TouchInput
	}{
		{EncodeContextCmd(5, "replace", "the"), TouchInput{Op: ContextCmd, ID: 5, Cmd: "replace", Arg: "the"}},
		{EncodeTSelMove(1, 10, 20, true), TouchInput{Op: TSelMove, Handle: 1, X: 10, Y: 20, Begin: true}},
		{EncodeTSelCmd("copy"), TouchInput{Op: TSelCmd, Cmd: "copy"}},
		{EncodeTSelClear(true), TouchInput{Op: TSelClear, Begin: true}},
		{EncodeLongPress(6, 3, 4, 2), TouchInput{Op: LongPress, Seq: 6, X: 3, Y: 4, Mods: 2}},
	} {
		if !IsTouchInput(c.b) {
			t.Errorf("%+v: not routed as touch input", c.want)
		}
		if got, err := DecodeTouchInput(c.b); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("input %+v: %+v %v", c.want, got, err)
		}
	}
	for name, b := range map[string][]byte{
		"cmd no id":  EncodeContextCmd(0, "copy", ""),
		"cmd empty":  EncodeContextCmd(1, "", ""),
		"cmd long":   EncodeContextCmd(1, strings.Repeat("c", MaxMenuCmd+1), ""),
		"arg long":   EncodeContextCmd(1, "replace", strings.Repeat("a", MaxMenuArg+1)),
		"handle":     EncodeTSelMove(2, 0, 0, false),
		"tsel empty": EncodeTSelCmd(""),
	} {
		if b != nil {
			t.Errorf("%s encoded", name)
		}
	}
}

func TestMenuDecodeRejects(t *testing.T) {
	bad := map[string][]byte{
		"menu no id":    ContextMenu{}.Encode(),
		"menu anchor":   ContextMenu{ID: 1, AnchorX: MaxMenuCoord + 1}.Encode(),
		"menu short":    ContextMenu{ID: 1}.Encode()[:10],
		"menu extra":    append(ContextMenu{ID: 1}.Encode(), 0),
		"sel far":       TouchSelection{Start: image.Rect(0, 0, MaxMenuCoord+1, 1)}.Encode(),
		"sel extra":     append(TouchSelection{}.Encode(), 1),
		"press far":     EncodeLongPress(1, 1<<20, 0, 0),
		"press answer":  LongPressAck{Result: MaxTouchPress + 1}.Encode(),
		"head overflow": {0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		"head wraps":    {0, 0, 0, 0xc0, 0, 0, 0, 0xc0}, // 0xC0000000 by 0xC0000000
		"head huge":     ImageHead{W: 1 << 16, H: 1 << 16}.Encode(),
		"head half":     ImageHead{W: 3}.Encode(),
		"move far":      EncodeTSelMove(0, 1<<20, 0, false),
		"menu id zero":  EncodeMenuID(0),
	}
	many := ContextMenu{ID: 1}.Encode()
	many[len(many)-1] = maxSuggestions + 1 // the suggestion count
	bad["suggestions"] = many
	for name, b := range bad {
		var err error
		switch {
		case strings.HasPrefix(name, "menu id"):
			_, err = DecodeMenuID(b)
		case strings.HasPrefix(name, "menu"), name == "suggestions":
			_, err = DecodeContextMenu(b)
		case strings.HasPrefix(name, "sel"):
			_, err = DecodeTouchSelection(b)
		case name == "press answer":
			_, err = DecodeLongPressAck(b)
		case strings.HasPrefix(name, "head"):
			_, err = DecodeImageHead(b)
		default:
			_, err = DecodeTouchInput(b)
		}
		if err == nil {
			t.Errorf("%s: decoded", name)
		}
	}
}

func FuzzDecodeContextMenu(f *testing.F) {
	f.Add(ContextMenu{ID: 1, LinkURL: "https://a.example/", Suggestions: []string{"x"}}.Encode())
	f.Add(TouchSelection{Active: true, Text: "w"}.Encode())
	f.Fuzz(func(t *testing.T, b []byte) {
		if m, err := DecodeContextMenu(b); err == nil && (len(m.Suggestions) > maxSuggestions || len(m.Selection) > maxMenuText) {
			t.Fatal("unbounded menu")
		}
		if s, err := DecodeTouchSelection(b); err == nil && len(s.Text) > maxMenuText {
			t.Fatal("unbounded selection")
		}
	})
}
