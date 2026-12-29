package host

import (
	"net/url"
	"strings"
	"testing"

	"browser/tabproc/proto"
)

func TestProcName(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.amazon.fr/s?k=x":                       "amazon.fr",
		"http://WWW.Example.ORG:8080/":                      "example.org",
		"https://xn--bcher-kva.example/":                    "xn--bcher-kva.example",
		"https://[::1]:8443/":                               "::1",
		"about:blank":                                       "local page",
		"https://www.com/":                                  "www.com",
		"https://bücher.example/":                           "b??cher.example",
		"https://" + strings.Repeat("a", 100) + ".example/": strings.Repeat("a", proto.MaxProcName),
	} {
		u, err := url.Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		got := procName(u)
		if got != want {
			t.Errorf("procName(%s) = %q, want %q", in, got, want)
		}
		if _, err := proto.DecodeProcName([]byte(got)); err != nil {
			t.Errorf("procName(%s) = %q: the tab refuses it", in, got)
		}
	}
	for _, bad := range []string{"", "a\nb", "\x00", strings.Repeat("a", proto.MaxProcName+1), "é"} {
		if _, err := proto.DecodeProcName([]byte(bad)); err == nil {
			t.Errorf("DecodeProcName(%q) accepted", bad)
		}
	}
}
