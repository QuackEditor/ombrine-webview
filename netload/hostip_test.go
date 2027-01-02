package netload

import "testing"

func TestParseHostIP(t *testing.T) {
	for _, host := range []string{"127.1", "2130706433", "0X7F000001", "0177.0.0.1", "127.0.0.1.", "127.1."} {
		ip, isIP, err := ParseHostIP(host)
		if err != nil || !isIP || ip.String() != "127.0.0.1" {
			t.Errorf("%q: %v %v %v", host, ip, isIP, err)
		}
	}
	if _, _, err := ParseHostIP("4294967296"); err == nil {
		t.Error("invalid numeric host accepted")
	}
	if _, isIP, err := ParseHostIP("turn.example."); isIP || err != nil {
		t.Error("domain parsed as IP")
	}
	if ip, isIP, err := ParseHostIP("[::1]"); err != nil || !isIP || !ip.IsLoopback() {
		t.Error("IPv6 parse failed")
	}
}
