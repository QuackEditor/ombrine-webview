package engine

import (
	"context"
	"net/url"
	"testing"
)

func TestBrokerPasskeyInvalidRequest(t *testing.T) {
	_, _, e := BrokerPasskey(context.Background(), Config{}, "https://example.com", "example.com", nil, nil)
	if e == nil {
		t.Fatal("nil ceremony")
	}
}
func TestBrokerPasskeyPolicy(t *testing.T) {
	u, _ := url.Parse("https://example.com")
	if PasskeyPolicyAllows(u, []string{"publickey-credentials-get=()"}, false) {
		t.Fatal("policy ignored")
	}
	if !PasskeyPolicyAllows(u, []string{"publickey-credentials-get=(self)"}, false) {
		t.Fatal("self refused")
	}
}
