package app

import (
	"slices"
	"testing"
)

func TestParseDropInput(t *testing.T) {
	link := dropLink("12345678", []string{"192.168.1.5:7443", "10.0.0.2:7443"})
	for _, c := range []struct {
		in    string
		code  string
		addrs []string
	}{
		{"1234-5678", "12345678", nil},
		{" 1234 5678 ", "12345678", nil},
		{link, "12345678", []string{"192.168.1.5:7443", "10.0.0.2:7443"}},
		{"portide://drop?code=12345678&addr=evil.example:1,192.168.1.5:9,[fe80::1]:5,nope", "12345678", []string{"192.168.1.5:9", "[fe80::1]:5"}},
	} {
		code, addrs, err := parseDropInput(c.in)
		if err != nil || code != c.code || !slices.Equal(addrs, c.addrs) {
			t.Errorf("parseDropInput(%q) = %q %v %v", c.in, code, addrs, err)
		}
	}
	for _, bad := range []string{"", "1234", "abcdefgh", "portide://drop?code=12", "portide://drop"} {
		if _, _, err := parseDropInput(bad); err == nil {
			t.Errorf("parseDropInput(%q) succeeded", bad)
		}
	}
}

func TestQRDataURL(t *testing.T) {
	u := qrDataURL(dropLink("12345678", []string{"192.168.1.5:7443"}))
	if len(u) < 100 || u[:22] != "data:image/png;base64," {
		t.Fatalf("qr = %.40q", u)
	}
}
