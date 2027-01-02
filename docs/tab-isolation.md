# Tab isolation: one sandboxed process per tab

Status: **in progress; an experiment, off by default.** Decisions
taken 2026-12-28. Until this ships, Ombrine runs all web content in one
process by default, as [security-model.md](security-model.md)
describes; users can turn tab processes on (see
[Run each tab in a sandboxed process](privacy-security.md#run-each-tab-in-a-sandboxed-process)).

Start failures (2027-01-01): where the full sandbox is refused, tabs
use the reduced Linux sandbox, or show a failed tab where there is none
(see [Platforms](#platforms)); the `.deb` installs
an AppArmor profile for Ubuntu 23.10 and later. On Windows and macOS
tabs always show the failed tab in that case: Windows' reduced mode
would keep the network reachable, and macOS has none.

Implementation in 1.0 (still opt-in): the portable sandbox (`platform/sandbox`,
tested on Linux, macOS and Windows), the wire protocol, the frame
buffers, the broker, and a first remote page: `tabproc/host` starts a
sandboxed tab that runs `engine.Page` (`tabproc/tab`), loads documents
only through the broker with the browser's navigation token, sends its
frames through shared memory and its title, URL and loading state as
messages, and takes mouse, wheel and key input. Navigations started by the page (links,
forms, scripts) go through the broker with the starting document's
authority, never the browser's; a new top-level document revokes every
earlier document and frame of the tab, and a navigation overtaken by a
newer one commits nothing. The browser decides what a document may
read of other origins (`tabproc/broker/policy.go`): CORS requests run
through secfetch in the browser (Origin from the document record, the
preflight, the CORS check); no-cors requests to another origin must be
simple, and their responses pass the CORP check (with the document's
COEP) and opaque-response blocking after Chromium's CORB/ORB (HTML,
JSON, XML, PDF, archives, CSV and the like never reach the tab; what a
page can embed does, as in Chromium). What a tab gets of a response
from another origin is filtered too: of a no-cors response, only the
headers its engine needs to use the resource (type, length, ranges,
nosniff, caching, an SVG's policy), the final URL without the redirect
hops (CSS resolves its relative URLs against it, as in a Chromium
renderer), and no status text; the browser follows such redirects
itself. Of a CORS response, the headers CORS exposes and those. No
response a tab gets carries cookies. Frame loads get X-Frame-Options and CSP frame-ancestors in the
browser too (`internal/framepolicy`, shared with the engine), so a tab
can only read, as a frame, a page that allows the framing. A frame
navigation revokes the frame's previous document and its frames. When
a tab process ends, the browser learns why (`host.Exit`: closed,
killed, protocol violation, or crashed, with the exit status) and the
last top-level page it committed, for a reload. Tested end to end on
Linux, Windows 11, macOS 26 and Android 17. The browser can run its tabs this way, as an
experiment you turn on: `-tab-process`, `BROWSER_TAB_PROCESS=1`, or
"Run each tab in its own sandboxed process" in about:settings (Privacy
and security; the only way on Android), on Linux, Windows, macOS and
Android (private windows and private tabs too, each with its own private
loader; a sandboxed popup gets its own process with its inherited flags,
which the broker enforces too: `broker.Net.Popup`). A tab process
never opens the system's audio (`platform.DisableAudioOutput`; on macOS
CoreAudio crashed it, issue #33): its streams play in the browser
process, which opens them under its own name, accepts at most eight per
tab, and takes samples only within a fixed credit per stream (at most
1 MiB of memory each; more ends the tab). The browser also shows the
tab's speaker icon and applies the tab mute to those samples itself
(internal/audible). The tab's engine applies the Autoplay setting the
browser sends for its site; the browser itself plays the tab's sound
only once the user has clicked, typed or touched in the tab since its
top-level origin last changed, or pressed play in the system's media
controls, unless the setting allows sound for the site or the site may
use the camera or the microphone (tabproc/host/autoplay.go). A
compromised tab can still play sound after any input, where the
setting's block modes want a click on the media itself. A tab's media
session reaches the system's media controls through the browser, named
with the site the browser committed; its artwork comes as a PNG of at
most 512 pixels a side and 120 KiB, which the browser decodes with
those limits and encodes again itself, so the system only ever decodes
the browser's own PNG (tabproc/host/mediasession.go). It stays off
by default. If a
tab process cannot start (for example where unprivileged user
namespaces are restricted, as on recent Ubuntu), the tab says so and
Reload tries again: it never quietly runs in the browser process. A
tab process's stderr is a pipe the browser copies out with control
characters replaced, never the browser's terminal. The UI drives a `ui.Page`, either an in-process page or a
tab process (`ui/remotepage.go`); browsing, input, resizing, zoom,
back and forward, reload, stop and find work, and a crashed tab shows
its last frame dimmed with the crash message until a reload starts a
new process. The address bar shows the URL the tab reports only within
the origin of the document the browser committed (else that
document's URL), and tab processes run without the back-forward cache,
so every history step goes through the browser. A URL the user typed
stays in the address bar only while it may still commit: if no new
document commits within 15 seconds, or the tab says it stopped loading,
the address bar shows the committed URL again. The browser updates the
address bar when it commits a document, even if the tab reports
nothing. After the user's back, forward or reload, one top-level GET
of a page this tab already committed goes as the browser's navigation
(its `SameSite=Strict` cookies are sent), within 15 seconds; other
navigations of the page go with its document's authority. Internal
pages (`about:` settings, downloads, passwords, the new tab page) never
load in a tab process: the browser shows them in its own process, and
that tab's next navigation to anything but an internal page or a file
(the web, `data:`, `view-source:`) goes to a new tab process, a link of
the internal page with that page's (opaque) authority. A tab cannot
cause either switch. The built-in search page (`about:search`) is the
exception: it shows results taken from the search engine's HTML, so it
is built in the tab process, which parses that HTML. The tab asks the
browser for the results and the browser makes the request to the fixed
endpoint, only while the tab shows a search page the browser opened
(its own result pages and search box included; 30 requests, one at a
time); the address bar shows its terms only then. A `data:` or `about:blank` page the user opens gets an opaque record
in the browser (its requests and navigations go with it, not with the
previous site), and voids older navigation tokens. `view-source:` of a
web page is the browser's navigation to that page, recorded opaque; a
top-level e-book is recorded opaque as the engine shows it, and a
top-level CSV or TSV is a document (the table preview). While a tab
shows an unrecorded `data:`, `blob:` or `about:blank` document it reports,
the address bar shows `data:` or `about:blank` without a padlock. A blob
URL committed by the browser is shown as that URL; the tab may change
only its fragment, not claim a different blob.

JavaScript dialogs, new tabs and downloads go through the browser. A
dialog names the origin of one of the tab's documents (else the
top-level one's); one is shown at a time, at most eight a minute, and
none after the user dismisses one with "prevent more" or by navigating
until a new document commits. A page opens a new tab only
right after the user's click or key press in it (the browser's record
of the input it sent, one tab per press). A sandboxed popup gets its own
tab process. The broker intersects the tab's reported allowances with
the opener's recorded policy, including sandboxed documents that retain
their origin. Escape claims are refused. The new tab's first
request goes with the opener document's authority as the browser
recorded it (initiator, referrer), not the browser's own. A
`window.open` opener does not cross processes: the new tab has none,
as with `noopener`. Download links are fetched by the browser as a link or
form would send them. Navigation responses that become downloads stay in the
browser and go directly to its download manager, including POST bodies sent
ahead. Blob and data bodies are pulled from the child through a credit-paced,
size-bounded stream (four transfers per tab). The browser recomputes MIME type
and sanitizes filenames through the same loader and download manager as local
pages. Initiator and activation come from browser records. HTTP
authentication (Basic, Digest) is answered in the browser: its loader
meets the challenge and asks the user, with the engine's limits (one
prompt at a time, at most eight a minute, none for 20 seconds from a
server whose prompt was cancelled), so the credentials never reach the
tab; the prompt fills an exact-origin saved login, as in one process.
The clipboard, notifications, location, camera, microphone and screen
sharing work (see "Permissions in tab processes"); saved passwords and
passkeys are served by the browser (the tab gets only the login the
user picks for its top-level document). Printing (preview, PDF,
printers) and saving a page run in the tab's engine and reach the
browser as bounded streams; the browser writes the files and sets the
mark of the web from its own record of the document.

F12 and the **Inspect** context menu open the read-only Element panel.
The browser requests one page of DOM rows or one element at a time.
The tab resolves selectors and paints hover highlights on its own page.
Each reply fits in a single 128 KiB message. The browser scopes element
references to the tab process and uses its own committed URL in the
inspector. A replacement process cannot reuse an old selection.

An iframe sandboxed by
its `sandbox` attribute only is known to the browser by its URL's
origin: a compromised tab can act as it, which is the limit accepted
above (a tab can act as any frame it hosts). The tab reports discarded
frame documents: removing a frame element,
replacing its document with about:blank, or discarding its parent revokes
the browser's frame record and its descendants. Unknown and top-level
IDs in these notifications are ignored. A compromised tab can withhold
these notifications; the browser still revokes all records on top-level
navigation or process exit.

## Goal

A code-execution bug in the engine (HTML, CSS, layout, JavaScript,
Wasm, image and font decoding) should give an attacker one sandboxed tab,
not the user's account, profile and every other tab. A crash should take
down one tab, not the browser.

Non-goals:

- Out-of-process iframes. A cross-site frame stays in its parent tab's
  process.
- Sandboxing the network stack. TLS, HTTP and the content blocker stay
  in the browser process (a later, separate step).
- iOS (see "Platforms").

## Decisions

1. **One process per tab.** We accept the limit that a compromised tab
   can act as any document it hosts, including cross-site frames.
   Isolation is between tabs, not between frames.
2. **No network in tab processes.** Every request goes through the
   browser process, which decides what the request may do from its own
   records, never from fields the tab sends.
3. **Sensitive things stay in the browser process**, behind gates:
   passwords and passkeys, internal pages, settings import and export,
   downloads, file access, automation (agent, MCP, WebDriver).
4. **GPU WebGL and hardware video run inside the sandboxed tab
   process**, instead of in separate GPU and media helpers.

## Processes

The bullets below record the target process model. In 1.0 each tab has
a dedicated process, a spare process hides the start and a memory budget
discards background tabs (no sharing). Cross-site swaps remain
planned. See the implementation notes for
policy-driven process replacement and lifecycle support.

```
 browser process (trusted, unsandboxed)
 +- platform window, ui, tabs, prompts
 +- profile, vault, downloads, permissions, history
 +- netload: cookies, cache, HSTS, DoH, TLS, content blocker
 +- broker: one endpoint per tab process
 |     ^ socket + shared memory (frames, bodies)
 |     v
 tab process (sandboxed), one per tab
 +- engine.Page: html, css, style, layout, paint, js, wasm, decoders
 +- (only with the "gpu"/"media" policy) GPU driver, OS video codecs
```

- The tab process is our own executable started in a new `tab` role
  through `platform/sandbox`, the portable front of `platform/helper`
  (which already spawns and confines helper processes on Linux, macOS
  and Windows): the role asks for capabilities (fonts, GPU, video) and
  a minimum strength, and each system's backend turns them into its own
  rules, so `tabproc` has no per-system code.
- A tab's process belongs to one profile and one kind of window. Private
  windows, containers and profiles never share a tab process.
- **Cross-site navigation starts a new process.** The browser picks the
  process before the response is delivered. Same-site navigations stay
  in the process. A popup gets its own process; the existing restricted,
  asynchronous `WindowProxy` for other tabs (webapi/winproxy.go) carries
  `opener` and `postMessage` through the broker.
- A **spare process** is started ahead of time to hide start-up latency
  (done 2027-01-01, tabproc/host/spare.go, ui/tabspare.go): one strict
  process at the session's level, never given a page before a tab
  adopts it, so no site state is shared. A tab that adopts it starts in
  about 1 ms instead of 0.3 to 0.7 s; the next spare starts 2 s later.
  It costs about 14 MB private (22 MB PSS) idle. None on machines under
  4 GB, none for 5 minutes after memory pressure, and none while tabs
  run in the browser process; a tab that needs the `gpu` or `media`
  policy starts its own.
- A **process cap** by memory (done 2027-01-01, ui/tabbudget.go): the
  browser measures every tab process from the OS (Linux and Android:
  anonymous plus shared memory from `/proc/PID/status`, read only while
  the process is not reaped, so a reused PID never counts;
  `host.Tab.ProcessMemory`). Windows uses the working set from
  `K32GetProcessMemoryInfo` and macOS uses the resident size from
  `proc_pidinfo`, with the same live-process check. All three include
  resident shared pages, the frame slots a tab shares with the browser
  among them, so summing across tabs can count some pages more than once;
  the frame reservation is never subtracted, as only its resident pages
  are counted to begin with. When all tab processes
  together pass half of physical memory (a quarter on Android; at
  least 1 GiB), the least recently used background tab of any window
  is discarded with the Memory Saver's protections, at most one every
  10 s; it keeps its snapshot and reloads when shown. Processes are
  never shared between tabs (owner decision 2027-01-01: the earlier
  plan shared one between tabs of the same site past the cap). The
  per-window target of 32 resident pages still applies.
- **Crash:** the tab shows a "this tab crashed" page with Reload; other
  tabs keep running. Repeated crashes use `helper.Backoff`.
- **Hidden tabs** free their frame buffers as today (engine/framemem.go);
  discarded tabs end their process and keep the bounded `DiscardState`
  snapshot as today (ui/discard.go).

### Sandbox policy per process

Decision 4 widens the sandbox: a process that may load a GPU driver or
an OS codec must see the render node, the driver libraries and, on
macOS and Windows, more system services. The policy is chosen when the
process starts and cannot be widened later, so:

| Policy | Given to | Adds |
|---|---|---|
| `strict` | every tab by default | nothing: no files except fonts, no devices, no network |
| `gpu` | sites the user allowed to use the GPU for 3D | render node, EGL/GLES (Linux), D3D11 desktop access (Windows), Metal (macOS) |
| `media` | sites on the hardware video allowlist, or allowed by the user | VA-API / V4L2 devices (Linux), Media Foundation (Windows), VideoToolbox (macOS) |

Both permissions are known when the browser picks the process for a
navigation. Granting one on a page that is already open reloads it in a
new process. Most tabs therefore keep the `strict` sandbox and never map
a driver. This is implemented for tab processes in 1.0. GPU WebGL has
a native backend only on Linux in this tree; Windows and macOS policy
support does not add a GPU rendering backend.

## Authority: what the browser checks

The browser keeps, for every tab process, its profile, window kind and
the list of documents it hosts. For each document: an id and generation,
its committed origin, its storage key (top-level site, origin; see
engine/storagekey.go), its ancestors and sandbox flags, and the
capabilities granted to it. The browser records these when it commits a
navigation; the tab cannot set them.

Every request from a tab names a document id. The browser checks that
the document lives in that process and is current, then acts with that
document's authority only. Handles are revoked on navigation, close and
crash; a late reply for an old generation is dropped.

Known limit (decision 1): the browser cannot tell a compromised tab's
own document from a cross-site frame in the same tab, so such a tab can
reach the storage, cookies and permissions of every frame it hosts. It
cannot reach other tabs, other profiles or documents it does not host.

### Network

- The tab sends "fetch URL for document N" with the page-level options
  (method, body, mode, credentials mode, destination, redirect mode,
  headers from the page).
- The browser builds the `netload.Request` itself: `Initiator` and
  `TopLevel` from the document record, the cookie partition, referrer
  policy, local-network and `file:` rules (netload/file.go: a nil
  `Initiator` means a browser navigation and must never come from a
  tab), HTTPS-Only and the blocker. It strips forbidden headers and
  bounds bodies and streams. CSP `connect-src` is still applied in the
  tab only (as Chrome's renderer does): a compromised tab can skip its
  own page's policy, not gain authority.
- CORS, CORP, COEP and opaque-response rules are applied **in the
  browser** before bytes reach the tab, so a compromised tab does not
  receive cross-origin data a correct engine would not see. This also
  covers service-worker responses. Opaque (no-cors) responses of other
  origins are sniffed unless their type is one pages embed (images,
  audio, video, fonts, CSS, scripts, Wasm): HTML, XML, JSON (arrays
  too), PDF and archives are blocked. Known gap: ranges of
  `application/octet-stream` responses that do not start at the
  beginning stay readable, since video is served so.
- Navigations are started by the browser after a tab asks for one;
  the tab never commits a URL on its own. A navigation request is a GET
  or a form's POST (a form's `Content-Type`, the document's `Origin`),
  with no other header from the page, and its redirects are followed in
  the browser. A response that commits no document (a redirect, 204,
  205, an attachment) creates no document record and passes no body;
  a document sandboxed by any `sandbox` CSP directive without
  `allow-same-origin` (comma-separated policies included) gets an
  opaque origin. Only the newest navigation token the browser issued
  is valid. A fetch must be a stream call within the stream limit:
  a notification ends the tab. At most 64 of a tab's fetches run at
  once; more wait. A download or new tab from a document the browser
  cannot place (an `about:blank` or `srcdoc` frame) goes with an opaque
  origin, never the top-level document's.
- A document the engine makes opaque (a frame sandboxed without
  `allow-same-origin`, a `data:` frame, a CSP-sandboxed page) asks the
  browser for an opaque record (`KOpaqueClient`): its own record loses
  its origin in place, or, for a frame the browser fetched nothing
  for, a new opaque record goes under its parent (with a `data:`,
  `about:` or `blob:` URL, never a network one the tab claims). Its
  requests then go with an opaque initiator, no referrer, no
  credentials and a cross-site cookie context, and with the address
  space of the nearest recorded network document (its own, or its
  creator's), as a browser keeps a sandboxed document's. A sandbox
  passes to the record's frames; a `data:` record's frames keep their
  own origins. The request can only lower authority, so a tab gains
  nothing by sending it.
- HTTPS-Only: the browser upgrades a tab's top-level navigations from
  the profile's setting, read on each request (`host.Options`
  `UpgradeHTTP`); a page's `upgrade-insecure-requests` asks for the
  same on its own navigation requests, never to turn it off.
- Network errors cross typed (tabproc/proto/neterr.go), so the tab
  shows the same error pages as one process: certificate, HTTPS-Only,
  secure DNS, blocked by a filter list or a threat list (category and
  list filled in by the browser). The address bar shows the failed URL
  of the newest top-level navigation the browser itself started (the
  address bar, a bookmark, a restore, a history step), from its own
  record, without a padlock; a page's failed navigation keeps the
  committed URL.
- Going past an interstitial ("Continue to HTTP site", "Continue
  anyway" on a blocked page) is a call (`KProceed`) the browser checks:
  its own record of that navigation's failure (kind, URL, newest
  navigation, used once) and user input in the tab after it. Since the
  tab draws the warning itself, the browser then asks in its own prompt
  naming the site; only if the user confirms does it record the choice
  (the profile's HTTPS-Only exception, the blocker's allowance) and
  navigate again with the authority the failed navigation had.
- A restored session history (session restore, reopened closed tab)
  goes to the tab (`KRestore`): web entries only, the current one loads
  with a navigation token, back and forward offer the others. An
  internal page or other URL is restored as a plain navigation.
- The back and forward history a tab reports (`KSessionHistory`, for
  the session file, the back menu and reopening a closed tab) is
  filtered by the browser: a URL it committed or restored there, or any
  URL of an origin it committed a top-level document of with that
  origin (a page's `pushState`). An opaque document (CSP sandbox,
  view-source, a book) vouches for nothing else, since a restored entry
  loads as the browser's own navigation.
- Request bodies over 64 KiB come ahead in pieces (`KUpload`), at most
  8 MiB a body and 16 MiB a tab, counted until their fetch ends.
- WebSockets: the browser dials, does the handshake and all framing
  (masking, deflate, ping/pong, close); the tab exchanges whole messages
  (`KWebSocket`, `KWebSocketSend`). The broker builds the handshake
  (Origin, cookies' site, address space) from its document record; at
  most 64 sockets a tab, closed when their document goes.
- WebTransport, DNS prefetch, preconnect and WebRTC network traffic
  are not carried yet.

### Sensitive services stay in the browser

| Service | Rule |
|---|---|
| Passwords, passkeys | The vault is never in a tab. The browser shows the choices; on a user action it sends one password to one document, once. Once filled, the page can read it: the protection is against reading other credentials. |
| Internal pages (`about:`, settings, passwords, downloads) | Never in a web tab process. They run in the browser process or a separate trusted tab role, whatever URL a tab reports. Settings and password import/export run only there. |
| Downloads | Destination, overwrite and opening the file are browser decisions. |
| Uploads | The browser shows the file chooser (only after user input in the tab, one at a time) and streams the selected files' bytes, never a path. |
| Clipboard, location, camera, microphone, screen, notifications | Permission and user activation checked in the browser for the document. |
| Agent, MCP, WebDriver | Authentication, scope and approvals stay in the browser; it sends bounded commands to one document. A tab can never invoke tools or reach other tabs. Not done yet: the agent and the assistant refuse tabs in tab processes with an explanation. |
| Storage (localStorage, IndexedDB, Cache API, cookies via `document.cookie`) | Served by the browser for the document's storage key only. |

### Permissions in tab processes

A tab process keeps the engine's permission logic for the page's
behaviour (prompt queues, per-document grants, abuse limits), but only
the browser's answer counts. The browser never takes the tab's word
for an origin: the requesting document must be one of the tab's
documents in the broker's records, and the decision is the one stored
in the profile for the committed top-level origin. The capability
itself (clipboard contents, a position, a notification on screen,
camera frames) comes from the browser, so a compromised tab that
skips the engine's checks gets nothing more. Stored decisions are
stored and changed in the browser only; the tab gets those of its
committed top-level origin on each commit and after the user changes
them (Settings, site information), for `Notification.permission` and
`navigator.permissions.query`. Only secure contexts (https, or http
on the local machine) get permissions. A prompt dismissed three
times is not shown again for a week, as in one process; a private
window never asks for notifications and asks for the rest without
remembering the answer (location, camera, microphone).

- **Clipboard.** Writes are accepted within 5 seconds of a user click
  or key press the browser delivered to that tab. Reads are answered
  right after a paste shortcut the browser delivered (one read per
  paste, for that document, while the tab is shown), or when the
  profile allows clipboard reading for the top-level origin and the
  tab is shown. Of the copies waiting for the system clipboard, only
  the latest is kept. Paste in the browser's context menu or touch
  selection toolbar counts as a paste shortcut.
- **Context menu, long press.** The tab reports what is under the
  pointer; the browser shows its own menu only within 5 seconds of a
  right click, the menu key or a long press it delivered (one menu per
  request), with the page's address from its records and the frame's
  only if it is one of the tab's documents (else the page's: it becomes
  the initiator of "Open link in new tab"). The link, image and text
  the menu shows are the page's to say, as in one process. The user's
  choice goes back to the tab as input; Copy image streams the pixels
  (no image format parsed in the browser). Touch selection handles are
  drawn only after a long press was sent to the tab.
- **Prompts.** A request names the document's origin; the browser shows
  its own prompt for the recorded origins (as for an in-process page:
  one at a time, only in the shown tab) and stores a remembered
  decision itself. A prompt needs a user click or key press in that
  document within 5 seconds, one prompt per input; a location prompt
  needs none unless the document's last one was refused.
- **Notifications.** Shown by the browser only for an origin the
  profile allows, with the browser's rate limits (per tab for now:
  four at once then one per 2 seconds, eight open; a tag replaces
  only that tab's notification); clicks and closes go back to the
  tab, and a new document closes the old one's.
- **Location.** The browser reads the position and coarsens it per
  top-level origin with the profile's key (every tab of a site gets the
  same grid), and sends fixes only while the origin is allowed: stored
  in the profile, or for that document only. The tab's engine treats
  every grant as precise and never sees the precise position of an
  approximate one. A hidden tab gets no positions. A grant is for one
  document (the broker's record), and a block in Settings or a new
  document stops the system's provider at once; a tab that stops
  reading its positions is ended.
- **Pointer Lock, fullscreen.** The browser grabs and hides the
  pointer for a document of the tab, or makes the window fullscreen for
  the top-level document, after a click or key press in that document
  (one per input). It names the site (none for an opaque document: a
  sandboxed frame, a `data:` page; the notice still says how to leave),
  and ends either on Escape, a tab switch, a new document or the tab's
  exit (the lock on focus loss too).
- **Camera, microphone, screen.** Captured by the browser and streamed
  to the tab. The tab knows devices by handles (never their system
  IDs) and gets their labels only once the site may use them. The
  browser's prompt lists the browser's own devices and screens (a
  screen's thumbnails never reach the tab), stores "Allow always" and
  blocks, and embargoes repeated dismissals; camera and microphone
  prompts need no input unless the document refused one, screen
  sharing needs a click or key press. A device opens only for the
  committed document: allowed for its origin, or allowed in a prompt
  for that document's visit (camera and microphone by kind, as in one
  process; a chosen screen opens once). The system's audio is never
  shared (a shared tab's audio is the tab's own). A new document, or a
  change in Settings away from allow, closes the devices and ends the
  visit's grant; Stop in the indicators closes them and refuses those
  still opening. The indicators show what the browser opened; a tab
  that stops reading a device's stream is ended. Frames travel over
  the connection for now (a shared-memory path is in tabproc/TODO.md).

### Shared web features

Implementation status in 1.0. These features remain part of the parity
gate before tab processes can become the default:

- BroadcastChannel and Web Locks: one registry in the browser, keyed as
  today by namespace, origin and partition (webapi/messaging.go,
  webapi/locks.go).
- Blob URLs: implemented through `host/blob.go` and `tab/blob.go`.
  The browser assigns URLs, holds bounded bodies and checks the creator's
  live document, profile namespace, origin and partition on resolution.
  Opaque documents use document-scoped identities. Revocation and document
  removal invalidate access. Downloads also use bounded body streams.
- Storage events and IndexedDB: the backend stays in the browser; the
  protocol carries connection, transaction and cursor handles,
  `versionchange` and `blocked`, and aborts on crash. Ordinary tabs use
  host/bucket.go and document-scoped backend adapters in profile/idb and
  profile/cachestore. Authority comes only from broker CoordinationKey.
  Cache bodies travel in the existing credit-controlled storage stream;
  the normal web bindings rebuild Response objects in the child. Eight
  bucket documents per tab and 256 handles per document bound connections,
  requests, transactions, acknowledgements and cursors together. Cursors
  keep their source, range, direction and position in the browser. Closing
  a document stream aborts transactions and releases cache references.
  The transport admits 2 MiB envelopes, at most 10000 JSON elements and
  depth 64; structured clones additionally use the BroadcastChannel IPC
  limits (1 MiB and 10000 nodes). Staged IDB writes share a conservative
  32 MiB tab budget. Cache reads check a 512 KiB result budget before
  loading bodies. Apps retain their separate 16 MiB snapshot backend.
- Service workers (planned transport): registrations and routing in the browser, keyed by
  profile and partition; the worker's script runs in a sandboxed process
  for its site.
- sessionStorage: the browser tab owns its areas, retained across a process
  crash or Memory Saver discard. The browser derives origin and ancestor
  partition from the live broker document. The existing bounded Web Storage
  stream carries operations and separate session storage events. Each tab
  retains at most 16 areas, 32 MiB of key/value bytes and 16384 entries;
  ordinary per-area Web Storage quotas also apply. Revocation cancels the
  document's subscriptions; the tab's data remains for its next document.
  File and opaque-top documents still use the engine's memory path.
- SharedWorker does not exist today; nothing to move.

## Frames and input

- The tab rasterises into a shared-memory arena it cannot resize
  (helper's sealed memfd, POSIX shm or section). Messages announce
  buffer, generation, size and damage; the browser checks every value
  (dimensions, stride, offsets, damage inside bounds) before reading.
- Buffers are double-buffered with an acknowledge, as the Android and
  iOS shells already do (android/PROTOCOL.md). Hidden tabs release the
  arena.
- Input: `platform.Event` gets a tagged wire form. IME carries
  composition, focus, surrounding text and caret state. Touch keeps its
  acknowledge (`TouchAck`).
- Accessibility: incremental tree updates with stable ids, bounded in
  size; actions are routed back by id (replaces the in-process mirror,
  engine/a11y.go).

## Protocol rules

- Versioned, tagged messages with length limits; one reader goroutine
  per direction, independent of both the ui goroutine and the page loop.
- Every message from a tab is untrusted input: validated, bounded, never
  able to panic or block the browser.
- No synchronous chains: the ui never waits on a tab while the tab waits
  on the ui. Dialogs, HTTP authentication and permission prompts are
  request/reply with ids and cancellation.
- Hot reads (cookies, storage, layout queries) are cached or batched in
  the tab, not one round trip each.

## Resources

Process-wide limits become browser-wide reservations: the decode
scheduler (engine/decodesched.go), network and WebSocket ceilings
(webapi/netbudget.go), the DOM total and the back/forward cache budget.
Without that, limits multiply by the number of processes.

The memory governor (ui/memgovernor.go) uses operating-system process
accounting (resident and private memory per tab process) as well as the
weight a tab reports, since a compromised tab can lie. It can end a
background tab's process outright. Each tab process gets its own
`GOMEMLIMIT`.

The planned back/forward cache keeps a live document only in its own process;
going back to a page in another process either reuses that process or
reloads.

## Keeping a single-process mode

The in-process engine stays: iOS, the text browser, headless runs,
tests, and systems where the sandbox is unavailable. The ui talks to a
tab through one interface with two implementations, local and remote.
The single-process mode keeps today's security level and says so.

## Platforms

| Platform | Tab sandbox |
|---|---|
| Linux | `platform/helper` full mode: namespaces, Landlock, seccomp, no network namespace access. Needs unprivileged user namespaces: on Ubuntu 23.10 and later (`kernel.apparmor_restrict_unprivileged_userns=1`) only for programs whose AppArmor profile has a `userns` rule; the `.deb` installs one for `/usr/bin/ombrine` and `/opt/ombrine/ombrine` where AppArmor 4 is present (`debian/apparmor/ombrine`, the same unconfined form as Ubuntu's Firefox and Chrome profiles; never a user-writable path). Without user namespaces, tabs use the reduced mode (`ModeLandlockOnly`: Landlock ABI 4 or later, seccomp, no_new_privs, no capabilities; host PIDs visible) with no GPU or media capabilities (`tabproc/host` `reducedNoHardware`). Without Landlock either (Raspberry Pi OS), web tabs show a start failure (`ui/tabsandbox.go`). The level is probed once per session and only lowered: a start the system refuses (`helper.ErrConfine`: clone or a namespace mount denied, Landlock refused) lowers it, before any page runs in the process. A namespaces+seccomp mode without Landlock would cover those kernels; not planned (2026-12-30). Tabs without GPU or media capabilities may not make memory executable (`mmap` and `mprotect` with `PROT_EXEC` fail), as Windows blocks dynamic code: no injected machine code. |
| macOS | Seatbelt deny-default profile (`platform/helper`): no network, no files but the font directories (and the metadata of the directories above them), no process creation or signals, no Mach services. `gpu` adds Metal service rules; `media` adds the same VideoToolbox decoder/encoder XPC services as the media helper. Native GPU WebGL rendering currently has a Linux GLES backend only. |
| Windows | Restricted token, low integrity, AppContainer without capabilities, job object. `strict` tabs can also block win32k calls; `gpu` tabs cannot. Strict tabs block win32k and dynamic code. GPU and media tabs keep desktop access, win32k and driver-generated code for D3D11/Media Foundation; the AppContainer, restricted token and job remain. |
| Android, step 1 | Done (the reduced level, which the UI requires there): the Go browser starts tab processes itself (`platform/helper` ModeSeccompOnly) with `no_new_privs` and a seccomp filter on top of Android's own: no file opens or path lookups, sockets, `execve`, signals to others or new executable memory after start-up. The tab indexes the system fonts and keeps their files open before (`gfx/text` KeepFontFilesOpen). It gets the shell's page-shaping variables but not the socket, DNS servers or app directories (`androidenv.ChildEnv`). Same app user, so a kernel bug, or a descriptor leaked to it, reaches the app. Touch input reaches tab processes: taps, pans, flings, pinch and double-tap zoom, and the page's touch events with their answers (preventDefault, touch-action), with the mobile layout viewport, long press (the context menu or a word selected, with the selection handles and toolbar). MediaCodec stays in the existing `:media` Java process. |
| Android, step 2 | `android:isolatedProcess` services (throwaway user id, `isolated_app` SELinux domain), descriptors passed by the Java shell over Binder. Open question: whether `isolated_app` may execute our binary from `nativeLibraryDir`; if not, it needs a JNI library, which needs cgo, a policy exception. |
| iOS | No other processes are possible for a self-signed app. BrowserEngineKit content extensions need Apple-granted entitlements and EU App Store or marketplace distribution, which Ombrine does not use. iOS stays single-process. |

### Why iOS stays single-process

iOS isolates apps well from each other and from the system: each app
runs in its own sandbox, and code signing refuses executable memory an
app creates itself, so injected machine code cannot run. What iOS does
not offer is a way for an app to isolate a part of itself:

- **No processes of its own.** An app cannot start another process
  (`fork` and `posix_spawn` are refused), so there is nothing to put a
  page in. App extensions are separate processes, but the system starts
  them for fixed purposes (a share sheet, a keyboard), not on demand.
- **No self-restriction.** There is no seccomp, Landlock or
  `sandbox_init`: an app cannot give up rights it has, for itself or a
  thread, the way Ombrine's tab processes give up files, the network
  and new processes on the other platforms.
- **BrowserEngineKit** (iOS 17.4 and later, in the EU) is the exception
  Apple made for browsers: it lets an app run web content, networking
  and rendering in separate sandboxed extensions. It needs entitlements
  Apple grants on request, and distribution through the App Store or an
  approved marketplace. Ombrine is installed by the user and has
  neither, so it cannot use it.

So on iOS a page that took control of the engine would have the app's
rights: other tabs, cookies and the saved passwords (still not other
apps or the system). The defences there are the ones inside the engine:
memory-safe Go with bounded parsers, no JIT, and the engine's own
checks (same-origin rules, permission prompts). Tab processes remain a feature
of Linux, Windows, macOS and Android.

## Plan

This is the original sequence, not a completion checklist. Several
services from later steps now work; process pooling, site-based swaps
and full feature parity remain unfinished. The implementation notes
below describe the current services and limits.

1. **Threat model and capability table** for every browser service a
   tab may call (this document, then one table per service).
2. **Linux vertical slice:** `tab` role with the `strict` policy;
   navigation decided by the browser, fetch through the broker, frames
   in shared memory, input, cancellation, crash page. Real two-process
   tests from the start, including hostile, malformed and stale
   messages.
3. **Shared web features and storage** through the broker (list above).
   Gate: no observable difference from single-process mode in the test
   suites.
4. **Sensitive services:** passwords, internal pages, downloads,
   uploads, permissions, automation moved behind browser checks.
5. **Process policy:** cross-site swaps, popups, spare, cap, back/forward
   cache and discard, resources and memory governor.
6. **`gpu` and `media` policies:** GPU and media run inside the tab
   process (owner decision 2026-12-31). The browser chooses immutable
   capabilities from its profile and navigation records. Separate helpers
   remain in use in single-process mode. See the implementation notes below.
7. **macOS and Windows** policies and tests; then Android step 1, then
   step 2.

Rough size (planning estimate): step 2 is one to two months of focused
work; steps 1 to 5 on Linux six to twelve; all desktop platforms twelve
to twenty-four including hardening.

Measured starting points: a parsed default stylesheet is about 0.9 MB
and an empty JavaScript runtime about 0.5 MB of Go heap. A visible
1280x800 tab needs about 12 MB of frame buffers. The real per-process
cost (resident and private memory, start-up time, idle, hidden, first
script) must be measured in step 2 before the cap and spare policy are
fixed.

First measurement (2026-12-28, Linux, `TestTabCost` in tabproc/host,
on a busy laptop): a 1280x800 tab with scripting that loads a small
styled page with a script starts in 0.3 to 0.7 s and has painted after
0.5 to 0.8 s; it then has about 100 MB resident, 75 MB proportional
(PSS) and 58 MB private dirty. Where it goes (heap profile of the same
page in one process, `TestPageCostInProcess` in tabproc/tab): about
3 MB of tables every process builds at start-up (codec and
content-blocker tables, regular expressions; the internal-page
templates, 4 MB more, are now parsed on first use),
about 19 MB of pixel buffers (paint target, compositor copy, tile
bands; the 8 MB of frame slots are shared), the page itself a few MB,
and Go's heap headroom on top. A hidden tab that the browser trims
(`host.Tab.SetVisible(false)` then `Trim`) drops to about 31 MB
private, 45 MB PSS (shown: about 56 MB private), and repaints when
shown. Next: fewer full-size copies of the viewport (the engine keeps
its paint target, the compositor's last presented frame and tile
bands; the tab then copies frames into the shared slots).

amazon.fr in tab mode (2027-01-01, Linux laptop, `perfbench run
-scenario amazon-search -browsers ours -tab -baseline` an in-process run
of the same build, replay of one recording, 3 runs each, full sandbox;
medians):

| Step | Tab process | One process | Chromium |
|---|---|---|---|
| Load home (quiet) | 6.0 s | 6.2 s | 4.0 s |
| Type query (p50) | 48 ms | 50 ms | 33 ms |
| Scroll results (p50) | 24 ms | 25 ms | 24 ms |
| Hover results (p50) | 104 ms | 115 ms | 24 ms |
| Open product (quiet) | 8.3 s | 9.0 s | 9.3 s |
| Scroll product (p50) | 129 ms | 124 ms | 42 ms |
| Change quantity | 344 ms | 304 ms | 37 ms |
| Peak memory | 1.5 GB | 2.0 GB | 0.9 GB |

The tab process costs nothing measurable on this flow: every step is
within noise of one process, and the page-loop CPU is the same (5.4 s
against 5.5 s loading the home page). The gaps to Chromium are the
engine's and the same in both modes (hovering runs the page's
mouseover handlers, which force a 40 to 60 ms style recalculation).
Memory is the tab process (1.3 GB) plus the benchmark's browser side.
An earlier run showed hovering at 140 to 240 ms in the tab against 6 to
13 ms in one process: the benchmark's tab had no web storage, so
amazon.fr showed no cookie banner there, while in one process (and in
Chromium) the banner covered the results and took the hovers.

## When it ships

- CLAUDE.md: tab processes become a sandboxed role; GPU drivers and OS
  codecs run inside tabs only with browser-selected `gpu`/`media` capabilities.
  Extend the purego/helper exceptions to those tabs while retaining the
  existing GPU and media helpers for single-process mode.
- [security-model.md](security-model.md): process table, site isolation
  row (tab, not site; frames share), Spectre section, the frame limit.
- ARCHITECTURE.md: the engine contract gains the remote implementation
  and the broker.

### Page lifecycle implementation

The host polls bounded busy/memory/pressure reports once per second, independently
of the page loop. Script and OOM interrupts run on the child's IPC handler, then
acknowledge a loop barrier; a child ignoring the request is killed after 1.5 s.
Child memory pressure only trims or stops that child and does not enter the
browser process's governor victim ranking.

Close confirmation runs beforeunload in order after input. The browser authorizes
one dialog for an outstanding close/navigation and requires its own document
activation. Only a browser dialog result can veto closing; a child's bare false
reply cannot. The UI retains its existing tab/window wait budgets.

Memory Saver holds a bounded discard-safety snapshot stable while the UI takes
it, terminates the discarded process, and restores history and scroll in a new
process. For now, edited controls, selects, media and custom history state keep a
remote tab live; their full state transport remains to be implemented. Remote
`Do` supplies this detached discard snapshot, not an arbitrary live DOM proxy.

### Accessibility transport

The UI attaches the tab's browser-owned Mirror only while the accessibility
hub is active. The child's existing engine tree builder publishes incremental
updates through a Mirror observer; actions go back to that child by subscription
and document epoch. A restart reattaches the remembered subscription with a
fresh engine tree. No child-selected TreeID enters the browser hub.

The host validates transactions on a dedicated worker with a four-message inbox;
the mux worker only queues bounded payloads. Limits: 128 KiB minus the wire header per message, 8192
bytes per string, 4096 nodes, depth 64, and 4 MiB of retained node accounting
(four times JSON size plus 1024 bytes per node). Candidate and published copies and the
inbox have additional bounded overhead. A burst of four updates is allowed,
then one every 30 ms; the engine normally publishes every 40 ms. Malformed,
oversized or sustained flooding updates end that tab, never partially change
the published tree. IDs, parent/child reciprocity, connectivity, cycles,
relations, roles, state bits, focus and document epochs are checked.

The browser alone grafts the Mirror under its WebView. Chrome-only roles and
child-tree grafts are refused. Names, roles, states and announcements are
the page's, as in one process: the WebView node above them is what tells
assistive technology they are page content. The document URL is the
browser's record, not the tab's. Bounds are clipped to the host viewport and again
to the browser's window clip, including after layout changes without a new
child update. Text geometry queries (character rectangles, the text
offset at a point) are answered by the tab's engine within the same
bounds.

### Page feature services
Desktop-site commands and screen snapshots flow only from the browser to the
child. The browser independently applies the desktop UA to broker requests and
remotePage replays desktop-site on restart. Reader extraction and PDF zoom stay
in the child, with fixed-size booleans and bounded zoom/preview state returned in
State; these reports authorize no browser settings or file access.

Spelling requests contain bounded page text or a word, never a dictionary path.
One browser checker job runs per tab, with a 128-request/second budget; the mux
worker only validates and starts it. Results contain capped ranges/suggestions.
Personal dictionary edits remain actions in the browser's context menu. A field
focus notification may use only a browser-recorded activation to request the
existing missing-dictionary notice.

The browser buffers at most one current PDF response (64 MiB) for saving. The
record's document ID and URL must still match the broker's top document; the
child cannot supply bytes, a name or an alternate URL to this save operation.
The viewer's save notification additionally consumes browser-recorded activation;
its callback runs outside the host mux worker. Browser toolbar saves call the
same checked path directly. Original server bytes are saved, including for POST
responses; child-generated incremental PDF form updates are refused.

OS drag events are recorded by the browser. The tab receives protected Files
metadata and one opaque drop handle, never OS paths. An accepted drop can redeem
that handle once, within 30 seconds; navigation, leaving and another drag revoke
it. Only the recorded paths are read, using the existing chooser size/count and
metadata rules. Reading and streaming run outside the single host mux worker.
Text uses at most sixteen 64 KiB messages, and URI metadata has a 96 KiB cap.

### GPU and media implementation (2026-12-31)

`host.HardwareCaps` computes the process capabilities from browser-held
profile preferences and the intended navigation URL. A remote page replaces
its process when a navigation or permission change requires different
capabilities. The broker checks the final fetched top-level URL before
committing or returning document bytes, including redirects and history
loads. A mismatched response is closed; at most one replacement request is
made per process. Its initiator is a browser document record, not a child
origin claim. Opaque local commits also pass the policy gate.

Processes are dedicated to one tab/profile and never shared. The one
spare (tabproc/host/spare.go) is a strict process that has never loaded a
page, adopted only by a tab that needs exactly the strict policy, the
default frame memory and the session's level. A strict spare cannot be
widened, and there is no hardware spare. Permissions never widen an existing process. Revocation replaces it
with a strict process. Reloading the same document retains the browser-checked
session history. Other process swaps still need full history/state parity.

Tab preparation loads and warms EGL/GLES on Linux only for GPU-capable tabs.
The local GPU adapter executes the existing validated command executor on
locked driver threads; no browser-to-helper GPU channel is introduced.
Readback is composited by the engine and uses the existing tab frame slots.
The adapter limits staging to eight contexts, each with a 64 MiB upload and
64 MiB download area, plus executor and driver allocations. A four-second
native command timeout terminates the tab. Strict tabs install no GPU opener
and use the CPU renderer. Missing hardware falls back to software WebGL.

Media-capable tabs install and probe the real registered platform backends
before final lockdown, through the existing checked hw wrappers: VA-API/V4L2,
VideoToolbox or Media Foundation. Linux reuses the media helper's device and
library policy, Windows keeps the D3D11 desktop and driver mitigations, and
macOS permits the existing VideoToolbox services. Strict tabs do not install
these backends. Android keeps its existing shell codec path.

A document-level hardware query (KHardwarePolicy, appended to the kind list)
contains exactly one nonzero 64-bit broker document ID. The reply contains one
byte of GPU/decode/encode bits. The browser derives both document and top-level
sites and the profile from its records, checks process capabilities, and
rechecks document liveness before replying. Admission is limited to 128 calls
per second and one preferences worker per tab. The child caches at most
broker.MaxDocs decisions, clears them on permission refresh, and rejects an
in-flight cache fill from an older refresh epoch. New processes start empty.
This preserves per-document decisions when multiple frame sites share a tab.

The appended State GPUContexts diagnostic is an unsigned byte capped at 64;
it grants no authority. The host does no GPU or native codec work. Tests cover
permission selection, immutable grant/revocation transitions, diagnostic
bounds and Linux sandboxed WebGL pixels with an actual GPU context count
(the GPU case skips when no render node exists).

Outstanding parity: GPU hardware contexts on Windows/macOS have no existing
backend in this tree; hardware prompt/hint transport, reloading existing
contexts after frame-only permission changes, full navigation state across
policy swaps, and the local GPU
context/staging budget need follow-up before declaring the parity gate met.

### WebRTC transport

A tab's PeerConnection uses `pc.Env.NewICE` to marshal ICE operations to
`host/rtc.go`. The browser owns ICE, candidate resolution, STUN/TURN,
UDP and TCP/TLS sockets, nomination and consent. Send has no address field:
only the consent-checked selected pair can carry a tab's DTLS/SRTP traffic.
DTLS, SRTP, SCTP, media tracks and codecs stay in the tab's existing stack;
its capture and audio playback continue through the browser services.

The browser derives document identity, ancestor security, profile settings,
local-network policy and capture grants from its records. It applies the
same engine RTC address and mDNS policy. Configured servers and remote ICE
candidates are bounded, parsed by the existing ICE stack, and subject to
those checks; they confer no general network capability. Document removal
cancels the agent, and tab exit closes every remaining agent and socket.

Each tab has a 64-job service queue and one service goroutine, separate
from the host mux. At most 64 agents exist, with the existing browser-wide
256-peer and 512-socket budget above them. Control operations are limited
to 128/second, IPC operations to 12000/second, and traffic to 3 MiB/second
per tab (including ICE/STUN/TURN writes). Each agent retains at most 256
pending events and 64 MTU packets in the relay, in addition to the ICE
stack's bounded candidate, pair and socket queues. Replies reserve worst
case JSON escaping before encoding and fit 96 KiB; stats are paginated.
The child polls a bounded batch every 10 ms; browser ICE timers and
revocation continue even if the child stops polling. Restarting a tab
creates fresh document-scoped environments and never reuses old handles.

### Translation and frame gates

Selection, context inspection and translation use document-scoped bounded
requests (`host/misc.go`, `ui/remotepage_misc.go`). The browser sends
translation batches to the selected provider and returns results only to
the current document. Navigation or process replacement invalidates old
work. Translation watches keep the engine's mutation debounce rules.

Frame responses pass X-Frame-Options and CSP frame-ancestors checks in
the browser. They also pass the process policy gate before document bytes
are delivered. A strict process can load any frame that passes the usual
checks. In a hardware-capable process, a network frame's site must be
allowed every hardware capability the process has, or the frame is
refused. Local blob and data content comes from documents already admitted
to the process. There are no separate frame processes. Browser-held
per-document permissions still decide whether a hosted frame may use
hardware; a frame cannot widen the process's capabilities.
