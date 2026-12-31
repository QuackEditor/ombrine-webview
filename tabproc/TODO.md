# tabproc TODO

- document.cookie goes to the browser (broker/cookie.go): one round
  trip per read, uncached, cut at 96 KiB of cookies (one process
  returns them all). A cache in the tab would need the browser to
  invalidate it on every jar change (responses, other tabs). The
  Storage Access API's unpartitioned cookies (engine/storageaccess.go)
  are not carried. Still to check: localStorage, sessionStorage,
  IndexedDB and the Cache API have no profile in a tab process (kept
  in its memory, not shared with other tabs or saved?).
- `broker/navdownload.go` copies the engine's download decision
  (engine/downloads.go `mustDownload`, `canRender`, `bookType`,
  `isComic`). Engine: export it from a small shared package so the two
  cannot drift (a type the engine downloads but the broker commits
  gives a tab that origin's authority).
- History steps get a 15 s browser-class grant limited to URLs the tab
  committed; a per-entry record (as the engine's session history) would
  be tighter.
- Input coalescing, if added in tabproc, must sum MouseEvent.DX/DY
  (locked pointer moves).
- Windows: frames.release is a no-op (Linux frees hidden tabs' frame
  pages with MADV_REMOVE). Decommitting a view of a pagefile-backed
  section needs a kernel32 call (unsafe, in the security-unsafe list).
- Windows frame memory: a section is committed whole when made, so
  DefaultShm is two 4K frames there (64 MiB per tab, charged even if
  unused; a larger viewport fails to resize). Better: SEC_RESERVE in
  platform/helper, with the browser committing each layout's slots in
  its own view before the tab draws (never the tab alone: an
  uncommitted page read by the browser would fault).

## Capture

- Frames go over the connection in 64 KiB credit steps: fine for a
  camera, heavy for 1080p screens. Use a shared-memory ring like the
  tab's own frames.
- Device IDs a page sees (engine's per-origin hashing) use the tab's
  in-memory salt: they change when the tab process restarts. The
  browser could hand stable per-origin handles instead.
- Windows: tab processes scan only the system fonts, not the user's
  (`%LOCALAPPDATA%\Microsoft\Windows\Fonts`): the AppContainer cannot
  read them. (Linux, Android and macOS tabs get the font directories
  from the sandbox, user fonts and expanded MobileAsset globs included.)
- Touch input: taps, pans, flings, raw touch events with their answers,
  pinch and double-tap zoom, long press and the touch selection are
  forwarded (host/touch.go, host/menu.go). Still a stub:
  TouchPanImmediate (false: a pan always waits for the page's answer).
- Context menu: "Inspect" (ContextInspect) answers nothing for a page
  in a tab process (no inspector across processes yet).
- DisplayScale (engine.Config) does not reach tab processes: a PDF in a
  zoomed tab draws its viewer's chrome at the page zoom, not at 100%.
- Audio output plays in the browser (host/audio.go, issue #33), which
  also shows the speaker icon and applies the tab mute (internal/audible).
  The browser's own autoplay gate is coarser than the engine's block
  modes (host/autoplay.go: any input since the origin changed). Not yet:
  samples in shared memory instead of 64 KiB messages.
- Apps and games (docs/widgets.md) have dedicated processes, broker
  policy, Web Storage and offline IndexedDB. Replace the 16 MiB
  IndexedDB snapshot with shared browser-side transactions so a
  concurrent writer can continue without reopening the app. Cache
  API, online WebSockets and private app processes remain open.
- Parity with one process (2026-12-31 audit; done: HTTPS-Only, typed
  network errors and interstitials, session restore, Android tests at
  the reduced level). Still missing in tab processes: the agent and the
  assistant (refused with an explanation: agent needs bounded commands
  to the tab's document), storage through the browser (see above),
  WebSockets, uploads, IME, pickers, display preferences, password
  fill, accessibility, WebRTC, GPU and hardware video. The old error
  page record (broker/failure.go) holds only the newest top-level
  navigation.
