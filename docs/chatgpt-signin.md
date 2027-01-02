# Sign in with ChatGPT (experimental)

In a regular Ombrine window, open **Settings → AI assistant**.
On Android, choose **Continue with ChatGPT in Ombrine (experimental)**
to open a dedicated Android WebView without leaving the app. If OpenAI
asks for a security key, tap your NFC key or connect it over USB.
Return to Ombrine and reload Settings when the sign-in screen closes.
Select an account/model in the assistant panel.

For federated sign-in (Google, Microsoft, Apple) or if the embedded
screen fails, use **Continue with ChatGPT in another browser**. On desktop
Ombrine delegates to the OS's default browser. Native hardware key support
in ordinary Ombrine tabs is not part of this feature.

The embedded screen uses a separate WebView storage directory, clears
its cookies/storage and gives the top-level OpenAI authentication origin
an origin-targeted message channel for assertion requests. It never uses
an unrestricted JavaScript interface.
Embedded OAuth and physical keys require an end-to-end device smoke test.

This provider uses eligible ChatGPT plan usage and namespaced browser tools.
Tools require the existing assistant permissions. YOLO skips routine prompts
but still asks for consequential actions; JavaScript also requires the eval
permission. Remote MCP tools are not enabled for this provider. It does not
use API-key billing, import ChatGPT history or run Codex coding sessions. Existing
providers are unchanged. Sign-out attempts to revoke the renewable
session and clears local tokens. You can also disconnect Ombrine in
ChatGPT Settings. Credentials use a separate protected profile store;
without an OS keyring the session lasts only until Ombrine closes.

The OAuth loopback callback binds to IPv4 localhost only, checks state,
and shuts down after use, cancellation, or timeout. Code exchange uses
PKCE; identity is verified against OpenAI's pinned issuer and JWKS URL.
Only the fixed OpenAI API endpoint receives plan tokens. No new Go module
is needed. Mock coverage: `go test ./assistant -run TestChatGPT`.
