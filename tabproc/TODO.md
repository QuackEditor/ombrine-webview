# tabproc TODO

- `broker/navdownload.go` copies the engine's download decision
  (engine/downloads.go `mustDownload`, `canRender`, `bookType`,
  `isComic`). Engine: export it from a small shared package so the two
  cannot drift (a type the engine downloads but the broker commits
  gives a tab that origin's authority).
- `about:search` is an internal page, so with tab processes it runs in
  the browser process, and it shows HTML fetched from the search
  engine. Its result links already go to a tab process with an opaque
  initiator; the page itself should render in a tab process, or the
  results be reduced to text and links the browser draws.
- History steps get a 15 s browser-class grant limited to URLs the tab
  committed; a per-entry record (as the engine's session history) would
  be tighter.
- Opaque frames under a web page (an iframe with `sandbox` without
  `allow-same-origin`, a `data:` iframe) get client 0 from the engine,
  so the broker refuses their subresources (images, scripts inside them
  do not load; fail-closed). Give them an opaque broker record (the
  engine reports the frame; the broker records it opaque under its
  parent) and have the engine use it.
- Pointer Lock in tab processes (remote tabs get NotSupportedError):
  forward engine Config.OnPointerLock (on, origin) to the browser
  through the UI's pointerLockHook(t), Page.SetPointerLockState(false)
  back to the tab, and MouseEvent.DX/DY in proto input encoding (a
  move coalescing in tabproc, if added, must sum DX/DY). The grab,
  banner, Escape and PointerUnlockEvent stay in the browser.
- Time zone: tab processes do not get the browser's zone. The Linux
  and macOS sandboxes set TZ=UTC, so Date in a tab shows UTC; a Windows
  tab reads the system zone. Send the zone name in the tab's start
  message and set time.Local there (time/tzdata is linked in).
- Windows: frames.release is a no-op (Linux frees hidden tabs' frame
  pages with MADV_REMOVE). Decommitting a view of a pagefile-backed
  section needs a kernel32 call (unsafe, in the security-unsafe list).
- Windows frame memory: a section is committed whole when made, so
  DefaultShm is two 4K frames there (64 MiB per tab, charged even if
  unused; a larger viewport fails to resize). Better: SEC_RESERVE in
  platform/helper, with the browser committing each layout's slots in
  its own view before the tab draws (never the tab alone: an
  uncommitted page read by the browser would fault).

## Permission state at load

A tab's KPermState for a new document is handled on the tab's worker
while the document's body arrives on its stream: an inline script
reading `Notification.permission` or `navigator.permissions.query` at
load may see the previous state for a moment. The browser still
decides every request. Fix: carry the PermState in the document's
response head (proto.EncodeHead), applied before the parser runs.

## Capture

- Frames go over the connection in 64 KiB credit steps: fine for a
  camera, heavy for 1080p screens. Use a shared-memory ring like the
  tab's own frames.
- A tab capturing itself ("this tab" in the prompt) is the tab's own
  rendering: the indicators do not show it yet.
- Device IDs a page sees (engine's per-origin hashing) use the tab's
  in-memory salt: they change when the tab process restarts. The
  browser could hand stable per-origin handles instead.
- The engine's "blocked camera" address bar state (CameraBlocked) is
  not reported for tab processes.
