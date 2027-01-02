package shell

import (
	"browser/platform/internal/hostsvc"
	"net/url"
	"runtime"
)

// OpenChatGPTAuthorization delegates the application's OAuth page to
// the operating system. Never use this for web content or arbitrary URLs.
func OpenChatGPTAuthorization(raw string) error {
	if !validChatGPTAuthorization(raw) {
		return ErrUnsupported
	}
	return openBrowserURL(raw)
}

func validChatGPTAuthorization(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 8192 || u.Scheme != "https" || u.Host != "auth.openai.com" || u.User != nil || u.EscapedPath() != "/api/accounts/authorize" || u.Fragment != "" {
		return false
	}
	return true
}

// OpenChatGPTInApp is opt-in and only implemented by the Android shell.
func OpenChatGPTInApp(raw string) error {
	if runtime.GOOS != "android" || !validChatGPTAuthorization(raw) {
		return ErrUnsupported
	}
	if h := hostsvc.Get(); h != nil {
		if o, ok := h.Opener.(interface{ OpenChatGPTLogin(string) error }); ok {
			return o.OpenChatGPTLogin(raw)
		}
	}
	return ErrUnsupported
}
