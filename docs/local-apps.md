# Local apps and the app store

Status: **design, not started.** Proposed 2026-12-29. Nothing here is
implemented. The "Open decisions" section lists the choices that are
the owner's to make before work starts.

## Goal

Let people keep small HTML/JS apps inside Ombrine (a to-do list, a
calculator, a game, a dashboard) and let the built-in assistant write
and fix them. An app's files and its data (localStorage, IndexedDB,
Cache API) survive restarts, like a website's, with no server.

Later, people can share apps as files and install curated apps from an
app store on ombrine.org.

Non-goals:

- Browser extensions. An app is a page with its own origin. It gets no
  access to other pages, tabs or browser data.
- Native code. Apps are HTML, CSS, JavaScript and WebAssembly, run by
  the normal engine with the normal sandbox.
- Automatic updates. As with releases ([updates.md](updates.md)), the
  browser may tell the user about a new version but never installs one
  by itself.

## Why not file: pages

A `file:` page has an opaque origin (`internal/origin`), and storage
whose top-level origin is opaque lives in page memory only, never in the
profile (`engine/storagekey.go`). An app saved as an HTML file therefore
loses its data when its tab closes. Giving `file:` a persistent origin
would let every HTML file on disk share or read one store, which is
unsafe. Apps need their own identity.

## The app: scheme

Each app has an ID and is served at `app://<id>/`, for example
`app://k3v9q2m7x1p4r8t6w5y0z2b4c6/index.html`.

- **Origin.** `app://<id>` is a tuple origin (scheme `app`, host `<id>`,
  no port). The URL standard gives non-special schemes an opaque origin,
  so `internal/whatwgurl` and `internal/origin` must special-case `app:`,
  as Chromium does for `chrome-extension:`. Storage is keyed by this
  origin like any site's (`profile.StorageKey`), so it persists and is
  separate per app.
- **Secure context.** `app:` counts as potentially trustworthy, so
  `crypto.subtle`, IndexedDB, the Cache API and service workers behave
  as on HTTPS.
- **IDs.** 26 lowercase base32 characters (130 random bits) for apps
  created or imported locally. The ID never changes, because changing it
  would orphan the app's data. Store apps get their ID from the store
  (see "The app store").
- **Serving.** The browser process serves files from the profile. The
  MIME type comes from a fixed table of extensions, always with
  `X-Content-Type-Options: nosniff`. An unknown extension is served as
  `application/octet-stream`. Missing files return 404. Under tab
  isolation, the broker serves `app:` requests from its own records, and
  the tab never reads the profile.
- **Default policy.** Every response carries a CSP that the app can
  tighten but not loosen:
  `default-src 'self' data: blob:; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; form-action 'self'`.
  The browser enforces the same limits itself, independent of the CSP.
  The CSP is just the error message a developer sees.
- **Who can reach apps.** Only the user (address bar, `about:apps`,
  bookmarks) and the app itself can navigate to `app:` URLs. Web pages
  can't navigate to an app, frame it, load its files or tell whether it
  exists, the same rules as for `about:` pages. An app may open `https:`
  links in a new tab, always with no opener.
- **Network.** By default an app has no network at all. fetch, XHR,
  WebSocket, WebRTC, images, fonts and frames load only from its own
  origin, `data:` and `blob:`. A manifest can list HTTPS origins it
  needs (`"network": ["https://api.example.com"]`). The user approves
  that list on first run, and again whenever it grows. The browser
  enforces the list in netload, or in the broker under tab isolation.
  Requests carry `Origin: app://<id>`, so servers see that they come
  from an Ombrine app.
- **Permissions.** Camera, microphone, geolocation, notifications and
  the like are asked per app origin, as for sites, and appear in site
  settings under the app's name.

## Storage of the files

A new package, `profile/apps`, owns the app files. It is built on
`profile/idb/kv`, so writes are crash-safe:

- an index of the apps: ID, name, icon, source (created, imported,
  store), created and changed times, and the network permission granted;
- each app's files as path → bytes, plus a version history.

Limits, all checked before a write:

| What | Limit |
|---|---|
| apps per profile | 500 |
| files per app | 2,000 |
| one file | 10 MiB |
| one app's files | 100 MiB |
| path | 256 bytes, `[A-Za-z0-9._-/]`, no `.` or `..` segments, no leading `/`, case-sensitive |
| versions kept | the last 100, or 200 MiB per app |

The limits on app *data* are the normal site quotas.

**Versions.** Every change (a user import, an assistant write) creates
a version. `about:apps` lists the versions and can roll back to any of
them. Rolling back changes files only, never the app's data.

**Profiles, containers, private windows.**

- Apps belong to the profile. Each container keeps its own app data, as
  it does for sites.
- Private windows can open apps. App data there lives in memory, and
  files can't be changed, so a private window leaves no trace.
- Profile backup (`profile/backup`) gets an optional "Local apps"
  section with the files. Like site data, app data isn't included.
- Clearing browsing data leaves app data alone unless the user ticks a
  separate "Data of local apps" box (see "Open decisions").

## about:apps

An internal page, so web pages and agents can't open it:

- the app list with icon, name, size and last change; **Open**, **Pin to
  toolbar**, **Export**, **Versions**, **Delete** (with confirmation);
- **New app**: a blank app or a starter template, or "Ask the assistant
  to build one", which opens the panel with the new app's tab;
- **Import**: an `.ombapp` file (see "Sharing apps");
- the network permission granted to each app, with **Revoke**.

Opening an app shows its name and icon in the tab and the address bar,
with a distinct app badge so it can't pass for a website. A plain
`index.html` with no manifest is still a valid app.

## The manifest

`ombrine-app.json` at the app's root, optional, strict, bounded and
fuzzed:

```json
{
  "name": "Pocket budget",
  "version": "1.2.0",
  "description": "Track spending, offline.",
  "icon": "icon.png",
  "start": "index.html",
  "network": ["https://api.frankfurter.app"],
  "license": "MIT"
}
```

Unknown keys are ignored. Invalid values are dropped with a warning in
the console. The manifest can't grant anything the user hasn't
approved.

## The assistant builds apps

New tools in the `agent` package, under a new scope `apps` ("Create and
change your local apps"), are given to the built-in assistant and to
MCP agents:

| Tool | Does |
|---|---|
| `app_create` | new app (name, optional template); returns its ID and opens it in a tab |
| `app_list` | apps: ID, name, size, last change |
| `app_files` | file list of one app |
| `app_read` | read a file (bounded, line ranges) |
| `app_write` | create or replace a file |
| `app_edit` | replace exact text in a file, like a code editor's find and replace |
| `app_delete_file` | remove a file from the next version (older versions keep it) |
| `app_revert` | roll back to a version |

Testing uses the existing tools on the app's tab: `browser_snapshot`,
`browser_screenshot`, `browser_console`, clicks and typing. That makes
the loop write → reload → look at the console and screenshot → fix,
which is the vibecoding loop.

Approval rules, in the assistant's modes ([assistant.md](assistant.md)):

- **Ask mode:** every write asks, with a diff.
- **Normal mode:** writes to an app with **no network permission** don't
  ask. Such an app can't send anything anywhere, so a bad write can only
  break the app itself, and versions undo that. Writes to an app that has
  network permission ask, with a diff. Adding to `network` always asks,
  and the browser asks the user again at the next run.
- **Running JS:** `browser_evaluate` in an `app:` tab of an app the
  assistant may write to needs only the `apps` scope, not `eval`. On web
  pages, `eval` keeps its current rules.
- **Provenance:** a write whose content came from page content (the
  existing `ToolResult.Prov` records) is marked untrusted in the diff,
  so a page can't quietly plant code.
- The assistant never sees or changes an app's *data* (its
  localStorage or IndexedDB) unless the `storage` scopes are on, as for
  sites.
- `app_*` tools are not available in private windows.

Agents can reach only apps through these tools. They never reach the
real filesystem.

## Sharing apps

An app exports to one `.ombapp` file: a ZIP holding the files and
`ombrine-app.json`. It's read through `internal/ziplimit` (bounded
entries, sizes and ratios; no symlinks; paths checked as above).

Importing always asks and shows the name, size, network list and
SHA-256 of the file. An imported app gets a new local ID unless it
updates an app installed from the same source (see below). Ombrine never
installs an app on its own. A downloaded `.ombapp` is a download, and
only the user opens it from the downloads list or `about:apps`.

## The app store (later)

The store needs no store client in the browser. It's a curated set of
`.ombapp` files plus a website.

- **Where it lives:** `ombrine.org/apps`, generated by `website/` like
  the rest of the site. Packages are published from a separate public
  repository (`github.com/ombrine/apps`), one folder per app, added by
  pull request and reviewed like code.
- **Rules for apps in the store:** open-source license, readable source
  (no minified or obfuscated code unless the source is included), no
  remote code (every script ships in the package; the CSP enforces it),
  a network list that matches what the app does, no tracking or ads.
- **Index:** `ombrine.org/apps/index.json` lists for each app its store
  ID, name, version, size, network list and the SHA-256 of its package.
  The browser downloads it over HTTPS only when the user asks.
- **Installing:** "Install" on the website starts a normal download of
  the `.ombapp`. Ombrine recognizes a package whose SHA-256 matches the
  index entry and shows "From the Ombrine app store" in the install
  prompt. Otherwise it's a plain import.
- **IDs and updates:** a store app's ID is `s` followed by a base32 hash
  of its store name, so it keeps its origin, and its data, across
  updates. **Check for updates** in `about:apps` fetches the index when
  pressed, never on a schedule, and lists newer versions. Each update
  asks, showing what changed, and in particular any new network origin.
  A store app the user changes (by hand or with the assistant) becomes a
  local fork with a new ID, after a prompt that says its data stays with
  the original.
- **Privacy:** browsing the store is visiting a website. The index fetch
  sends nothing but the request. No accounts, no telemetry, no ratings
  collected by the browser.

## Security

App pages run untrusted code like any web page, so all engine rules
apply. What's new and needs review:

1. The `app:` origin special case in URL parsing and origin
   serialization (parsing fuzzed, with tests that an `app:` URL can't
   alias another origin, and `app://ID` stays case-normalized).
2. The navigation and embedding block from web content (tests for links,
   `window.open`, frames, `<img>`, fetch, CSS, service-worker scopes,
   redirects to `app:`).
3. Network enforcement outside the CSP (netload and broker tests:
   redirects, DNS, WebRTC ICE, WebSocket, prefetch, `sendBeacon`).
4. The ZIP importer and manifest parser (fuzzed, bounded).
5. The assistant's no-prompt writes in Normal mode. They rest on point 3
   holding.
6. Store install: hash check, HTTPS only, and the ID rule that keeps a
   package from taking over another app's origin.

Threat-model entries go in [security-model.md](security-model.md) and
gaps in [security-status.md](security-status.md), checked against
[security-guidelines.md](security-guidelines.md). Two independent
security reviews before the default build exposes the feature.

## Plan

| Step | What | Packages |
|---|---|---|
| 1 | `app:` origins and secure context | internal/whatwgurl, internal/origin, webapi |
| 2 | file store with versions | profile/apps (new), profile/backup |
| 3 | serving, default CSP, block from web content | netload, engine, tabproc/broker |
| 4 | `about:apps`, tab badge, toolbar pins | engine, ui |
| 5 | import/export `.ombapp` | profile/apps, engine |
| 6 | assistant and MCP tools, `apps` scope | agent, assistant, ui |
| 7 | network permission | netload, engine, tabproc/broker, ui |
| 8 | store: repository, index, website pages, install and update check | website, engine |

Steps 1 to 6 give persistent local apps that the assistant can build,
with no network. Step 7 makes apps that call APIs possible. Step 8 is
the store. Each package records its part in its TODO.md when work
starts.

## Open decisions

1. **Go ahead with the `app:` scheme**, including the URL-standard
   exception for its origin.
2. **Normal-mode writes without a prompt** for apps with no network.
   The alternative, asking for every write, is safer but tiring for
   vibecoding.
3. **Clearing browsing data:** does it spare app data by default?
4. **Store integrity:** HTTPS and the index hash only, or also a
   signature on the index like the release manifest's
   (`internal/updates`)? Recommended: sign it with a separate store key
   under its own domain string, so a store signature can never pass for
   a release manifest, and the reverse.
5. **Store moderation:** who reviews submissions, and which licenses are
   accepted.
6. **Mobile:** Android and iOS get local apps in the same release, or
   later.
