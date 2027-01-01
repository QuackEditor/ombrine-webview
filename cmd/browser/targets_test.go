package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSplitTargets(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "page.html")
	if err := os.WriteFile(f, []byte("<p>x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		want []string
	}{
		{nil, nil},
		{[]string{"https://a.example/"}, []string{"https://a.example/"}},
		{[]string{"https://www.nerfcheck.com/", "https://github.com/ombrine/ombrine"}, []string{"https://www.nerfcheck.com/", "https://github.com/ombrine/ombrine"}},
		{[]string{"example.com", "docs.python.org/3/", "localhost:8080", "192.168.1.2"}, []string{"example.com", "docs.python.org/3/", "localhost:8080", "192.168.1.2"}},
		{[]string{f, "about:blank"}, []string{f, "about:blank"}},
		{[]string{"cheap", "flights", "lisbon"}, []string{"cheap flights lisbon"}},
		{[]string{"node.js", "tutorial"}, []string{"node.js tutorial"}},
		{[]string{"python", "3.12", "release"}, []string{"python 3.12 release"}},
		{[]string{"https://a.example/", "weather"}, []string{"https://a.example/ weather"}},
		{[]string{"version", "1.5"}, []string{"version 1.5"}},
	} {
		if got := splitTargets(c.args); !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitTargets(%q) = %q, want %q", c.args, got, c.want)
		}
	}
	many := make([]string, 100)
	for i := range many {
		many[i] = "https://a.example/"
	}
	if n := len(splitTargets(many)); n != maxStartTargets {
		t.Errorf("%d targets kept, want %d", n, maxStartTargets)
	}
}
