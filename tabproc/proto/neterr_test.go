package proto

import (
	"context"
	"errors"
	"net"
	"net/url"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"browser/netload"
	"browser/platform"
)

// Every kind the engine picks an error page by survives the trip, with
// the fields its pages show; anything malformed is a plain error.
func TestNetErrorRoundTrip(t *testing.T) {
	hu, _ := url.Parse("http://plain.example/x")
	bu, _ := url.Parse("https://ads.example/")
	for _, c := range []struct {
		err   error
		check func(error) bool
	}{
		{&netload.HTTPSOnlyError{URL: hu, Err: errors.New("refused")}, func(e error) bool {
			var he *netload.HTTPSOnlyError
			return errors.As(e, &he) && he.URL.String() == hu.String() && errors.Is(e, netload.ErrHTTPSOnly)
		}},
		{&netload.BlockedError{URL: bu, ThreatCategory: "malware", ThreatList: "urlhaus", ThreatURL: true}, func(e error) bool {
			var be *netload.BlockedError
			return errors.As(e, &be) && be.URL.String() == bu.String() && be.ThreatCategory == "malware" && be.ThreatList == "urlhaus" && be.ThreatURL && errors.Is(e, netload.ErrBlockedByClient)
		}},
		{&netload.BlockedError{URL: bu, List: "EasyList"}, func(e error) bool {
			var be *netload.BlockedError
			return errors.As(e, &be) && be.List == "EasyList" && be.ThreatCategory == ""
		}},
		{&netload.SecureDNSError{Provider: "Quad9", Captive: true, Err: errors.New("x")}, func(e error) bool {
			var se *netload.SecureDNSError
			return errors.As(e, &se) && se.Provider == "Quad9" && se.Captive
		}},
		{&netload.TLSError{Err: errors.New("x509: certificate signed by unknown authority")}, netload.IsTLSError},
		{&net.DNSError{Err: "no such host", Name: "nx.example", IsNotFound: true}, func(e error) bool {
			var d *net.DNSError
			return errors.As(e, &d) && d.IsNotFound
		}},
		{&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, func(e error) bool { return errors.Is(e, syscall.ECONNREFUSED) }},
		{netload.ErrTimeout, func(e error) bool { return errors.Is(e, netload.ErrTimeout) }},
		{syscall.ECONNRESET, func(e error) bool { return errors.Is(e, syscall.ECONNRESET) }},
		{netload.ErrTooManyRedirects, func(e error) bool { return errors.Is(e, netload.ErrTooManyRedirects) }},
		{context.Canceled, func(e error) bool { return errors.Is(e, context.Canceled) }},
	} {
		got := DecodeNetError(errors.New(EncodeNetError(c.err)))
		if !c.check(got) {
			t.Errorf("%T %v came back as %T %v", c.err, c.err, got, got)
		}
	}
	// a plain error stays as it is; a truncated encoding is a plain error
	plain := errors.New("boom")
	if DecodeNetError(plain) != plain {
		t.Error("plain error changed")
	}
	enc := EncodeNetError(&netload.HTTPSOnlyError{URL: hu, Err: errors.New("x")})
	if got := DecodeNetError(errors.New(enc[:len(enc)-3])); errors.Is(got, netload.ErrHTTPSOnly) {
		t.Error("truncated encoding decoded")
	}
	// an HTTPS-Only failure must name an http URL
	enc = strings.Replace(enc, "http://", "https:/", 1)
	if got := DecodeNetError(errors.New(enc)); errors.Is(got, netload.ErrHTTPSOnly) {
		t.Error("HTTPS-Only failure of a non-http URL")
	}
}

func TestDisplayRoundTrip(t *testing.T) {
	d := Display{PrefersDark: true, SmoothScroll: true, DisplayScale: 2, FontScale: 1.25, ForcedColors: true, Contrast: "more", Palette: make([]uint32, PaletteLen)}
	got, err := DecodeDisplay(d.Encode())
	if err != nil || !got.PrefersDark || got.DisplayScale != 2 || got.Contrast != "more" || len(got.Palette) != PaletteLen {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []Display{{Contrast: "loud"}, {FontScale: 100}, {DisplayScale: -1}} {
		if _, err := DecodeDisplay(bad.Encode()); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestFileChooserCodecs(t *testing.T) {
	q := ChooseFiles{Multiple: true, Accept: []string{"image/*", ".pdf"}}
	got, err := DecodeChooseFiles(q.Encode())
	if err != nil || !got.Multiple || len(got.Accept) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	h := FileHead{Name: "a.txt", Size: 3, ModUnixMilli: 5}
	gh, err := DecodeFileHead(h.Encode())
	if err != nil || gh != h {
		t.Fatalf("%+v %v", gh, err)
	}
	for _, bad := range []FileHead{{Name: "../x"}, {Name: "a", Size: -1}, {Name: "a", Size: MaxChosenBytes + 1}} {
		if _, err := DecodeFileHead(bad.Encode()); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestTextInputCodecs(t *testing.T) {
	for _, ev := range []platform.Event{
		platform.CompositionEvent{Kind: platform.CompositionUpdate, Text: "あ", Cursor: 3},
		platform.TextEditEvent{Kind: platform.TextEditDelete, Before: 2, After: 1},
		platform.FocusEvent{Focused: true},
	} {
		got, err := DecodeInput(EncodeInput(ev))
		if err != nil || got != ev {
			t.Errorf("%#v came back as %#v %v", ev, got, err)
		}
	}
	if EncodeInput(platform.CompositionEvent{Text: "a", Cursor: 5}) != nil {
		t.Error("cursor past the text encoded")
	}
	ti := TextInput{Focused: true, State: platform.TextInputState{Kind: platform.TextInputEmail, Text: "x@y", SelStart: 3, SelEnd: 3, CompStart: -1, CompEnd: -1}}
	got, err := DecodeTextInput(ti.Encode())
	if err != nil || got.State.Kind != platform.TextInputEmail || got.State.CompStart != -1 || got.State.Text != "x@y" {
		t.Fatalf("%+v %v", got, err)
	}
	ti.State.Text = "\xff"
	if _, err := DecodeTextInput(ti.Encode()); err == nil {
		t.Error("invalid UTF-8 accepted")
	}
}

func TestSheetCodecs(t *testing.T) {
	s := SelectSheet{ID: 7, Multiple: true, Rows: []SheetRow{{Label: "a", Option: 0, Selected: true}, {Label: "g", Option: -1}}}
	got, err := DecodeSelectSheet(s.Encode())
	if err != nil || !reflect.DeepEqual(got, s) {
		t.Fatalf("%+v %v", got, err)
	}
	big := SelectSheet{ID: 1}
	for range MaxSheetRows {
		big.Rows = append(big.Rows, SheetRow{Label: strings.Repeat("x", 300)})
	}
	b := big.Encode()
	if len(b) > 120<<10 {
		t.Fatalf("sheet message %d bytes", len(b))
	}
	if _, err := DecodeSelectSheet(b); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodePickerSheet(PickerSheet{ID: 1, Kind: "file"}.Encode()); err == nil {
		t.Error("unknown picker kind accepted")
	}
	for _, d := range []SheetDone{{ID: 1, Select: true}, {ID: 1, Select: true, Picked: []int{}}, {ID: 2, Value: "2026-12-31"}} {
		got, err := DecodeSheetDone(d.Encode())
		if err != nil || (got.Picked == nil) != (d.Picked == nil) || got.Value != d.Value {
			t.Errorf("%+v came back as %+v %v", d, got, err)
		}
	}
}
