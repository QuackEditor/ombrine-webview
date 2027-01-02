# Apps and games

## Desktop implementation

Ombrine 1.0 includes local apps and games, AI-built previews and the
**App Library** at `about:apps`. Open it from the toolbar or menu.
**My apps** lists installed apps. Search by name, mark favorites, or
use the recent and category views. The address bar also suggests apps.

Choose **Create an app** to describe an offline app in a new AI chat
tab. Try the preview, return to the chat for changes, then choose
**Save as new app** in the preview menu. Saving and updating are browser
actions; the model cannot accept them for you. **Edit app with AI**
sends the supported local app's source to your selected provider when
you send a message. Saved app data stays on this device. An imported
offline app must first be copied to edit it. See
[Build an offline app](assistant.md#build-an-offline-app).

**Undo** and **Version history** restore files and saved tests, keeping
app data in place. Restoring creates a new version. You can rename,
duplicate or delete a local app. Deleting also deletes its data.

**Export** shares source as a `.ombrine` package, without saved app data,
settings or chat history. **Import an app** reviews a package before
installing it with empty storage. Signed releases can update an
existing copy when the signing key matches and the release number
increases. The review asks before new code can use that copy's data.
A matching key proves continuity, not the sender's identity. You can
install a separate copy instead.

**Discover** and **Updates** use the official catalog at
`https://apps.ombrine.org/catalog/`, signed with Ombrine's release key
(the key that signs the update notice and the APK), unless you start the
browser with another one (`-app-catalog`, see
[the command line](command-line.md#app-catalogs)). The browser fetches it
only when you open or refresh these views, and checks its signature,
sequence, expiry and each package's size and hash. Catalogs require the
configured RSA signature; an ML-DSA signature is also required when its
public key is configured. App releases use their own signing keys. A
catalog may come from HTTPS or a trusted local bundle. With
`-app-catalog off` these views cannot fetch apps; importing still works.
There is no automatic app update. A bundled offline entry can open on
first use. Online entries need review of their servers first.

New tabs show up to eight apps. Each starts as a shortcut. To make
one interactive, choose a size offered by the app and click **Apply**.
Live tiles take priority over shortcuts. A visible tile runs in its
own tab process, with eight slots shared across windows. Click the tile
to give it keyboard input. Tab or Escape returns control to the browser.
The title opens the full app even if the tile cannot start. Builds
without tab processes use shortcuts.

With tab processes enabled, each regular app tab gets a dedicated
process. The browser binds it to one installed revision, checks network
requests and owns persistent storage. Changes retire the old process.
Private app tabs still use the in-process engine.

Sandboxed offline apps have a 16 MiB IndexedDB snapshot limit per storage
bucket. If two tabs edit the same bucket, the stale writer must reload
before saving again. Cache API storage and WebSockets are unavailable
in app processes. Tile reordering, encrypted exports of saved data,
the general app-editing MCP tools and the public library submission
workflow below remain planned. This section describes the shipped UI;
the design below is a target, not a list of available commands.

## Design

The following records the design for the 1.0 apps release and later work.
Where it differs from the implementation above, it remains planned.
Proposed 2026-12-29 as "local apps", reviewed
(Neon, Codex Sol), checked by simulated walkthroughs, then simplified
the same day into small sandboxed widgets and games on the owner's
request: users want little complexity and very clear security
boundaries. Renamed "apps and games" in the UI on 2026-12-30.

## Goal

Let people keep small things inside Ombrine: a clock, notes, a to-do
list, a timer, a calculator, the weather, a game. The built-in assistant
can make and fix them. They live as tiles on the new-tab page and can
open in a full tab. Later, reviewed apps and games can be installed
from the Ombrine Library.

In the UI they are **apps and games** (the button, the page, the
library). In this note "app" means both: a game is an app that
usually opens full-tab.

Non-goals:

- Apps. Big programs, and programs that keep your data **and** reach
  the internet (a synced shopping list, a cloud notes app), stay
  websites.
- Browser extensions. An app sees only itself: no pages, tabs or
  browser data.
- Background work. An app runs only while it is on screen.
- Automatic updates. The browser looks for new versions only when the
  user presses **Check for updates**, and never installs by itself.

## The rules

These are the user's contract, and the UI says them in these words.

1. **An app is small and does one thing.** At most 20 MiB of files.
2. **There are two kinds, and an app never changes kind.**
   - **Offline** (the default): it never reaches the internet, and that
     can't be turned on. It keeps your data: notes, lists, game saves.
   - **Online**: it reads from the servers it lists, which you approve
     once when you add it. It remembers only its settings (a city, a
     unit, a key you typed), at most 16 KiB.

   In short: **offline apps keep your stuff; online apps see the
   internet but only remember their settings.**
3. **The assistant changes offline apps freely. It changes an online
   app only after you say yes** (see "The assistant makes apps").
4. **An app runs only while you can see it**: as a tile on the new-tab
   page, or in its tab. Nothing runs in the background.
5. **An app never gets**: websites opened from it, cookies or your
   sign-ins, saved passwords or payment data, camera, microphone,
   location, reading the clipboard, or another app's data.

A badge drawn by the browser (not by the app) shows the app's
name and kind on every tile and tab: **Offline** or **Online: 2
servers**.

## Why two kinds

A program that holds your data and can reach a server can send the one
to the other. Every protection around that (per-server grants, prompts
before the assistant writes, checks for withdrawn versions, encrypted
data files) is complexity the user has to understand. Splitting the two
removes the case:

- an offline app may hold anything, because nothing can leave it;
- an online app may reach its servers, because it holds almost
  nothing: its settings, which the user typed for that purpose.

What an app shows on screen can't leave it either: it can't open a
website, and the user is the only way out (copying text).

## Where apps live

- **The new-tab page** shows the user's apps as live tiles, in three
  sizes (small, wide, large), above the shortcuts to sites
  (`engine/newtabpage.go`). The user adds, moves, resizes and removes
  tiles there. A tile's **Open** puts the app in its own tab, which
  is how games are played.
- **The Apps and games button** on the toolbar (`ui/toolbar_custom.go`
  `toolbarOptional`, hideable): **Most used** first, then **All apps
  and games** (`about:apps`), **Browse the library** and **New**. It
  is there from the start, so a new user finds the library.
- **`about:apps`**: the list, with **Open**, **Add to new tab**,
  **Export**, **Undo last change**, **Delete**, and for library apps
  **Copy library link**; **New** (blank, a template, or "Ask the
  assistant"); **Import**; **Browse the library**; **Check for updates**.
  It is a script-free internal page (`engine/internalpages.go`), so web
  pages and agents can't open it.
- The ☰ menu, the address bar (it suggests apps by name) and
  bookmarks.

"Most used" counts openings over the last 30 days, kept in the profile
and never sent anywhere; private windows don't count, and clearing
history clears it.

**Live tiles.** Tab isolation has no out-of-process frames
([tab-isolation.md](tab-isolation.md)), so a tile can't be a frame of
the new-tab page. Each live tile is a small app document in its own
sandboxed process, which sends its frames to the browser like a tab,
and the browser draws them in the new-tab page. At most 8 tiles run at
once; others (and all tiles when the process cap is reached, or on
phones) show their last picture until clicked. Tiles stop when the
new-tab page is hidden. Tiles get pointer and keyboard input only when
clicked, and never the new-tab page's. An online tile contacts its servers
each time the new-tab page shows it, so those servers learn when the
user opens a new tab; the tile's badge says it is online.

## Identity: the app: scheme

Each app has an ID and is served at `app://<id>/`.

- Local apps (made or imported): 26 characters of RFC 4648 base32 in
  lowercase (`a`–`z`, `2`–`7`), 130 random bits, e.g.
  `app://k3vqm7xdprtuwyzbcefghjn4a5/`.
- Library apps: `s` and 32 characters of the same alphabet, from
  SHA-256 of `ombrine-widgets:` and the app's short name. The lengths
  keep the namespaces apart, and the ID never changes, so updates keep
  the data.

`internal/whatwgurl` special-cases `app` after the standard parse
(`widget.go`): the host is lowercased and must match the ID grammar
(`internal/widgetid`); no userinfo, port, percent-encoding, dots,
backslashes or Unicode (an empty port, `app://<id>:/`, is dropped as
the standard does, so it serializes the same); `.` and `..` segments,
encoded ones included, are resolved by the standard, and a segment that
decodes to a separator or NUL is refused; a URL setter that would leave
an invalid app URL is undone, and redirects go through the same
parser.

`app://<id>` is a tuple origin, so each app has its own storage
and permissions, and every consumer must agree, with round-trip tests
(JS `URL`, Go `url.URL`, serving, storage, permissions):

| Consumer | Change |
|---|---|
| `internal/origin` | tuple origin for `app:` |
| `internal/whatwgurl` | host grammar; `BlobInner` accepts `app:` (today http and https only, `neturl.go`) |
| `netload.IsPotentiallyTrustworthy` | `app:` is a secure context |
| `profile.SiteKey` | `app://<id>`, scheme-qualified (today "" for unknown schemes, `prefs.go`) |
| `profile.SiteOf`, storage keys | already work (`buckets.go`) |
| `tabproc/broker` `validURL` | accept `app:` for the browser's own records only |
| BroadcastChannel, Web Locks | keyed by origin already; tests only |

Another app is cross-site and cross-origin; requests between apps
are refused. Service workers, background sync and push never apply
(`webapi/sw_registry.go` `swSchemeOK` and `webapi/sw_container.go` stay
http(s) only, even once `app:` is a secure context). WebRTC is off
for `app:` documents (`engine/rtc.go`). There is no cookie jar.

Why not `file:` pages: a `file:` page has an opaque origin, so its
storage lives in page memory only (`engine/storagekey.go`); giving
`file:` a lasting origin would let every HTML file on disk share one
store.

## What leaves an app

Under tab isolation an app's process has no network; every request,
navigation, WebSocket and DNS lookup goes through the broker in the
browser process. **The broker is the one place this is enforced**, from
its own records (which app, which version, which kind, which
servers), never from what the tab claims, and before any DNS lookup or
connection. In single-process mode and on iOS the same policy function
runs in netload and the other places a request starts; that setup is
weaker, and tests run in both modes.

| Path | Offline | Online |
|---|---|---|
| fetch, XHR, EventSource | refused | only its listed `https://` servers, checked on every redirect |
| WebSocket | refused | only its listed `wss://` servers |
| images, fonts, media | own files, `data:`, `blob:` | also its listed `https://` servers |
| CSS | own files, `data:`, `blob:` | own files only: a stylesheet can pull in more |
| scripts, modules, workers, Wasm | own files only | own files only: a server never supplies code |
| `sendBeacon`, `fetchLater`, keepalive, prefetch, preconnect, ping, CSP reports, WebTransport, WebRTC | refused | refused |
| navigation, `window.open`, links, forms, frames, `mailto:` and other protocols | refused, except within the app | the same |
| downloads | only files the app made, after the user confirms | the same |

- A listed server is an exact `https://host[:port]` or `wss://`
  origin in canonical form (no `:443`): no paths, wildcards or plain
  http. Loopback, private and
  link-local addresses stay blocked at the connection
  (`netload/localnet.go`), whatever the list says.
- CORS applies, with `Origin: app://<id>`. A library app's origin
  is the same for every user; a local app's is random, so its
  servers must allow any origin.
- `blob:`, `data:`, `about:blank` and `srcdoc` documents and workers
  made by an app keep its limits.
- A link the app wants to show (a donation page, a source) is shown
  as text with a copy button; templates and the assistant do this.

**Storage by kind.** An offline app has localStorage, IndexedDB and
Cache API, up to 256 MiB, persisted (never evicted for websites,
`profile/buckets.go` `protected`). An online app has localStorage
only, 16 KiB, and no IndexedDB, Cache API, OPFS or file pickers. Both
survive restarts and updates. "Clear browsing data" skips app data
unless the user ticks "Data of apps and games".

## Web pages can't reach or detect apps

- Requests and navigations from web content to `app:` URLs are
  refused before the app is looked up, with the same error whether
  or not it exists: links, `window.open`, frames, images, fetch, CSS,
  workers, redirects, prefetch.
- Browser services working for a page (favicons, thumbnails) keep the
  page's authority, so they can't fetch `app:`.
- App visits are never visited links, referrers or timing entries
  for web pages.
- Only the browser opens an app: the new-tab page, the button,
  `about:apps`, the address bar, a bookmark. Clicks by a page script
  or an agent don't count as the user's.

Timing on a shared CPU isn't covered, especially in single-process mode
([security-model.md](security-model.md)); random local IDs help.

## Processes and serving

Under tab isolation an app never shares a process with a web page or
another app, even at the process cap. The broker binds each document
to the app, its version and its kind; documents of an older version
or a deleted app are refused, and a change of files reloads the
app's tiles and tabs.

The browser serves the files from the profile
(`netload.Loader.RegisterScheme`, and the broker under tab isolation):
`start` from the manifest, or `index.html`; MIME types from a fixed
table, always `nosniff`; unknown extensions as
`application/octet-stream`. Every response carries a CSP the app can
tighten but not loosen:
`default-src 'self' data: blob:; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'`,
with an online app's servers added to `connect-src`, `img-src`,
`font-src` and `media-src`. The browser enforces the same limits
itself; the CSP is the message a developer sees in the console.

## Files, undo and limits

A new package, `profile/widgets`, keeps an index
(`<profile>/widgets/index.json`, written atomically) and one
`profile/idb/kv` store per app with content-addressed file bodies.

| What | Limit |
|---|---|
| apps per profile | 200 |
| files per app | 500 |
| one app's files | 20 MiB |
| one file | 10 MiB |
| path | 256 bytes, `[A-Za-z0-9._-/]`, no `.` or `..` segments |
| offline data | 256 MiB per app |
| online settings | 16 KiB of localStorage |

**Undo last change** goes back to the files before the latest change
(an assistant write, an import over it, an update), and again, up to the
last 20 changes. It changes files only.

Containers keep their own app data, as for sites; the app list is
the same in every container. Private windows can show apps with
empty data in memory, change no files, and leave no trace.

## The manifest

`widget.json`, next to `index.html`, optional, strict, bounded and
fuzzed:

```json
{
  "name": "Rain or not",
  "version": "1.0.0",
  "kind": "online",
  "servers": ["https://api.open-meteo.com"],
  "start": "index.html",
  "icon": "icon.png",
  "sizes": ["small", "wide"],
  "license": "MIT",
  "ai": true,
  "category": "tools"
}
```

`kind` is `offline` (the default) or `online`; `servers` is allowed only
for online apps. `sizes` lists the tile sizes it supports, and
`"tab"` alone means it opens only in a tab (most games). Unknown keys
are ignored; a bad `name`, `kind`, `servers` or `start` fails the
import.

The kind is fixed when the app is made or added. To go from offline
to online, the user makes a new online app; the old one's data
doesn't move. An online app's server list can change only with the
user's yes, in a browser prompt that lists the servers.

## The assistant makes apps

New tools in the `agent` package, under a new scope `apps` ("Make
and change your apps and games"), on by default for the built-in
assistant, opt-in for attached MCP agents, and off with `-mcp` unless
named:

| Tool | Does |
|---|---|
| `app_create` | new app (name, kind, template) and opens it in a tab |
| `app_list` | apps: ID, name, kind, size |
| `app_files` | files of one app |
| `app_read` | read a file in bounded slices |
| `app_write` | write one or more files as one change (text, or base64 up to 2 MiB per call, under the 4 MiB MCP message limit in `mcp/server.go`), then reload it and return new console errors |
| `app_edit` | replace exact text, the same way |
| `app_undo` | undo the last change |

They reach only local apps' files in the profile, never the real
filesystem, and aren't offered in private windows. Library apps
change only by the user: **Make a copy** gives a local app with
credit to the original. The built-in assistant gets `browser_console`
and `browser_evaluate` on its own local apps' tabs.

**Offline apps: no questions.** Writes, edits, undo and running
JavaScript in an offline app never ask, in any mode (owner decision
2026-12-29: vibecoding, and Stop is the control). Nothing can leave an
offline app, so bad code can only break that app or its data.

**Online apps: one yes per chat.** The first change to an online
app in a chat asks: "Let the assistant change Rain or not? It can
reach the internet." The yes lasts for that chat until the chat reads a
web page, a tab, another app or an MCP result; then the next change
asks again. A chat that read a page can't carry it into an online
app silently. YOLO mode skips this prompt like the others.

The assistant can't make an app online or add a server: creating an
online app, or a longer server list, is a browser prompt to the user.

The system prompt tells the model the rules: one thing per app,
local files only, no CDN code, the two kinds, data in offline apps
only, links as text, no background (a request for alerts gets a plain
explanation). On an app's tab the panel's quick actions become **Fix
errors**, **Add a feature** and **Check for the library**.

## Prompt injection

A web page, an MCP result or an app's own text can carry instructions
that take over the model. Tab isolation doesn't stop that, since the
assistant acts in the browser process with the user's authority; it
does contain the code the assistant writes.

| Attempt | What stops it |
|---|---|
| plant code in an offline app that sends its data or what the chat read | the app can't reach anything |
| plant code in an online app that sends what the chat read | the change asks, and a yes ends when the chat reads a page |
| read an app's data and take it to a website | the data-flow prompts ([assistant.md](assistant.md)): `app://<id>` counts as a site |
| make an app online, or add a server | only the user can, in a browser prompt |
| break an app, erase its data, draw a fake sign-in | not stopped: Undo restores the files; the badge, no autofill and no way out limit phishing |
| instructions inside an app's text | what the assistant reads from an app is marked untrusted, like page content |

The data-flow prompts are a best effort, and YOLO mode has none. This
boundary gets its own review by two independent reviewers (see
"Security work").

## Sharing

**Export** writes one `.omb` file: a ZIP of the current files and
`widget.json`, after a scan for secrets (keys and tokens in the code
are public to anyone who gets the file). For an offline app, **Include
my data** (off by default) adds its data, encrypted with a passphrase
using the envelope of profile backups (`profile/backup`); that is also
how a user backs up game saves or moves them to another computer. The
profile backup itself records only which library apps were
installed.

**Import** reads the file through `internal/ziplimit` (archive at most
64 MiB, no symlinks, valid paths) and the limits above, staged and
committed atomically. An import always gets a new local ID; it can
replace an existing app's files only when the user picks that app
and confirms that the new code gets its data. Data in the file is
restored only after the passphrase, into the app the user picked,
read record by record within the app's limit.

**One installer.** Opening an `.omb` from the downloads list, the
operating system, drag and drop or `about:apps` shows the browser's
installer, never another program, and it never installs by itself. It
shows the name, kind, servers, size and, only when the browser checked
the file against the signed catalog, "From the Ombrine Library" with
the publisher; otherwise "Not from the Ombrine Library. Add it only if
you trust who sent it." Cancel is the default, accepting needs a fresh
click after a short delay, web pages can't cover it, and no agent can
accept it, even in YOLO mode.

## The Ombrine Library (later)

The **Ombrine Library** is the collection of reviewed apps and games
at `apps.ombrine.org`; its **catalog** is the signed list of what it
holds (`catalog.json`). Nothing of it is in the browser's Git
repository, and the browser ships with no apps.

- `github.com/ombrine/apps` holds each app's source in its own
  folder, added by pull request and reviewed like code.
- A GitHub Pages workflow publishes the website: static pages, text
  escaped, images re-encoded, no contributed code running on the site.
- Packages are GitHub Release assets built from the reviewed source.
- The owner signs the catalog on their own machine; no build, pull
  request or account can trigger a signature.

**The catalog** reuses the release manifest's mechanisms
(`internal/updates`: pinned keys, increasing sequence, expiry) with its
own schema, keys and domain string (`Ombrine Library catalog v1`); both
signature algorithms are required, and it is valid for 90 days. For
each app it binds the short name and ID, publisher, name, kind,
servers, version, package SHA-256 and size, labels and withdrawal
records. The browser installs or updates a library app only from a
package matching a signed entry, never goes backwards in version, and
treats a different kind or server list as an error.

**Withdrawals.** An app can be **removed** (it keeps working, and
`about:apps` says so) or **blocked** (malware or abuse: the browser
stops it and offers to delete it; its data is never deleted without
asking). The browser applies them when it fetches the catalog: when the
user browses the library or presses **Check for updates**. Since online
apps hold only settings and offline apps can't send anything,
waiting for the next check is acceptable.

### The welcome page

The library's home page borrows zombo.com's promise (1999), as
`about:zombo` does, though the library's value is its limits. Text for
`apps.ombrine.org`:

> **Welcome to the Ombrine Library.**
>
> You can do anything here. Anything at all. The only limit is
> yourself.
>
> Everything is free. We keep our usual percentage of that.

### The user track

1. **Find**: **Browse the library** from the button, the new-tab page or
   `about:apps`, or the website. Lists by category, **New**,
   **Recently updated**, filters for **Offline** and **Made with AI**.
   Each page shows the title image, description, kind and servers with
   the reasons, labels, license, size and last review date. No ratings
   (they need accounts or telemetry).
2. **Try or add**: **Try** runs the app once in a temporary tab,
   like a private window (empty data, nothing kept, not added; an
   online app's servers are still approved first). **Add** opens the
   installer, where an online app's servers are approved.
3. **Use**: it appears on the new-tab page and in the button.
4. **Update**: **Check for updates** shows what changed (the browser's
   own summary and the author's changelog). An app that is open
   reloads after **Update now**. Undo goes back.
5. **Share**: **Copy library link**, or **Export**.
6. **Remove**: **Delete** says what data is lost and offers **Export**
   with data first.

Browsing the library is visiting a website; the catalog fetch sends
nothing but the request.

## Submitting to the library

This section becomes the `CONTRIBUTING.md` of `github.com/ombrine/apps`.
No git or programming knowledge is needed.

**The developer track.**

1. **Make** it with the assistant, from a template, by hand (files in a
   folder and `ombrine -pack-app <dir>`), or with **Make a copy** of
   a library app (credited in `NOTICE`; it must change something
   visible).
2. **Test** offline, after a restart, at each tile size.
3. **Prepare for the library** in `about:apps` asks for the short
   name (and says if it is taken), name, summary, description, category
   and license; asks whether an AI model wrote a significant part; takes
   the title image and screenshots by rendering the app at 1280 × 720
   (or the author's files); runs the secret scan and the validator; and
   writes the folder to Downloads with upload instructions and the pull
   request text.
4. **Submit**: fork `ombrine/apps` on GitHub, upload the folder into
   `apps/`, open a pull request. To change it after review, prepare
   again and upload to the same branch. The GitHub account of the first
   accepted pull request is the app's **publisher**; only it (and
   accounts it lists in `MAINTAINERS`) can update it. Everything in a
   pull request is public, so authors under 18 shouldn't use their real
   name.
5. **Review**: CI runs the validator and comments the result (file and
   rule, in plain words). The owner reads the code, tries it, asks
   questions, and says why it is accepted or refused.
6. **Publish**: after the merge, the publishing workflow builds the site
   and package and writes a release record; the owner checks it and
   signs the catalog. One or two days is normal.
7. **Update**: raise `version`, write the changelog, pull request
   touching only the app's folder. Every update gets the same
   review.

**One validator** in Go, the same in the browser (**Check for the
library**, `app_check`), on the command line (`ombrine -check-app
<dir>`, exit 0 pass, 1 problems, 2 error, `-json`) and in CI, pinned to
a browser version.

**The pipeline is hostile-input safe**: pull-request checks run the
validator from the default branch, read-only, with no secrets, never
running contributed code or using `pull_request_target`; a pull request
touching anything outside one folder fails; images, JSON and ZIP files
are bounded and re-encoded; publishing runs only from merged commits;
maintainers use strong two-factor authentication.

### What each app provides

| Item | Rules |
|---|---|
| **Short name** | 3–30 characters, `a`–`z`, digits, single hyphens, starting with a letter. Folder name, page address (`apps.ombrine.org/rain-or-not/`) and source of the ID, so it never changes and is never reused. Reserved: `ombrine`, `admin`, `api`, `www`, `new`, other projects' and brands' names. |
| **Name** | At most 30 characters, no emoji or tagline, no "Ombrine", imitating nothing and nobody. |
| **Description** | English. A summary of at most 80 characters, and up to 2,000 characters of plain text saying what it does now and why it needs each server. Translations welcome. |
| **Title image** | `title.png`, 1280 × 720, at most 1 MiB, showing the app, little text. Up to five screenshots, same size. |
| **Icon** | `icon.png`, 256 × 256, at most 256 KiB. |
| **Code** | Every file it uses, readable. |
| **License** | Compatible with Apache-2.0, in `LICENSE` and the manifest. |
| **Manifest** | `widget.json` with `name`, `version`, `kind`, `start`, `license`, `servers` if online, `"ai": true` if an AI model wrote a significant part. |

Folder: `widget.json`, `LICENSE`, `README.md`, `title.png`, `icon.png`,
optional `NOTICE`, `MAINTAINERS` and screenshots, `app/` (the files),
and `src/` if `app/` is generated.

### Code

- **Everything ships in the package**: no code, styles or fonts from
  other sites. Data from listed servers is fine.
- **Readable**: no obfuscation; generated code comes with its sources in
  `src/` and build steps, unminified. The owner reviews the sources.
- **Honest servers**: each one listed and explained; no server that
  stores what anyone sends it.
- **Third-party code** from release versions, with its license, in
  `NOTICE`.
- **Privacy**: no tracking, analytics, ads or fingerprinting.
- **Flashing images** are warned about before they start.
- **No harm**: no malware, mining, phishing, or attempts to get around
  Ombrine's limits.

**Made with AI** is welcome, shown on the page. The author answers for
the app: review questions, fixes, upkeep, with the assistant's help
if they like. AI-made art and sounds are fine if the author may publish
them.

**Money**: library apps are free. A donation link is allowed in
`README.md` and as text in the app. No paywalls, in-app purchases or
affiliate links.

**Labels** set by the owner and signed in the catalog: **Made with AI**,
**Depends on one service**, **Uses a non-free service**, **Flashing
images**.

### License

Code: Apache-2.0, MIT, BSD-2-Clause, BSD-3-Clause, ISC, Zlib, 0BSD,
Unlicense, CC0-1.0. Assets: also CC0-1.0 or CC-BY-4.0. Fonts: also
OFL-1.1. Not accepted: GPL, LGPL, AGPL and other copyleft, CC NC, ND or
SA, or no license. Others' work keeps its copyright lines and is listed
in `NOTICE`; the author must have the right to publish everything.

### Code of conduct

For a general audience and legal in the European Union. The owner
decides what fits and may refuse or remove an app at any time. Not
accepted:

- sexual content or nudity;
- gore and graphic real-world violence (cartoon or fantasy violence in
  games is fine);
- hate, harassment, or targeting people for who they are;
- extremism, terrorism, political campaigning or propaganda;
- piracy: copyrighted games, ROMs, music, films or books without
  permission, cracks, key generators, ways around copy protection
  (emulators without such content are fine);
- recreations of existing games or apps under their names, characters,
  art or music, even renamed;
- impersonating companies, brands or people;
- gambling with real money or prizes, and paid loot boxes;
- illegal goods or services, and instructions for causing harm;
- collecting or sending data about users without their knowledge.

**Enforcement** in steps: the owner says what's wrong and gives time to
fix it; an unfixed app is removed; repeated violations remove all of
an author's apps. Malware and serious harm are blocked at once.

**Reports and notices.** Problems go to the issues of `ombrine/apps`, or
without an account to a report address on the website. Security
problems go privately through GitHub's private vulnerability reporting.
Notices of illegal content (such as copyright claims) go to the report
address; the author is told and can reply, and the owner gives reasons
for the decision, as EU rules for hosting services expect.

## Security work

Threat-model entries go in [security-model.md](security-model.md),
engine policy in `engine/SECURITY.md`, gaps in
[security-status.md](security-status.md). The feature is exposed in the
default build only after two independent security reviews, and the
assistant boundary (the tools, the online-app yes, prompt injection)
gets its own review by two independent reviewers.

Tests before exposing steps 1–6: ID and path aliases, with fuzzing of
URL parsing, the manifest, ZIP import and records; installed-versus-
missing probes from web pages; every row of "What leaves an app" for
both kinds, with redirects, DNS, derived `blob:`/`data:`/worker
documents and both process modes; online apps denied IndexedDB, Cache
API, OPFS and more than 16 KiB; a kind or server change without the
user's yes; navigation out refused in every form; stale documents
refused; apps never sharing a process; tiles not receiving the
new-tab page's input. Before the library: forged IDs and "from the
library" claims, catalog replay and expiry, package and catalog
disagreeing, agent clicks on the installer, pull request content
reaching a privileged job, crafted PNG, JSON and ZIP files, encrypted
data restored only into the chosen app.

## Plan

| Step | What | Packages |
|---|---|---|
| 1 | `app:` IDs and origins, secure context, blob origins | internal/whatwgurl, internal/origin, netload, webapi |
| 2 | file store, undo, storage by kind, clearing rules | profile/apps (new), profile, engine |
| 3 | serving, CSP, the egress policy for both kinds at the broker and in single-process mode, block and no-detect from web content, separate processes | tabproc/broker, netload, engine, webapi |
| 4 | `about:apps`, the button, live tiles on the new-tab page, badge | engine, ui, tabproc |
| 5 | import, export with encrypted data, the installer | profile/apps, engine, ui |
| 6 | assistant and MCP tools, `apps` scope, the online-app yes, templates | agent, assistant, ui |
| 7 | Ombrine Library: validator, Prepare, Browse, catalog with withdrawals, `ombrine/apps` and its pipeline, website | profile/apps, engine, ui, cmd/browser, internal/updates, ombrine/apps |

Step 3 holds before step 6. Each step does its UI strings in every
locale and its docs (ARCHITECTURE.md, assistant.md, mcp.md, a user
chapter). Text mode opens apps in tabs only. Android and iOS come
after the desktop version.

## Decisions

Owner, 2026-12-29:

1. **Apps and games, not apps**: small, one thing each, with two
   kinds and clear rules; big or synced programs stay websites.
2. **Online apps exist, if the user allows them**: their servers are
   approved by the user, and they keep only settings.
3. **They live on the new-tab page** as live tiles and open in a tab
   when needed.
4. **The UI name is "Apps and games".**
5. **The assistant never asks for offline apps**; Stop is the
   control.
6. **No background work**, no navigation out of an app, no local
   servers.
7. **The library**: the "Ombrine Library" with a signed "catalog",
   owner-moderated, Apache-2.0-compatible licenses, the code of conduct
   above, free apps only.
8. **Mobile after desktop**; the package extension is `.omb`.
9. **The scheme is `app:`** (`app://<id>/`), easier to type than
   `widget:`.
10. **The UI name is "Apps and games"** (owner, 2026-12-30): simple and
   universal. Internal names keep "widget" (`internal/widgetid`,
   `profile/widgets`, the `widget.json` manifest).

Following the reviewers' recommendations, on the owner's instruction:
online apps ask once per chat, until the chat reads something else;
the assistant changes only local apps; data travels only inside an
encrypted export; withdrawals apply at the next catalog fetch.

Also owner, 2026-12-29: the library stays at `apps.ombrine.org` and
`github.com/ombrine/apps`; no runnable demos on any website: apps
run only in the browser, and **Try** covers trying one first.
