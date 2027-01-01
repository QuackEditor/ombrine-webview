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
	FillKind     string
	Token        string
	Rules        string
	MinLength    int
	MaxLength    int
}
type CredentialResult struct {
	UV                 bool
	Username, Password string
	Generated          string
	Address            *FillAddress
	Create             webauthn.CreateResult
	Get                webauthn.GetResult
	Error              *webauthn.Error
}

// FillAddress is one saved address the user chose. Field lengths are
// bounded by DecodeCredentials.
type FillAddress struct {
	ID, GivenName, AddlName, FamilyName, Organization string
	Street, City, Region, PostalCode, Country         string
	Email, Phone                                      string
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
	if err := json.Unmarshal(b, v); err != nil {
		return err
	}
	switch q := v.(type) {
	case *Credentials:
		if !validFillHint(q) {
			return errors.New("invalid credential message")
		}
	case *CredentialResult:
		if len(q.Generated) > 1024 || q.Address != nil && !validFillAddress(q.Address) {
			return errors.New("invalid credential message")
		}
	}
	return nil
}

func validFillHint(q *Credentials) bool {
	switch q.FillKind {
	case "", "login", "generate", "address":
	default:
		return false
	}
	return len(q.Token) <= 64 && len(q.Rules) <= 256 && q.MinLength >= 0 && q.MinLength <= 1024 && q.MaxLength >= 0 && q.MaxLength <= 1024
}

func validFillAddress(a *FillAddress) bool {
	for _, s := range []string{a.ID, a.GivenName, a.AddlName, a.FamilyName, a.Organization, a.Street, a.City, a.Region, a.PostalCode, a.Country, a.Email, a.Phone} {
		if len(s) > 1024 {
			return false
		}
	}
	return a.ID != ""
}
