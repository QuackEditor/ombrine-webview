package host

import (
	"browser/engine"
	"browser/netload"
	"browser/profile/vault"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"browser/webauthn"
	"context"
	"sync"
	"time"
)

type credentialState struct {
	mu          sync.Mutex
	busy        bool
	used        time.Time
	offer       *proto.Credentials
	recent      []time.Time
	stateAt     time.Time
	candidateAt time.Time
	// generated is the last password the browser generated and the user
	// accepted, for the document it was generated for.
	generated generatedPassword
}

type generatedPassword struct {
	doc      uint64
	password string
	at       time.Time
}

func (t *Tab) credentialDoc(id uint64) (broker.Doc, bool) {
	d, ok := t.net.Docs.Top()
	return d, ok && uint64(d.ID) == id && !d.Sandbox && d.Origin != "" && d.URL != nil && (d.URL.Scheme == "https" || d.URL.Scheme == "http")
}
func (t *Tab) credentialsMessage(m wire.Msg, r wire.Responder) {
	var q proto.Credentials
	if proto.DecodeCredentials(m.Payload, &q) != nil {
		r.Error("invalid credentials")
		return
	}
	d, ok := t.credentialDoc(q.Doc)
	if !ok {
		r.Error("credential document refused")
		return
	}
	cfg := t.o.Credentials
	if q.Op == "available" {
		r.Reply(proto.KCredentials, proto.EncodeCredentials(proto.CredentialResult{UV: cfg.Vault != nil && cfg.Vault.HasPrimaryPassword()}))
		return
	}
	if q.Op == "state" {
		if cfg.OnPasswordState != nil {
			st := q.State
			st.Origin = d.Origin
			st.Saved = 0
			st.Blocked = false
			if cfg.Vault != nil {
				st.Saved = cfg.Vault.CountFor(d.Origin)
				st.Blocked = cfg.Vault.IsNever(d.Origin)
			}
			cfg.OnPasswordState(st)
		}
		return
	}
	if q.Op == "offer" {
		if len(q.Offer.Username) > vault.MaxUsernameLen || len(q.Offer.Password) > vault.MaxPasswordLen || q.Offer.Password == "" || q.Offer.Origin != d.Origin {
			return
		}
		// A candidate follows the user's own input in this document (as
		// in one process, only typed values are offered), in a shown tab.
		// The input's document is recorded with it: during a commit the
		// new document is already the broker's while perm.commit is not.
		act, actDoc := t.activationDoc()
		t.perm.mu.Lock()
		committed := t.perm.commit
		t.perm.mu.Unlock()
		if t.hidden.Load() || act.IsZero() || !act.After(committed) || actDoc != d.ID {
			return
		}
		// No time-based re-offer throttle: the vault's Classify refuses an
		// identical login and an update offer must reach the UI as it does
		// in one process; the candidate is spent by the submission either way.
		t.credentials.mu.Lock()
		q.Offer.Origin = d.Origin
		q.Offer.Update = false
		q.Offer.OldUsername = ""
		t.credentials.offer = &q
		t.credentials.candidateAt = time.Now()
		t.credentials.mu.Unlock()
		return
	}
	if q.Op == "presave" {
		t.presavePassword(m, d, cfg, q)
		return
	}
	if q.Op != "choose" && q.Op != "passkey" {
		r.Error("invalid credential operation")
		return
	}
	if t.hidden.Load() {
		r.Error("hidden credential request")
		return
	}
	if m.ID == 0 || cfg.Vault == nil || cfg.OnPasskeyRequest == nil {
		r.Error("credentials unavailable")
		return
	}
	t.credentials.mu.Lock()
	recent := t.credentials.recent[:0]
	for _, at := range t.credentials.recent {
		if time.Since(at) < time.Minute {
			recent = append(recent, at)
		}
	}
	t.credentials.recent = recent
	if len(recent) >= 8 {
		t.credentials.mu.Unlock()
		r.Error("credential prompt limit")
		return
	}
	act := t.lastActivation()
	t.perm.mu.Lock()
	committed := t.perm.commit
	t.perm.mu.Unlock()
	needInput := q.Op == "choose" || q.Conditional
	if t.credentials.busy || needInput && (!act.After(committed) || act.IsZero() || time.Since(act) > activationWindow || !act.After(t.credentials.used)) {
		t.credentials.mu.Unlock()
		r.Error("credential input required")
		return
	}
	if needInput {
		t.credentials.used = act
	}
	t.credentials.recent = append(t.credentials.recent, time.Now())
	t.credentials.busy = true
	t.credentials.mu.Unlock()
	t.perm.mu.Lock()
	if t.perm.cancel == nil {
		t.perm.cancel = make(chan struct{})
	}
	gone := t.perm.cancel
	t.perm.mu.Unlock()
	// The broker records a new document before its commit closes the old
	// one's channel: checked again now, a request either sees the new
	// document and stops, or holds the channel that commit will close.
	if _, ok := t.credentialDoc(q.Doc); !ok {
		t.credentials.mu.Lock()
		t.credentials.busy = false
		t.credentials.mu.Unlock()
		r.Error("credential document refused")
		return
	}
	go func() {
		defer func() { t.credentials.mu.Lock(); t.credentials.busy = false; t.credentials.mu.Unlock() }()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		go func() {
			select {
			case <-gone:
			case <-r.Canceled():
			case <-t.proc.Done():
			case <-ctx.Done():
			}
			cancel()
		}()
		res := proto.CredentialResult{}
		if q.Op == "choose" {
			res = t.choosePassword(ctx, d, cfg, q)
		} else {
			id := ""
			set := false
			if q.Create != nil && q.Get == nil {
				id, set = q.Create.RP.ID, q.Create.RP.IDSet
			} else if q.Get != nil && q.Create == nil {
				id, set = q.Get.RPID, q.Get.RPIDSet
			} else {
				res.Error = webauthn.Errorf("NotAllowedError", "Invalid request")
			}
			if res.Error == nil {
				domain, e := webauthn.CallerDomain(d.URL.Scheme, d.URL.Hostname())
				if e == nil {
					id, e = webauthn.ResolveRPID(domain, id, set)
				}
				if e != nil {
					res.Error = e
				} else if !engine.PasskeyPolicyAllows(d.URL, d.PermissionsPolicy, q.Create != nil) {
					res.Error = webauthn.Errorf("NotAllowedError", "Permissions Policy blocks WebAuthn")
				} else if !netload.IsPotentiallyTrustworthy(d.URL) {
					res.Error = webauthn.Errorf("SecurityError", "Insecure origin")
				} else {
					res.Create, res.Get, res.Error = engine.BrokerPasskey(ctx, cfg, d.Origin, id, q.Create, q.Get)
				}
			}
		}
		if _, ok := t.credentialDoc(q.Doc); !ok || ctx.Err() != nil {
			res = proto.CredentialResult{Error: webauthn.Errorf("NotAllowedError", "Document ended")}
		}
		r.Reply(proto.KCredentials, proto.EncodeCredentials(res))
	}()
}
func (t *Tab) choosePassword(ctx context.Context, d broker.Doc, cfg engine.Config, q proto.Credentials) proto.CredentialResult {
	v := cfg.Vault
	ask := func(req engine.PasskeyRequest) engine.PasskeyDecision {
		req.Origin = d.Origin
		req.Cancel = ctx.Done()
		ch := make(chan engine.PasskeyDecision, 1)
		var once sync.Once
		cfg.OnPasskeyRequest(req, func(a engine.PasskeyDecision) { once.Do(func() { ch <- a }) })
		select {
		case a := <-ch:
			return a
		case <-ctx.Done():
			return engine.PasskeyDecision{}
		}
	}
	if q.FillKind == "generate" {
		// As the in-process rows (engine afRows): no generator when saving
		// passwords is off, or in a private profile or a broken vault. The
		// tab asks for its page; the browser decides.
		if cfg.Profile != nil && !cfg.Profile.Prefs().Get().OfferSavePasswords {
			return proto.CredentialResult{}
		}
		if st, _ := v.State(); st == vault.StateDisabled || st == vault.StateBroken {
			return proto.CredentialResult{}
		}
		pw := vault.GeneratePassword(vault.GenerateOptions{Rules: q.Rules, MinLength: q.MinLength, MaxLength: q.MaxLength})
		if pw == "" || len(pw) > vault.MaxPasswordLen {
			return proto.CredentialResult{}
		}
		a := ask(engine.PasskeyRequest{Kind: engine.PasskeyPrimary, Title: "Use a strong password", OKLabel: "Use password", Accounts: []engine.PasskeyAccount{{ID: "generate", Name: "Use a strong password", Detail: pw}}})
		if a.OK && a.Account == "generate" && ctx.Err() == nil {
			t.credentials.mu.Lock()
			t.credentials.generated = generatedPassword{doc: uint64(d.ID), password: pw, at: time.Now()}
			t.credentials.mu.Unlock()
			return proto.CredentialResult{Generated: pw}
		}
		return proto.CredentialResult{}
	}
	if st, _ := v.State(); st == vault.StateLocked && v.HasPrimaryPassword() {
		var verified bool
		var mu sync.Mutex
		tries := 0
		a := ask(engine.PasskeyRequest{Kind: engine.PasskeyPrimary, Title: "Unlock saved passwords", OKLabel: "Unlock", Password: true, CheckPassword: func(pw string) error {
			mu.Lock()
			defer mu.Unlock()
			tries++
			if tries > 5 {
				return engine.ErrPasskeyAttempts
			}
			e := v.Unlock(pw)
			if e == nil {
				e = v.VerifyPrimaryPassword(pw)
			}
			verified = e == nil
			return e
		}})
		mu.Lock()
		ok := verified
		mu.Unlock()
		if !a.OK || !ok {
			return proto.CredentialResult{}
		}
	}
	if q.FillKind == "address" {
		return t.chooseAddress(ctx, cfg, ask)
	}
	matches := v.Matches(d.Origin)
	req := engine.PasskeyRequest{Kind: engine.PasskeyPrimary, Title: "Fill saved password", OKLabel: "Fill"}
	for _, m := range matches {
		if len(req.Accounts) == 8 {
			break
		}
		req.Accounts = append(req.Accounts, engine.PasskeyAccount{ID: m.ID, Name: m.Username, Detail: m.Origin})
	}
	if len(req.Accounts) == 0 {
		return proto.CredentialResult{}
	}
	a := ask(req)
	if a.OK && ctx.Err() == nil {
		for _, m := range matches {
			if m.ID == a.Account {
				v.MarkUsed(m.ID)
				return proto.CredentialResult{Username: m.Username, Password: m.Password}
			}
		}
	}
	return proto.CredentialResult{}
}

func (t *Tab) chooseAddress(ctx context.Context, cfg engine.Config, ask func(engine.PasskeyRequest) engine.PasskeyDecision) proto.CredentialResult {
	if cfg.Profile != nil && !cfg.Profile.Prefs().Get().AutofillAddresses {
		return proto.CredentialResult{}
	}
	if st, _ := cfg.Vault.State(); st != vault.StateOpen {
		return proto.CredentialResult{}
	}
	addrs := cfg.Vault.Addresses()
	req := engine.PasskeyRequest{Kind: engine.PasskeyPrimary, Title: "Fill saved address", OKLabel: "Fill"}
	for _, a := range addrs {
		if len(req.Accounts) == 8 {
			break
		}
		req.Accounts = append(req.Accounts, engine.PasskeyAccount{ID: a.ID, Name: a.Label(), Detail: a.FullName()})
	}
	if len(req.Accounts) == 0 {
		return proto.CredentialResult{}
	}
	picked := ask(req)
	if !picked.OK || ctx.Err() != nil {
		return proto.CredentialResult{}
	}
	a, ok := cfg.Vault.Address(picked.Account)
	if !ok {
		return proto.CredentialResult{}
	}
	cfg.Vault.MarkAddressUsed(a.ID)
	return proto.CredentialResult{Address: clipFillAddress(a)}
}

// presaveGenerated is how long after the user accepted a generated
// password its presave may follow (the page fills the form first).
const presaveGenerated = 10 * time.Minute

// presavePassword handles the tab's "presave" notify: keep a generated
// password the user filled, as the engine's afPresave does, so a failed or
// abandoned sign-up cannot lose it. Only the password the browser generated
// for this document, which the user accepted: the tab cannot store a login
// of its own choosing this way. It adds a login only; one with the same user
// name is kept and the submission offers the update.
func (t *Tab) presavePassword(m wire.Msg, d broker.Doc, cfg engine.Config, q proto.Credentials) {
	if m.ID != 0 || cfg.Vault == nil || cfg.OnPasswordOffer == nil || cfg.Profile != nil && !cfg.Profile.Prefs().Get().OfferSavePasswords {
		return
	}
	if len(q.Offer.Username) > vault.MaxUsernameLen || len(q.Offer.Password) > vault.MaxPasswordLen || q.Offer.Password == "" {
		return
	}
	t.credentials.mu.Lock()
	g := t.credentials.generated
	t.credentials.mu.Unlock()
	if g.doc != uint64(d.ID) || g.password == "" || g.password != q.Offer.Password || time.Since(g.at) > presaveGenerated {
		return
	}
	if st, _ := cfg.Vault.State(); st == vault.StateDisabled || st == vault.StateBroken || cfg.Vault.IsNever(d.Origin) {
		return
	}
	for _, l := range cfg.Vault.Matches(d.Origin) {
		if l.Kind == vault.MatchExact && l.Username == q.Offer.Username {
			return
		}
	}
	// The vault may have to ask the OS keyring, which can prompt: off the
	// mux worker, as the engine takes it off the page loop.
	go cfg.Vault.SaveLogin(d.Origin, q.Offer.Username, q.Offer.Password, true)
}

func clipFillAddress(a vault.Address) *proto.FillAddress {
	clip := func(s string) string {
		if len(s) > 1024 {
			return s[:1024]
		}
		return s
	}
	return &proto.FillAddress{ID: clip(a.ID), GivenName: clip(a.GivenName), AddlName: clip(a.AddlName), FamilyName: clip(a.FamilyName), Organization: clip(a.Organization), Street: clip(a.Street), City: clip(a.City), Region: clip(a.Region), PostalCode: clip(a.PostalCode), Country: clip(a.Country), Email: clip(a.Email), Phone: clip(a.Phone)}
}

// credentialSubmission offers to save a tab's candidate after the top-level
// form submission it went with (POST, or GET for a method=get form), if the
// server accepted it (a rejected login offers nothing; the candidate is
// spent either way). Script logins (fetch/XHR) are not seen as document
// navigations and offer nothing.
func (t *Tab) credentialSubmission(q broker.NetRequest, d broker.Doc, ok bool, resp *netload.Response) {
	if q.Dest != netload.DestDocument || q.Method != "POST" && (!q.FormSubmit || q.Method != "GET" && q.Method != "") {
		return
	}
	if resp == nil || resp.Status < 200 || resp.Status >= 400 {
		t.credentials.mu.Lock()
		t.credentials.offer = nil
		t.credentials.mu.Unlock()
		return
	}
	t.credentials.mu.Lock()
	offer := t.credentials.offer
	t.credentials.offer = nil
	// No time-based re-offer throttle: the vault's Classify already
	// refuses an identical login, and an update offer (same username,
	// new password) must reach the UI as it does in one process.
	if offer == nil || time.Since(t.credentials.candidateAt) > 30*time.Second || offer.Doc != uint64(q.Client) {
		t.credentials.mu.Unlock()
		return
	}
	if !ok || uint64(d.ID) != offer.Doc || d.Parent != 0 || d.Sandbox || d.Origin == "" {
		t.credentials.mu.Unlock()
		return
	}
	t.credentials.mu.Unlock()
	cfg := t.o.Credentials
	if cfg.Vault == nil || cfg.OnPasswordOffer == nil || cfg.Profile != nil && !cfg.Profile.Prefs().Get().OfferSavePasswords {
		return
	}
	o := offer.Offer
	o.Origin = d.Origin
	kind, old := cfg.Vault.Classify(o.Origin, o.Username, o.Password)
	if kind == vault.OfferNone {
		return
	}
	o.Update = kind == vault.OfferUpdate
	o.OldUsername = old.Username
	cfg.OnPasswordOffer(o)
}
