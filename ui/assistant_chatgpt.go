package ui

import (
	"context"
	"runtime"
	"time"

	"browser/assistant"
	"browser/internal/i18n"
	"browser/platform/shell"
)

func (x *assistApp) chatAccounts() *assistant.ChatAccounts {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.chat
}

func chatGPTAvailable() bool {
	switch runtime.GOOS {
	case "android", "linux", "windows", "darwin":
		return true
	}
	return false
}

func (x *assistApp) provider(pc assistant.ProviderConfig, model, session string) (assistant.Provider, error) {
	if pc.Preset != assistant.ChatGPTPreset {
		return assistant.NewProviderSession(x.withHeaders(pc), x.key(pc.ID), model, session)
	}
	if accounts := x.chatAccounts(); accounts != nil {
		if _, ok := accounts.Account(pc.ID); ok {
			return accounts.Provider(pc.ID, pc.NoVision), nil
		}
	}
	return nil, assistant.ErrChatSignedOut
}

func (x *assistApp) chatState() (bool, string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.chatBusy, x.chatStatus
}

func (x *assistApp) cancelChatSignIn() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.chatCancel != nil {
		x.chatCancel()
	}
	return i18n.T("settings.chatgpt.cancelling", "Cancelling ChatGPT sign-in…")
}

func (x *assistApp) chatAction(op, id string) string {
	a := x.chatAccounts()
	if a == nil {
		return i18n.T("settings.chatgpt.not_ready", "ChatGPT credentials are not ready. Try again shortly.")
	}
	x.mu.Lock()
	if x.chatBusy {
		x.mu.Unlock()
		return i18n.T("settings.chatgpt.busy", "Another ChatGPT account action is in progress.")
	}
	x.chatBusy = true
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	if op != "chatout" {
		x.chatCancel = cancel
	}
	msg := i18n.T("settings.chatgpt.browser", "Finish sign-in in another browser, then return here and reload Settings to see the result. Use your security key there if offered.")
	if op == "chatinapp" || op == "chatagainapp" {
		msg = i18n.T("settings.chatgpt.in_app_pending", "Finish sign-in in the Ombrine sign-in screen. Reload Settings when you return.")
	}
	if op == "chatout" {
		msg = i18n.T("settings.chatgpt.signing_out", "Signing out… Reload Settings to see the result.")
	}
	x.chatStatus = msg
	x.mu.Unlock()
	go func() {
		defer cancel()
		var status string
		if op == "chatout" {
			revoked, err := a.SignOut(ctx, id)
			switch {
			case err != nil:
				status = i18n.T("settings.chatgpt.clear_failed", "ChatGPT requests were stopped, but the saved credentials could not be cleared. Disconnect Ombrine in ChatGPT Settings.")
			case !revoked:
				status = i18n.T("settings.chatgpt.revoke_failed", "Signed out locally. Remote revocation was not confirmed; you can disconnect Ombrine in ChatGPT Settings.")
			default:
				status = i18n.T("settings.chatgpt.signed_out", "Signed out of ChatGPT.")
			}
		} else {
			open := shell.OpenChatGPTAuthorization
			if op == "chatinapp" || op == "chatagainapp" {
				open = shell.OpenChatGPTInApp
			}
			id, models, err := a.SignIn(ctx, open, id)
			if id == "" {
				status = err.Error()
			} else {
				s := x.settings()
				pc, exists := s.Provider(id)
				pc.ID, pc.Preset = id, assistant.ChatGPTPreset
				email, _ := a.Account(id)
				label := id[len(id)-min(len(id), 8):]
				pc.Name = "ChatGPT · " + label
				if email != "" {
					pc.Name = "ChatGPT · " + email + " · " + label
				}
				if len(models) > 0 {
					pc.Models = nil
					for _, m := range models {
						pc.Models = append(pc.Models, m.ID)
					}
				}
				if exists {
					for i := range s.Providers {
						if s.Providers[i].ID == id {
							s.Providers[i] = pc
							break
						}
					}
				} else {
					s.Providers = append(s.Providers, pc)
				}
				if s.DefaultProvider == "" {
					s.DefaultProvider = id
				}
				if e := writeAssistSettings(x.prof.Prefs(), s); e != nil {
					_, _ = a.SignOut(context.Background(), id)
					status = i18n.T("settings.chatgpt.save_failed", "Could not save the ChatGPT provider settings.")
				} else if err != nil {
					status = i18n.T("settings.chatgpt.no_models", "Connected to ChatGPT, but the model list could not be loaded: {err}. Use Refresh models to try again.", "err", err.Error())
				} else {
					status = i18n.T("settings.chatgpt.connected", "Connected to ChatGPT. Select a model in the assistant panel.")
				}
			}
		}
		x.mu.Lock()
		x.chatBusy = false
		x.chatCancel = nil
		x.chatStatus = status
		x.mu.Unlock()
		x.changed()
	}()
	return msg
}

func assistPrivacyNote(s assistant.Settings, id string) string {
	name := providerName(s, id)
	h := providerHost(s, id)
	if p, ok := s.Provider(id); ok && p.Preset == assistant.ChatGPTPreset {
		return i18n.T("settings.chatgpt.tools_privacy", "Messages and page data used by enabled browser tools go to {provider} ({host}). Sensitive actions still ask in YOLO.", "provider", name, "host", h)
	}
	if h != "" {
		return i18n.T("assistant_panel.privacy_note_host", "Messages and the pages the assistant reads go to {provider} ({host})", "provider", name, "host", h)
	}
	return i18n.T("assistant_panel.privacy_note", "Messages and the pages the assistant reads go to {provider}", "provider", name)
}
