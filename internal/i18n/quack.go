//go:build quack

package i18n

import "embed"

// The WebView has no browser chrome. Use the existing source-string
// fallback without bundling the browser's translation catalogs.
var localeFS embed.FS
