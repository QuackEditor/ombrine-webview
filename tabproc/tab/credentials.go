package tab

import (
	"browser/engine"
	"browser/profile/vault"
	"browser/tabproc/proto"
	"browser/webapi"
	"browser/webauthn"
	"context"
	"sync"
	"time"
)

type credentialProxy struct {
	t      *tab
	client uint64
}

func (t *tab) credentialFor(client uint64) webapi.PasskeyHost { return credentialProxy{t, client} }
func (c credentialProxy) PasskeyAvailability() (bool, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, e := c.t.mux.Call(ctx, proto.KCredentials, proto.EncodeCredentials(proto.Credentials{Op: "available", Doc: c.client}))
	var r proto.CredentialResult
	if e != nil || proto.DecodeCredentials(m.Payload, &r) != nil {
		return false, false
	}
	return r.UV, true
}
func (c credentialProxy) PasskeySignal(webauthn.Signal) *webauthn.Error { return nil }
func (c credentialProxy) call(q proto.Credentials, done func(proto.CredentialResult)) func() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	go func() {
		q.Doc = c.client
		res := proto.CredentialResult{}
		m, e := c.t.mux.Call(ctx, proto.KCredentials, proto.EncodeCredentials(q))
		if e != nil || proto.DecodeCredentials(m.Payload, &res) != nil {
			res.Error = webauthn.Errorf("NotAllowedError", webauthn.MsgNotAllowed)
		}
		c.t.mu.Lock()
		p := c.t.page
		c.t.mu.Unlock()
		if p != nil {
			p.PostCredentialResult(c.client, func() {
				defer cancel()
				if ctx.Err() == nil {
					done(res)
				}
			})
		} else {
			cancel()
		}
	}()
	return cancel
}
func (c credentialProxy) PasskeyCreate(o webauthn.CreationOptions, done func(webauthn.CreateResult, *webauthn.Error)) func() {
	return c.call(proto.Credentials{Op: "passkey", Create: &o}, func(r proto.CredentialResult) { done(r.Create, r.Error) })
}
func (c credentialProxy) PasskeyGet(o webauthn.RequestOptions, conditional bool, done func(webauthn.GetResult, *webauthn.Error)) func() {
	if conditional {
		pending := &conditionalCredential{}
		pending.run = func() {
			pending.mu.Lock()
			defer pending.mu.Unlock()
			if pending.canceled {
				return
			}
			pending.stop = c.call(proto.Credentials{Op: "passkey", Get: &o, Conditional: true}, func(r proto.CredentialResult) { done(r.Get, r.Error) })
		}
		c.t.credentialMu.Lock()
		if c.t.conditional == nil {
			c.t.conditional = map[uint64]*conditionalCredential{}
		}
		if len(c.t.conditional) < 32 {
			c.t.conditional[c.client] = pending
		}
		c.t.credentialMu.Unlock()
		return func() {
			c.t.credentialMu.Lock()
			if c.t.conditional[c.client] == pending {
				delete(c.t.conditional, c.client)
			}
			c.t.credentialMu.Unlock()
			pending.mu.Lock()
			pending.canceled = true
			if pending.stop != nil {
				pending.stop()
			}
			pending.mu.Unlock()
		}
	}
	return c.call(proto.Credentials{Op: "passkey", Get: &o, Conditional: conditional}, func(r proto.CredentialResult) { done(r.Get, r.Error) })
}
func (t *tab) passwordChoose(client, id uint64, hint engine.RemoteFillHint) {
	t.credentialMu.Lock()
	pending := t.conditional[client]
	delete(t.conditional, client)
	t.credentialMu.Unlock()
	if pending != nil {
		pending.once.Do(pending.run)
		return
	}
	c := credentialProxy{t, client}
	c.call(proto.Credentials{Op: "choose", Request: id, FillKind: hint.Kind, Token: hint.Token, Rules: hint.Rules, MinLength: hint.MinLength, MaxLength: hint.MaxLength}, func(r proto.CredentialResult) {
		switch {
		case r.Generated != "":
			t.page.FillRemoteGenerated(client, id, r.Generated)
		case r.Address != nil:
			t.page.FillRemoteAddress(client, id, vaultAddress(r.Address))
		case r.Password != "":
			t.page.FillRemotePassword(client, id, r.Username, r.Password)
		}
	})
}

func vaultAddress(a *proto.FillAddress) vault.Address {
	if a == nil {
		return vault.Address{}
	}
	return vault.Address{ID: a.ID, GivenName: a.GivenName, AddlName: a.AddlName, FamilyName: a.FamilyName, Organization: a.Organization, Street: a.Street, City: a.City, Region: a.Region, PostalCode: a.PostalCode, Country: a.Country, Email: a.Email, Phone: a.Phone}
}
func (t *tab) passwordState(s engine.PasswordState) {
	t.mu.Lock()
	client := t.top
	t.mu.Unlock()
	t.mux.Notify(proto.KCredentials, proto.EncodeCredentials(proto.Credentials{Op: "state", Doc: client, State: s}))
}
func (t *tab) passwordOffer(client uint64, o engine.PasswordOffer) {
	t.mux.Notify(proto.KCredentials, proto.EncodeCredentials(proto.Credentials{Op: "offer", Doc: client, Offer: o}))
}

// passwordPresave asks the browser to keep a generated password the user
// filled (the browser holds the vault; it keeps only one it generated).
func (t *tab) passwordPresave(client uint64, o engine.PasswordOffer) {
	t.mux.Notify(proto.KCredentials, proto.EncodeCredentials(proto.Credentials{Op: "presave", Doc: client, Offer: o}))
}

type conditionalCredential struct {
	mu       sync.Mutex
	canceled bool
	stop     func()
	once     sync.Once
	run      func()
}
