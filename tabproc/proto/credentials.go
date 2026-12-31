package proto

import (
	"browser/engine"
	"browser/webauthn"
	"encoding/json"
	"errors"
)

// Credentials carries bounded requests, never vault records or private keys.
type Credentials struct {
	Op           string
	Doc, Request uint64
	State        engine.PasswordState
	Offer        engine.PasswordOffer
	Create       *webauthn.CreationOptions
	Get          *webauthn.RequestOptions
	Conditional  bool
}
type CredentialResult struct {
	UV                 bool
	Username, Password string
	Create             webauthn.CreateResult
	Get                webauthn.GetResult
	Error              *webauthn.Error
}

const MaxCredentials = 64 << 10

func EncodeCredentials(v any) []byte {
	b, e := json.Marshal(v)
	if e != nil || len(b) > MaxCredentials {
		return nil
	}
	return b
}
func DecodeCredentials(b []byte, v any) error {
	if len(b) == 0 || len(b) > MaxCredentials {
		return errors.New("invalid credential message")
	}
	return json.Unmarshal(b, v)
}
