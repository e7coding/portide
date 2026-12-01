package main

import "testing"

func TestSingleLink(t *testing.T) {
	for _, c := range []struct {
		texts []string
		want  string
	}{
		{[]string{"https://example.com/a?b=1"}, "https://example.com/a?b=1"},
		{[]string{"  http://example.com \n"}, "http://example.com"},
		{[]string{"看这个 https://example.com"}, ""},
		{[]string{"https://example.com", "https://example.org"}, ""},
		{[]string{"https://a.com https://b.com"}, ""},
		{[]string{"file:///etc/passwd"}, ""},
		{[]string{"javascript:alert(1)"}, ""},
		{[]string{"example.com"}, ""},
		{[]string{""}, ""},
		{nil, ""},
	} {
		if got := singleLink(c.texts); got != c.want {
			t.Errorf("singleLink(%q) = %q, want %q", c.texts, got, c.want)
		}
	}
}
