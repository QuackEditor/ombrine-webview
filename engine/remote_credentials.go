package engine

import (
	"browser/dom"
	"browser/internal/origin"
	"browser/profile/vault"
	"browser/webauthn"
	"context"
	"net/url"
	"time"
)

// RemoteFillHint is the field the tab asked the browser to fill. The
// browser treats every string as untrusted and bounds it again.
type RemoteFillHint struct {
	Kind      string // "login", "generate" or "address"
	Token     string // address autocomplete token
	Rules     string // passwordrules attribute
	MinLength int
	MaxLength int
}

func (ds *docState) remoteFillHint(f *dom.Node) (RemoteFillHint, bool) {
	fm := ds.afClassify(f)
	if f == fm.newPw || f == fm.confirm {
		minLen, maxLen := atoiSafe(f.GetAttr("minlength")), atoiSafe(f.GetAttr("maxlength"))
		if minLen < 0 {
			minLen = 0
		}
		if maxLen < 0 {
			maxLen = 0
		}
		return RemoteFillHint{
			Kind:      "generate",
			Rules:     f.GetAttr("passwordrules"),
			MinLength: minLen,
			MaxLength: maxLen,
		}, true
	}
	kind, tok := afFieldKind(f)
	// As the in-process rows: saved logins for the form's own user name
	// field (which it has only with a password field) or a password field,
	// not for any field typed as a user name.
	if f == fm.user || kind == afPassword || pkWantsWebAuthn(f) {
		return RemoteFillHint{Kind: "login"}, true
	}
	if kind == afAddress && ds.p.afAddressesEnabled() && autocompleteField(f) != "off" {
		return RemoteFillHint{Kind: "address", Token: tok}, true
	}
	return RemoteFillHint{}, false
}

// FillRemotePassword applies a single browser-authorized choice to the field
// that requested it. Document and field validity are checked again on the loop.
func (p *Page) FillRemotePassword(client, id uint64, user, password string) {
	p.post("autofill", func() {
		ds := p.cur
		if ds == nil || ds.client != client || ds.af == nil || ds.af.remoteID != id {
			return
		}
		f := ds.af.remoteField
		ds.af.remoteField = nil
		if f == nil || ds.doc.Focused() != f || !ds.afWritable(f) || !ds.afVisibleIn(f, true) {
			return
		}
		fm := ds.afClassify(f)
		if fm.user != nil && ds.afWritable(fm.user) {
			ds.afSetValue(fm.user, user)
		}
		pw := fm.current
		if pw == nil && len(fm.passwords) == 1 {
			pw = fm.passwords[0]
		}
		if pw != nil && ds.afWritable(pw) {
			ds.afSetValue(pw, password)
		}
		// As afFillLogin: a saved login was filled, so a password typed
		// before is not a candidate to offer any more.
		ds.af.filled = true
		ds.af.cand = nil
		p.afNotifyState()
	})
}

// FillRemoteGenerated writes a browser-generated password into the new
// password field that asked for it, and its confirmation field.
func (p *Page) FillRemoteGenerated(client, id uint64, password string) {
	p.post("autofill", func() {
		ds := p.cur
		if ds == nil || ds.client != client || ds.af == nil || ds.af.remoteID != id || password == "" {
			return
		}
		f := ds.af.remoteField
		ds.af.remoteField = nil
		if f == nil || ds.doc.Focused() != f || !ds.afWritable(f) || !ds.afVisibleIn(f, true) {
			return
		}
		ds.afFillGenerated(&afMenu{field: f}, password)
	})
}

// FillRemoteAddress fills the address form from one browser-chosen
// address. The tab never sees the rest of the address book.
func (p *Page) FillRemoteAddress(client, id uint64, a vault.Address) {
	p.post("autofill", func() {
		ds := p.cur
		if ds == nil || ds.client != client || ds.af == nil || ds.af.remoteID != id {
			return
		}
		f := ds.af.remoteField
		ds.af.remoteField = nil
		if f == nil || ds.doc.Focused() != f || !ds.afWritable(f) || !ds.afVisibleIn(f, true) {
			return
		}
		ds.afFillAddress(f, a)
	})
}

// BrokerPasskey runs the existing ceremony without loading or executing a
// document. The caller must supply a browser-validated origin and RP ID.
func BrokerPasskey(ctx context.Context, cfg Config, origin, rpID string, create *webauthn.CreationOptions, get *webauthn.RequestOptions) (cr webauthn.CreateResult, gr webauthn.GetResult, err *webauthn.Error) {
	if (create == nil) == (get == nil) {
		return cr, gr, webauthn.Errorf("NotAllowedError", "Invalid ceremony")
	}
	timeout, set := uint32(0), false
	if create != nil {
		timeout, set = create.Timeout, create.TimeoutSet
	} else {
		timeout, set = get.Timeout, get.TimeoutSet
	}
	ctx, stop := context.WithTimeout(ctx, time.Duration(webauthn.ClampTimeout(timeout, set))*time.Millisecond)
	defer stop()
	p := &Page{cfg: cfg, quit: make(chan struct{})}
	ds := &docState{p: p}
	p.cur = ds
	q := make(chan func(), 32)
	ce := &pkCeremony{p: p, ds: ds, rp: pkRP{origin: origin, rpID: rpID}, cancel: make(chan struct{}), create: create, get: get}
	ce.dispatch = func(f func()) {
		select {
		case q <- f:
		case <-ctx.Done():
		}
	}
	finished := false
	ce.doneC = func(r webauthn.CreateResult, e *webauthn.Error) { cr, err, finished = r, e, true }
	if create == nil {
		ce.doneC = nil
		ce.doneG = func(r webauthn.GetResult, e *webauthn.Error) { gr, err, finished = r, e, true }
	}
	if create != nil {
		var ok bool
		ce.alg, ok = webauthn.ChooseAlg(create.PubKeyCredParams)
		if !ok {
			return cr, gr, webauthn.Errorf("NotSupportedError", "Unsupported algorithm")
		}
		ce.uvWanted = webauthn.UserVerificationWanted(create.Selection.UserVerification)
	} else {
		ce.uvWanted = webauthn.UserVerificationWanted(get.UserVerification)
	}
	uv := ""
	if create != nil {
		uv = create.Selection.UserVerification
	} else {
		uv = get.UserVerification
	}
	if uv == "required" && cfg.Vault != nil && !cfg.Vault.HasPrimaryPassword() {
		ce.noticeThen(pkNoUVText, nil)
	} else if create != nil && create.Selection.Attachment == "cross-platform" {
		ce.noticeThen("Security keys are not supported.", nil)
	} else {
		ce.step()
	}
	for !finished {
		select {
		case f := <-q:
			f()
		case <-ctx.Done():
			ce.notAllowed()
		}
	}
	return
}

// PasskeyPolicyAllows evaluates a top-level response policy retained by the
// broker with the same parser and allowlist semantics as an engine document.
func PasskeyPolicyAllows(u *url.URL, headers []string, create bool) bool {
	pol, ok := parsePermissionsPolicyHeader(headers)
	if !ok {
		return true
	}
	f := featPKGet
	if create {
		f = featPKCreate
	}
	a := pol[f]
	if !a.declared {
		return true
	}
	o := origin.FromURL(u)
	return a.matches(o, o, origin.Origin{})
}

// PostCredentialResult settles only a request belonging to the current document.
func (p *Page) PostCredentialResult(client uint64, done func()) {
	p.post("credentials", func() {
		if p.cur != nil && p.cur.client == client && !p.cur.unloaded {
			done()
		}
	})
}
