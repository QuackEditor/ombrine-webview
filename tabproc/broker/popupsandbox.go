package broker

import (
	"net/http"
	"slices"
	"strings"

	"browser/internal/csp"
)

// PopupSandbox holds the allowances carried into a sandboxed popup.
type PopupSandbox struct {
	On    bool
	allow uint16
}

// Keep these tokens in sync with the engine's sandbox attribute parser.
var sandboxTokens = [...]string{
	"allow-scripts",
	"allow-same-origin",
	"allow-forms",
	"allow-top-navigation",
	"allow-top-navigation-by-user-activation",
	"allow-popups",
	"allow-popups-to-escape-sandbox",
	"allow-modals",
	"allow-downloads",
	"allow-pointer-lock",
}

// ParsePopupSandbox recognizes only the first 64 tokens, as the engine does.
func ParsePopupSandbox(on bool, allow string) PopupSandbox {
	policy := PopupSandbox{On: on}
	if !on {
		return policy
	}
	for i, token := range strings.Fields(strings.ToLower(allow)) {
		if i >= 64 {
			break
		}
		if index := slices.Index(sandboxTokens[:], token); index >= 0 {
			policy.allow |= 1 << index
		}
	}
	return policy
}

func (p PopupSandbox) blocks(token string) bool {
	index := slices.Index(sandboxTokens[:], token)
	return p.On && (index < 0 || p.allow&(1<<index) == 0)
}

func (p PopupSandbox) restrict(other PopupSandbox) PopupSandbox {
	if !p.On {
		return other
	}
	if !other.On {
		return p
	}
	allow := p.allow & other.allow
	// Either top-navigation token permits activation-gated top navigation
	// when combined with the other token in an inherited policy.
	const top, activatedTop = 1 << 3, 1 << 4
	if allow&top == 0 && p.allow&(top|activatedTop) != 0 && other.allow&(top|activatedTop) != 0 {
		allow |= activatedTop
	}
	return PopupSandbox{On: true, allow: allow}
}

func (p PopupSandbox) tokens() string {
	var tokens []string
	for i, token := range sandboxTokens {
		if p.allow&(1<<i) != 0 {
			tokens = append(tokens, token)
		}
	}
	return strings.Join(tokens, " ")
}

func (d *Doc) applySandbox(policy PopupSandbox) {
	d.sandboxPolicy = policy
	d.Sandbox = d.Sandbox || policy.blocks("allow-same-origin")
	d.DownloadsBlocked = d.DownloadsBlocked || policy.BlocksDownloads()
	d.ModalsBlocked = d.ModalsBlocked || policy.blocks("allow-modals")
}

// PopupAllow intersects the child's sandbox claim with the opener's
// broker-owned restrictions. A claim of sandbox escape cannot authorize
// it: the child may run without the sandbox only when the opener's own
// policy has allow-popups-to-escape-sandbox (as the token does in one
// process, for a sign-in popup a sandboxed embedder opens); otherwise a
// popup that claims not to be sandboxed is refused.
func (d Doc) PopupAllow(sandboxed bool, claimed string) (string, bool) {
	policy := d.sandboxPolicy
	if policy.blocks("allow-popups") || d.Sandbox && !policy.On || policy.On && !sandboxed && policy.blocks("allow-popups-to-escape-sandbox") {
		return "", false
	}
	return policy.restrict(ParsePopupSandbox(sandboxed, claimed)).tokens(), true
}

// BlocksDownloads checks the popup policy even before its first commit.
func (p PopupSandbox) BlocksDownloads() bool {
	return p.blocks("allow-downloads")
}

func cspSandboxPolicy(h http.Header) PopupSandbox {
	var policy PopupSandbox
	for _, value := range h.Values("Content-Security-Policy") {
		list := csp.NewList(csp.ParseHeader(value, csp.Enforce, csp.Self{})...)
		for _, tokens := range list.SandboxTokens() {
			policy = policy.restrict(ParsePopupSandbox(true, strings.Join(tokens, " ")))
		}
	}
	return policy
}
