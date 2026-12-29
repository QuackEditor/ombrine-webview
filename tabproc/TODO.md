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
- Pointer Lock and fullscreen refuse opaque documents (a data: page, a
  sandboxed iframe with allow-pointer-lock): the broker records them
  with no origin, where the engine reports "null". Allow them once the
  broker records opaque frames (see above), naming no site.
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
- User-installed fonts (`~/.local/share/fonts`, `~/Library/Fonts`):
  the sandbox lets a tab read them, but the tab gets no HOME and so
  never scans them; single-process mode uses them. Pass the font
  directories to the tab (Init) instead of having it recompute them.
- macOS: the MobileAsset font glob (`/System/Library/AssetsV2/
  com_apple_MobileAsset_Font*`, downloadable CJK faces) needs a listing
  of AssetsV2, which the tab's profile denies: tabs miss those fonts.
  Pass the expanded directories to the tab instead (as for user fonts).
- Touch input: taps, pans, flings and raw touch events with their
  answers are forwarded (host/touch.go). Still stubs
  (ui/remotepage_stubs.go): long press (it opens the context menu or a
  touch selection, both absent from tab processes), the touch selection
  handles and commands, pinch and double-tap zoom (PageScale,
  PinchZoom, DoubleTapZoom), TouchPanImmediate (false: a pan always waits
  for the page's answer).
- Audio output: tab processes cannot reach the system's sound service
  (on macOS, CoreAudio crashed the tab with SIGBUS, issue #33). Stopgap:
  the tab disables audio output at start-up and pages play silently
  (bee37af4c, platform.DisableAudioOutput).
  Real fix: broker the samples to the browser process (a KAudioOutput
  stream, the reverse of KAudioOpen), which plays them.
