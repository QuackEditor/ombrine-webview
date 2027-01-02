# Changelog

All notable changes to Ombrine are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and the project uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- **Tab processes** (experimental) now start on Ubuntu 23.10 and later:
  the `.deb` installs an AppArmor profile, like the ones Ubuntu ships
  for Firefox and Chrome, that lets Ombrine's sandbox use user
  namespaces. Where the system refuses them, tabs use a reduced sandbox
  (Landlock and the system call filter, without the GPU or hardware
  video) instead of failing to start. Where there is no sandbox at all,
  such as a kernel without Landlock, tabs run in the browser process
  and a bar says so. Settings shows which sandbox tabs get and why.
- With tab processes on, a new tab starts at once: the browser keeps one
  spare tab process ready (not on machines under 4 GB).
- With tab processes on, private tabs in regular windows and sandboxed
  popups run in tab processes too, and tabs in processes record
  browsing history.
- When tab processes together use more than half of the memory (a
  quarter on Android), the least recently used background tab is put
  to sleep as Memory Saver does. The browser measures each tab process
  from the OS on Linux, Android, Windows and macOS.
- With tab processes on, a new-password field can offer a generated
  password, and address fields can fill a saved address. The vault
  stays in the browser; the tab receives only the choice the user made.
- Terminal tabs (`about:terminal`) work on macOS and Windows too, not
  only on Linux: macOS over a pseudo-terminal, Windows over the console
  infrastructure (ConPTY), which Windows 10 version 1809 and later
  provide. On other systems a terminal tab still reports an error.

### Developer

- `perfbench -tab` runs Ombrine's side of a benchmark in a sandboxed
  tab process, to compare it with the in-process engine.
- perfbench no longer hovers or clicks targets that another element
  covers (amazon.fr's cookie banner took the "hover results" step).

## [1.0.0] - 2027-01-01

### Added

- **Apps and games**: small HTML and JavaScript apps kept in the
  browser, each its own sandboxed origin at `app://<id>/` with its own
  storage ([apps and games](docs/widgets.md)). Open them from the
  toolbar, the menu, the address bar or live tiles on the new-tab page.
  An offline app never uses the network; an online app reaches only
  the servers you approved, and only for data, images, fonts, media and
  WebSockets. Web pages can't load or detect apps, and apps never get
  the camera, microphone, location, notifications, passkeys or WebRTC.
  App data is never evicted or cleared with site data. Apps can be
  searched, kept as favorites, given an icon, exported and imported as
  packages you review before installing, copied for editing, and
  updated from signed releases you review first and can roll back.
  **Discover** browses the official signed catalogue at apps.ombrine.org
  (19 apps and games), checked with the release key built into the
  browser; `-app-catalog` picks another catalogue, or `off` for none.
- **AI chat tabs** can build an offline app: the chat writes it file by
  file, tests it and repairs what fails, then opens it as a preview
  without permissions, clipboard or downloads. Chats can be resumed and
  earlier app versions restored without losing the app's data. An
  experimental ChatGPT sign-in ([ChatGPT sign-in](docs/chatgpt-signin.md))
  works next to API keys; on Android it can use a FIDO2 security key
  over NFC or USB.
- Tab processes (still an experiment, off by default) now do nearly
  everything a tab does in one process
  ([tab isolation](docs/tab-isolation.md)):
  - accessibility (screen readers), text selection, caret browsing,
    input methods and soft keyboards, file inputs, touch form sheets
    and the page's own `<select>` popups;
  - desktop site, reader view, the PDF viewer (save included),
    spellcheck, drag and drop, find, translation and the developer
    tools' DOM view;
  - WebSockets, WebRTC calls (the browser holds the network connections
    and relays them for the tab), `blob:` URLs shared between same-site
    tabs, and uploads of any size;
  - localStorage, sessionStorage, IndexedDB, the Cache API,
    BroadcastChannel and Web Locks, kept by the browser so data
    survives a tab crash and is shared between tabs;
  - content blocking, JavaScript tiers, HTTPS-Only, error pages,
    session restore, saved passwords, passkeys and HTTP sign-in;
  - GPU WebGL and hardware video: only tabs of sites you allowed run
    with the wider sandbox they need, frames of other sites are refused
    there, and changing a permission moves the tab to a new process.
  Still missing in tab processes: service workers, WebTransport, and
  the agent and assistant on a tab's page.
- Build Ombrine for Android on the phone itself, in Termux:
  `android/build.sh` no longer needs the Android SDK when `aapt2`, `d8`
  and `apksigner` are installed, aligns with a new `cmd/zipalign`
  (byte-identical to the SDK's for our APKs), and fetches the pinned
  Android platform ([building](docs/building.md#on-the-phone-itself-termux)).
  A build names itself after `git describe`.
- `curl -fsSL https://ombrine.org/install.sh | sh` installs the latest
  release on Linux and macOS, checked against the release list on
  ombrine.org, and builds Ombrine from source in Termux on Android
  ([download](https://ombrine.org/download.html#terminal)).
- `irm https://ombrine.org/install.ps1 | iex` does the same on Windows 10
  and 11: the x64 setup runs silently, ARM PCs get the arm64 ZIP with a
  Start menu entry, Default apps registration and an uninstaller.
- Android: a downloaded app (`.apk`) can be installed from Ombrine: after
  **Keep** and **Open anyway** it goes to Android's package installer,
  which asks you to allow installs from Ombrine the first time
  ([files](docs/files-and-printing.md#download-files)).
- `text-wrap: pretty` avoids a lone short word on the last line of a
  paragraph: as in Chromium, the last four lines are rebroken at their
  existing break points, keeping the line count. Contributed by
  [@stagas](https://github.com/stagas) in
  [#38](https://github.com/ombrine/ombrine/pull/38).
- `text-wrap: balance` evens out the lines of headings and other short
  blocks (up to 10 lines), around floats and with `text-indent`.

### Changed

- Touch scrolling no longer jumps at the start of a drag: the page
  follows the finger from where it leaves the 8 dp tap area, as in
  Chromium, instead of catching up on the whole tap area at once.
  Contributed by [@drewwells](https://github.com/drewwells) in
  [#39](https://github.com/ombrine/ombrine/pull/39).
- iOS: flings follow the screen's refresh rate (up to 120 Hz on
  ProMotion iPhones and iPads) instead of assuming 60 Hz, and adapt
  when the rate changes, as in Low Power Mode. Contributed by
  [@drewwells](https://github.com/drewwells) in
  [#40](https://github.com/ombrine/ombrine/pull/40).
- The warning for risky downloads says they can harm your "device", not
  your "computer".

### Fixed

- Reader view no longer pans sideways on phones: a long article address
  in the footer, or a long word in the title, made the page wider than
  the screen; long words now break in the whole reader page.
- Scrolling a feed whose avatars are images inside inline SVG no longer
  leaves blank stripes while the avatars load: each arriving avatar
  repaints only its own SVG instead of the whole page.
  Contributed by [@drewwells](https://github.com/drewwells) in
  [#41](https://github.com/ombrine/ombrine/pull/41).
- A focused field's outline no longer shows through a dropdown or popup
  positioned over it: outlines are drawn after the element's own
  content and before positioned elements on top, as in other browsers.
  Contributed by [@stagas](https://github.com/stagas) in
  [#37](https://github.com/ombrine/ombrine/pull/37).

### Security

- With a proxy set, a call's relay (TURN) server given by name was
  looked up by the proxy, so a page could make the proxy connect to
  this computer or the local network. Ombrine now looks the name up
  itself, checks the address like any other call destination, and asks
  the proxy for that address only; a name it can't look up is refused.
  Numeric spellings of addresses (`127.1`, `0x7f000001`) are checked
  the same way.
- One IndexedDB write into a store with many indexes could make the
  browser allocate tens of gigabytes before any limit applied. Index
  keys are now counted against one budget per write, before they are
  stored.

## [0.6.0] - 2026-12-30

### Added

- Sandboxed tab processes, an experiment that is off by default: check
  **Run each tab in its own sandboxed process** in Settings › Privacy
  and security, or start with `-tab-process`. Each new tab then runs
  its pages in a process of its own, inside the system's sandbox, with
  no access to your files, the network or other tabs. The browser
  loads everything for it and checks what it may read of other sites,
  and keeps the cookies, permissions, downloads and sound. On Linux
  (namespaces, Landlock, seccomp, and no executable memory), Windows
  (AppContainer at low integrity, no win32k calls or dynamic code),
  macOS (Seatbelt) and Android (seccomp); iOS stays one process.
  Dialogs, sign-in prompts, new tabs, downloads, the clipboard,
  notifications, location, camera, microphone and screen sharing,
  sound, Pointer Lock, fullscreen, touch, pinch zoom, context menus,
  `about:search` and the system media controls work in them. Each tab
  uses more memory. On Linux, `-tab-process-names` names each process
  after its site (off by default: every local user could see it).
  Sound in tab processes was reported by
  [@drewwells](https://github.com/drewwells) in
  [#33](https://github.com/ombrine/ombrine/issues/33).
- The phone menu has the desktop's zoom, passwords and recently closed
  tabs, with a **More** row and a sheet that scrolls.
- An AltStore Classic and SideStore source for the iOS app, on
  ombrine.org.
- A hidden easter egg.
- A Chromium extension, `ombrine-V-chromium.zip`, for running Ombrine
  as WebAssembly in a tab with optional per-site access and no relay.
- System media controls: what a tab plays shows up where the system
  shows media (Android's notification shade and lock screen, GNOME and
  KDE through MPRIS, the Windows media overlay, macOS Now Playing), with
  the page's title, artist and artwork, and the site's name. Play,
  pause, seek, next and previous, media keys and headsets control it. A
  private tab shows only "Private tab", without artwork.
- Styled range sliders: `::-webkit-slider-runnable-track` and
  `::-webkit-slider-thumb` now paint for `appearance: none` sliders,
  and pointer input follows the styled thumb's width. Contributed by
  [@stagas](https://github.com/stagas) in
  [#36](https://github.com/ombrine/ombrine/pull/36).
- Optional experimental stepped touch scrolling in Settings › Appearance,
  for three-line jumps while dragging and coasting on touch screens.
- Pointer Lock, for games and 3D viewers that steer with the mouse.
  After a click, a site can hide the pointer and read its movement. A
  notice names the site, and Esc always brings the pointer back, as do
  switching tabs or windows. On Linux (X11, and Wayland compositors
  with pointer constraints), Windows and macOS.
- `word-break: keep-hangul`: Korean wraps only at spaces, while
  Chinese and Japanese characters still wrap anywhere.
- NetAPI compromised domains, another opt-in list in Settings ›
  Privacy and security › Phishing and malware protection: phishing and
  malware sites seen in the last 48 hours. Off until you turn it on.
  Contributed by [@slavaolesik](https://github.com/slavaolesik) in
  [#25](https://github.com/ombrine/ombrine/pull/25).

### Changed

- Faster JavaScript and WebAssembly: the interpreter speeds up common
  property, argument, number and string paths, Map and Set reuse and
  weak references; WebAssembly speeds up reference calls, garbage-
  collected objects and counted loops. Text shaping keeps half the
  memory for its cache.
- Site permissions sit together behind one site settings button in the
  address bar, with JavaScript first; the separate JavaScript button
  shows only while scripts are blocked everywhere.
- The security model describes the update check and the revocation
  list.
- The AI assistant's YOLO warning now spells out what a page could make
  the assistant do while you are signed in (send messages in your name,
  buy things, delete your data, send what it read elsewhere, download
  files), and its checkbox says so instead of "I understand the risks".

### Fixed

- On Android, the end of a scroll no longer reopens the on-screen
  keyboard (as on `about:search` after a search), scrolling shows new
  frames sooner, and a video playing in the background no longer stops
  for good when another tab holds a paused one.
- With assistive technology active, discarding a background tab frees
  its page's memory again, instead of ending in "This page used too
  much memory" ([#21](https://github.com/ombrine/ombrine/issues/21)).
- Upright glyphs in vertical text no longer draw with another font when
  a line uses many fonts.
- Rounded borders with a transparent or differently colored side, such
  as the common CSS spinner, no longer break into separate arcs; joins
  between sides of different widths follow the width ratio as in
  other browsers. Contributed by [@stagas](https://github.com/stagas)
  in [#35](https://github.com/ombrine/ombrine/pull/35).
- Text in a scrolled box with fractional line heights (such as
  `font: 12.5px/1.5`) no longer wobbles while smooth scrolling: lines
  move together, snapped to device pixels, also inside scaled
  containers. Contributed by [@stagas](https://github.com/stagas) in
  [#34](https://github.com/ombrine/ombrine/pull/34).
- Small touchpad movements on Linux (X11) are no longer lost, and
  touchpad scrolling now eases smoothly instead of moving in whole
  pixels, also in nested scrollers. Smooth scrolling through XInput2 is
  now on by default; set `BROWSER_USE_XINPUT2=0` to use plain wheel
  buttons instead. Reduced motion turns the easing off.
  Contributed by [@stagas](https://github.com/stagas) in
  [#32](https://github.com/ombrine/ombrine/pull/32).
- A CSS background image no longer stays missing, or stuck on an old
  frame of an animation, when a script took its element away, hid or
  moved it and put it back before the image arrived or the animation
  moved on. Contributed by [@drewwells](https://github.com/drewwells)
  in [#31](https://github.com/ombrine/ombrine/pull/31).
- `position-visibility` reads back as `anchor-visible` and
  `anchor-valid`, the names in the current spec and in Chrome; the
  older plural spellings are still accepted. Contributed by
  [@stagas](https://github.com/stagas) in
  [#30](https://github.com/ombrine/ombrine/pull/30).
- An absolutely positioned form control without a set size, such as a
  `<select>` or a text field given `inset: 0`, stretches between its
  insets as in Chrome, so its text is centered in the field and a
  click anywhere in it reaches the control. Contributed by
  [@stagas](https://github.com/stagas) in
  [#29](https://github.com/ombrine/ombrine/pull/29).
- iOS scrolling uses display-paced Metal presentation to avoid costly
  Core Animation snapshots of the browser's reusable pixel buffers.
- YouTube and YouTube Music keep playing when their tab or the browser
  goes into the background. Manual pause and playback controls still
  work, and background rendering and timer throttling stay in effect.
- A table inside a grid now fills its column instead of shrinking to
  its content, and an `inline-grid` of icons or boxes without text sits
  on the text line instead of resting on its bottom edge. Contributed
  by [@drewwells](https://github.com/drewwells) in
  [#26](https://github.com/ombrine/ombrine/pull/26).
- `word-break` and `line-break` on a link or other inline element now
  apply to its text, so a long address or checksum set to `break-all`
  wraps instead of running out of its box. Contributed by
  [@drewwells](https://github.com/drewwells) in
  [#22](https://github.com/ombrine/ombrine/pull/22).
- Transitions and animations of `letter-spacing` and `word-spacing`
  from `normal` now run instead of jumping to the end, and `tab-size`
  switches between a number of spaces and a length halfway through
  instead of blending them.
- Emphasis marks (`text-emphasis`) sit over their character when the
  text is letter-spaced, including letters with combining marks.
- `text-transform: capitalize` capitalizes small Roman numerals (ⅰ
  becomes Ⅰ) again.
- A right-to-left page whose root element uses `text-align:
  match-parent` aligns its text to the right.
- Text cut short by `text-overflow: ellipsis` keeps each letter
  together with its accents.
- Scripts that a page defers, module scripts included, wait up to 10
  seconds for its style sheets and the ones those import, so start-up
  code measures the styled page. A style sheet whose link loses its
  address, or whose media stop matching, no longer holds them.
  Contributed by [@drewwells](https://github.com/drewwells) in
  [#28](https://github.com/ombrine/ombrine/pull/28).
- A page's pending deferred scripts no longer run in content that
  `document.open()` or `document.write()` put in its place.
  Contributed by [@drewwells](https://github.com/drewwells) in
  [#28](https://github.com/ombrine/ombrine/pull/28).
- `text-transform: uppercase` and `lowercase` follow the page's
  language and Unicode's full case rules: ß becomes SS, a final Greek
  sigma becomes ς, and Turkish text keeps its dotted and dotless i.
- Control characters in text show as a visible symbol instead of
  vanishing, and a carriage return counts as a space.
- An ideographic space or other wide space at the end of a line no
  longer pushes the line's text off center or right alignment, nor
  widens a box sized to its content.
- `text-indent` also moves an absolutely positioned box placed where
  the first line starts, and `each-line` indents the line after a
  block inside the text.
- With `white-space: pre-wrap`, spaces at the end of the text or
  before a line break stay on the line as far as they fit, so they
  count in right or centered alignment and in a box sized to its
  content; and the last character before a line break counts with its
  full width, so right-aligned `pre-wrap` and `pre-line` text no
  longer sticks out of its box. Contributed by
  [@drewwells](https://github.com/drewwells) in
  [#27](https://github.com/ombrine/ombrine/pull/27).

### Security

- A page could stop a scrolled text box from painting by giving it a tiny
  line height.
- Subresource requests that leave a site and are redirected back to it
  now count as cross-site: they send `Sec-Fetch-Site: cross-site` and no
  `SameSite=Strict` or `Lax` cookies. CORS preflights say `Sec-Fetch-Mode: cors` and
  `Sec-Fetch-Dest: empty`.
- `upgrade-insecure-requests` now also applies to modules fetched ahead of
  time, so an `http:` JSON or JavaScript module is never loaded over plain
  HTTP from a page that asks for the upgrade. Service workers no longer
  fetch modules ahead of time.
- A text box of more than 10,000 lines no longer re-measures its whole
  text on every caret blink and keystroke.
- The developer tools Console formats only the part of a huge string or
  error stack that it shows.
- A service worker stored in the profile runs only if its script has the
  site's own origin.

## [0.5.0] - 2026-12-28

### Added

- Import JSON modules with `with { type: "json" }`, in static and dynamic
  imports and module workers. Module loading checks the response MIME
  type, CSP, CORS and integrity metadata. Contributed by
  [@drewwells](https://github.com/drewwells) in
  [#20](https://github.com/ombrine/ombrine/pull/20).
- Developer tools with a desktop dock and a separate tab on phones:
  inspect elements and accessibility, edit CSS and storage, inspect
  network responses, debug JavaScript with breakpoints and watches,
  record performance and compare memory snapshots. Open them with F12,
  Ctrl+Shift+I or Inspect in a page's context menu.

### Changed

- Follow the system text size on Android and iOS, including live changes.
  Menus, prompts and browser controls make room for larger labels and
  scroll when needed. Android page text follows the preference; iOS pages
  can opt in with `font: -apple-system-body`.
- JavaScript runs faster again, about 15% on average in game logic and
  small scripts: small numeric functions run without a call frame,
  counted loops, property and element updates, array pushes, string
  joins and short eval bodies take shorter paths.

### Fixed

- Remove the empty subtitle space under single-line site-control switches,
  including **Clear site data on leaving**.
- Show focus indicators for autofocus and page-script focus according
  to keyboard or pointer use, including dialog focusing and explicit
  `focusVisible` options. Contributed by
  [@drewwells](https://github.com/drewwells) in
  [#19](https://github.com/ombrine/ombrine/pull/19).
- Buttons inside links now follow the link when they have no form action
  to perform. Contributed by
  [@drewwells](https://github.com/drewwells) in
  [#18](https://github.com/ombrine/ombrine/pull/18).
- Keep the text cursor of form fields in step with the text when the page
  sets letter-spacing, word-spacing or font features. Contributed by
  [@ai-libera](https://github.com/ai-libera) in
  [#17](https://github.com/ombrine/ombrine/pull/17).
- Textareas report the height of their text in `scrollHeight`, so message
  boxes that grow with their content do, and scroll, with a scrollbar,
  when the text does not fit. Contributed by
  [@ai-libera](https://github.com/ai-libera) in
  [#17](https://github.com/ombrine/ombrine/pull/17).

## [0.4.0] - 2026-12-27

### Added

- Scroll smoothly with touchpads and high-resolution wheels on X11 when
  `BROWSER_USE_XINPUT2=1` is set (off by default). Contributed by
  [@ai-libera](https://github.com/ai-libera) in
  [#16](https://github.com/ombrine/ombrine/pull/16).
- Check for security updates: once a week by default (Settings, About),
  Ombrine reads a small signed notice from ombrine.org, says which
  update is available and why it matters, and links to the download
  page. It never downloads or installs code, and sends nothing that
  identifies you. Verify a downloaded file against the signed checksums
  from the About page.
- Optional Certificate Transparency checks, off by default, with a log
  list you choose and download only after you confirm; automatic
  refreshes need separate consent.
- Manage root certificates per profile and inspect the certificate chain
  from site information.
- Run local WebDriver Classic tests with `-webdriver` in a fresh temporary
  profile, headless or with a desktop automation indicator.
- A Debian/Ubuntu package for amd64 (`ombrine-VERSION-linux-amd64.deb`),
  which adds Ombrine to the applications menu and offers it as a default
  web browser.
- Ombrine ships its own color emoji (Noto Color Emoji) on every
  platform, so emoji look the same everywhere and recent ones show on
  older systems. Settings, Appearance, Emoji style switches to the
  system's emoji.

### Changed

- Follow the system text size on Windows, GNOME and with `GDK_SCALE`, in
  every window, live.
- Decode H.264 and HEVC video on iOS and use hardware VP9 and AV1
  decoding on supported devices (reported by drewwells).
- Show Chinese, Japanese and Korean text upright in vertical writing,
  with vertical punctuation and support for CSS `text-orientation`.
- Render variable CFF2 system fonts, share memory across regional CJK
  fonts and respect Hong Kong and Macau glyphs. On Android, follow the
  device language and serif preferences for CJK fallback.
- Long-lived tabs: large sessions restore faster, eligible background
  tabs are trimmed and their state comes back when you return.
- Site controls on desktop and phones are gathered in one place.
- JavaScript runs faster (property caches, superinstructions, faster
  arrays, strings, regular expressions and Math) and uses less memory
  for values.
- Acid3 passes 100 of 100 numbered tests.

### Fixed

- Reopen the keyboard on Android and iOS when tapping anywhere in a
  focused text field (reported by drewwells).
- `scrollend` fires once after a scroll gesture, not on every step.
- Typing a minus sign or another incomplete value in a number field is
  kept, and forms block submitting invalid input.
- On phones and tablets, sites like YouTube no longer pick a video format
  that only a slow software decoder plays (AV1 on many older phones), and
  stream one the hardware decodes instead.
- Ombrine starts again on Android 10.
- Same-origin SVG documents loaded in iframes and objects are now
  accessible through `contentDocument` and `getSVGDocument()`.

## [0.3.0] - 2026-12-27

### Changed

- Install Ombrine on Windows x64 with a Start menu entry and optional
  desktop shortcut, or use the portable ZIP. Setup adds Ombrine to
  Default apps for HTTP and HTTPS.
- Display color emoji and Simplified Chinese with bundled Noto fonts on
  iOS.
- Make release builds easier to reproduce and verify.
- Unlock saved passkeys directly from a passkey-only sign-in field.
- Explore web pages and edit text with TalkBack on Android.
- Choose approximate or precise location access for sites while browsing
  in the foreground.
- Keep information bars and permission prompts readable on narrow
  screens (reported by drewwells).
- Allow debugging the iOS app when the installation signature permits
  it.
- Play Deep run on about:ombrine and offline error pages, including in
  text mode.
- Rename the “Chrome-like” privacy preset to “Permissive” on the welcome
  page.
- Save an encrypted profile across visits in the web version when the
  server supports it.
- Read EPUB and FictionBook files with a table of contents and saved
  reading position.
- Zoom and rotate images, browse local folders as galleries, and read
  CBZ comics.
- Inspect JSON and XML in a searchable tree and preview CSV and TSV
  files in sortable tables.
- Use Shift+right-click or Shift+F10 to open the browser menu. Enable
  text selection for the page or unblock right-click, copy, and paste
  for individual sites.
- Monitor and control background downloads on Android. On iOS, receive
  local notifications and continue downloads briefly in the background.
- Pull down at the top of a page to reload on Android and iOS phones.
  Turn the gesture off in **Settings › Appearance**.
- Make touch scrolling smoother on phones.
- Improve font discovery on iOS and avoid blank emoji when a fallback is
  available.
- Delay decoding large still images until they are needed.
- Render gradients, text shadows, and embedded fonts more accurately.
- Improve image sizing and text alignment in flex layouts.
- Speed up nested tables and flex boxes and keep later content visible
  on complex pages (reported by drewwells).
- Choose responsive images more accurately and wait to load lazy audio
  and video until they come into view.
- Show the correct connection error on Windows when a server refuses or
  resets a connection.
- Prevent cleared site data from returning through pending connections
  and protect private print job titles.
- Prevent pages and workers from keeping access to site data while you
  clear it.
- Limit memory and processing time used by WebSocket connections.
- Improve animations of intrinsic sizes and colors, and render more CSS
  math expressions correctly.
- Preserve print margin rules when pages edit styles and update sibling
  styles after list edits.
- Keep generated content and container queries up to date when elements
  move in a list.
- Reduce styling work on pages with repeated elements.
- Fix backward navigation through filtered document nodes and update
  media queries when embedded frames resize.
- Reuse shadows and rounded backgrounds across boxes of different sizes
  to speed up painting.
- Improve compatibility with pages that insert scripts during loading
  and XML documents with default attributes.
- Fix dialog focus, canvas color handling, and stale storage events
  after navigating back.
- Limit memory used by cached pages and restore scroll positions in
  discarded tabs.
- Load cached phishing protection at startup and handle more tracking
  parameter rules.
- Display more JPEG images from cameras and stop decoding canceled
  images sooner.
- Reduce delays in JavaScript pattern matching and in scripts with many
  live Map or Set iterators.
- On phones, move JavaScript controls to the menu to give the address
  bar more room and keep keyboard navigation working.
- After GPU WebGL or JavaScript permission changes, offer to reload tabs
  with unsaved state and reload other affected tabs automatically.
  Prevent clicks from activating a different button when a notification
  bar changes.
- Reduce copying when displaying full-window GPU WebGL content.
- Improve screen sharing on Linux, support copying images on more
  desktops, and reduce audio latency on Windows and macOS.
- Return more accurate dimensions and styles to scripts, including for
  generated content.
- Improve canvas video capture and support more file and font operations
  in web workers.
- Support precise sums and concatenated iterators in JavaScript.
- Use less memory for compiled JavaScript regular expressions.
- Keep long JavaScript string searches interruptible.
- Fix blended backgrounds, background images on images, and missing
  ellipses after truncated text.
- Keep more links readable in text mode and preserve SVG illustrations
  in figures.
- Keep search fields wide enough for their submit buttons in text mode.
- Improve canvas text and SVG rendering, including nested images.
- Read Markdown with an outline, a raw view, and opt-in images. Browse
  text, source code, and patches with line numbers, highlighting,
  wrapping, adjustable tabs, and a line jump.
- Support smooth scrolling requested by pages and respect reduced motion
  preferences.
- Defer automatic filter and threat list updates on metered networks by
  default on Android, Windows, and Linux with NetworkManager. To opt in,
  turn on **Refresh lists on metered connections** in Privacy and
  security.
- Reduce memory spikes and improve frame handling on iOS.
- Save downloads to Files on iOS and improve keyboard input and tab
  shortcuts.
- Use VoiceOver to explore web pages and browser controls on iOS, with
  actions, rotors, and live announcements.
- On iOS, the address bar keyboard has a space key, and number fields
  that accept negative numbers get a minus key (contributed by
  drewwells).
- On iOS, page password fields no longer show the system Passwords
  button, whose saved logins are not tied to the site (contributed by
  drewwells).
- Improve reliability when starting GPU rendering on Linux.

## [0.2.0] - 2026-12-26

### Added

- Support for the keyboard **Copilot** key (Shift+Super+F23 / Shift+Win+F23)
  on Linux and Windows: toggles Ombrine's AI assistant panel by default
  (opening its setup state if no provider is configured), and can be
  reassigned to other browser actions or disabled in `about:settings` under
  **AI assistant**.
- Android: private tabs (kept in memory only, screenshots blocked while
  one is open), and microphone and camera for video calls, asked for only
  when a page uses them.
- iOS: native app for iPhone and iPad (iOS 15 or later), published as an
  unsigned `.ipa` (`ombrine-VERSION-ios-unsigned.ipa`, covered by
  `SHA256SUMS`) for sideloading (including in the EU) by signing it
  yourself with AltStore Classic, SideStore, Sideloadly or Xcode; first
  version limits: no sound, camera, microphone, system notifications
  (in-browser toasts are used instead), downloads to the Files app, GPU
  WebGL (software WebGL only), or H.264/HEVC video.
- WebSocket compression (permessage-deflate), with limits on output
  size and compression ratio against decompression bombs.
- The web version (`wasmdemo` and `wsproxy`) can serve over HTTPS and
  require client certificates.
- A [roadmap](docs/roadmap.md) for the next version.

### Changed

- The default browser identity is now Firefox (with `Ombrine/x.y` appended
  and without Chrome client hints); Chrome, Edge and Safari stay available
  in Site compatibility.
- TLS: replaced the Chromium-shaped ClientHello with Ombrine's own
  explicit TLS 1.2+ profile (`netload.NewTLSConfig`) across HTTP/1.1,
  HTTP/2, WebSocket, DNS over HTTPS and TURN over TLS: forward-secret
  AEAD cipher suites only (AES-GCM and ChaCha20-Poly1305; TLS 1.2 CBC-SHA
  suites dropped), `X25519MLKEM768` post-quantum hybrid plus `X25519`,
  `P-256`, `P-384` and `P-521` with `(X25519MLKEM768, X25519)` key shares,
  identical extensions in private windows without session resumption, and
  pinned JA3/JA4 fingerprints distinct from Go defaults, Chrome and
  Firefox.
- Faster GPU WebGL: a 1080p canvas now reaches 60 frames per second
  (24 before), with about two thirds less CPU per frame in the browser.
- Faster CSS filters and shadows, and faster JavaScript Maps, property
  access, calls, RegExp, Date and JSON.parse.
- CSS flexbox and grid conformance: web-platform-tests flexbox results
  went from 70% to 95%.

### Fixed

- Fire `scrollend` once after a scroll gesture and any momentum finish
  (reported by drewwells).

- Android: the screen no longer stays black after the app is updated.
- About 150 smaller fixes across layout, graphics, fonts, PDF, media
  and hardware video, WebRTC (lip sync, keyframe requests, statistics),
  WebGL, WebAssembly, the DOM, networking, text mode and the interface;
  see the commit log for details.

### Security

- Certificates are checked against a built-in list of revoked
  intermediate certificates and recently revoked key-compromise leaf
  certificates, without contacting certificate authorities.
- JavaScript engine: fixes for BigInt exponent overflow and size limits, a
  RegExp data race, string concatenation corrupting surrogate pairs, a
  panic on cyclic module loads, a prototype-cycle hang, memory accounting
  of `Atomics.waitAsync` and `ArrayBuffer.transfer`, and quadratic or
  memory-limit bypasses in JSON, arrays, typed arrays, strings, RegExp,
  Intl, collections, the compiler and module linking.
- HTML, CSS, URL and encoding parsers: closed an `attr()` URL taint bypass,
  bounded allocations in `var()`, generated content, grid, style
  invalidation, value lists, forms, IPv4 and `data:` URLs, CSS URLs now
  resolved with the WHATWG URL parser, CSSOM identifiers escaped when
  serialized, fixed a cubic-time case and marker leaks in the HTML
  parser, `document.write` re-entrancy and fragment shadow roots, and
  aligned multi-header `Content-Type`, BOM sniffing and `<meta>`
  prescanning with the standards.
- DOM and Web APIs: fixed type confusion in WebCodecs and WebAuthn, a
  Range panic on interrupt, closed-shadow-root retargeting depth, Trusted
  Types, namespace and event-handler compilation bypasses, Service Worker
  and AudioWorklet CSP, Trusted Types, CORP, COEP and origin checks, a
  Cache API no-cors header bypass, an IndexedDB key hang, partitioning of
  BroadcastChannel and Web Locks, cross-origin WindowProxy, `file:`
  pushState and timing leaks, and budgets for background jobs and memory.

## [0.1.1] - 2026-12-25

### Fixed

- GNOME/Wayland windows without a server-side title bar can now be moved,
  resized, maximized, minimized and closed, with client-side window
  controls and edge resizing (GitHub #2).
- Fixed a crash when selecting text on Wayland, seen on YouTube with
  GNOME (GitHub #3).

### Security

- Filter lists can no longer hand pages code-shaped text, in values or in
  names. Every value a list puts into page JavaScript, storage, cookies or
  the DOM is a word from Ombrine's fixed vocabulary or a single integer;
  names (storage items, cookies, attributes, property paths) must look
  like identifiers; lists can no longer supply JSON objects or arrays
  (only the fixed `emptyObj` and `emptyArr`). This closes the gap noted in
  0.1.0. Out of scope: a page that decodes stored data (such as base64 or
  character codes) and then evaluates it; lists can also still delete page
  text.

## [0.1.0] - 2026-12-24

The first release: a desktop web browser written entirely in Go, with its
own engine. It runs on Linux (X11 and Wayland), Windows and macOS, and
as an early preview on Android.

### Added

#### Engine

- HTML parser following the WHATWG specification (99.95% of the html5lib
  tree-construction tests, 100% of the tokenizer tests), with streamed and
  incremental parsing, `document.write`, a speculative preload scanner, and
  an XML parser for SVG and XHTML documents.
- DOM with events, ranges, selection, mutation observers, Shadow DOM,
  custom elements and contenteditable editing.
- XPath 1.0 (`document.evaluate`, `XPathEvaluator`, `XPathExpression`
  and `XPathResult`), with Chromium's result orders and errors (99.5% of
  the WPT domxpath subtests). Expressions run under work, size and
  nesting limits, so a hostile one fails instead of freezing the page.
- CSS: Selectors Level 4 (including `:has()`), cascade layers, nesting,
  `@scope`, custom properties and `@property`, container queries, colour
  spaces, math functions, CSS animations and transitions, the Web
  Animations API, and the CSSOM. Style invalidation is incremental.
- Layout: block, inline, floats, positioning, flexbox, grid with subgrid,
  tables, multi-column, vertical writing modes, bidirectional text, anchor
  positioning, sticky positioning, `line-clamp`, masks, `clip-path`,
  filters, `backdrop-filter`, and paged layout for printing. Layout is
  incremental, and painting reuses unchanged parts of the frame.
- JavaScript engine for modern ECMAScript: bytecode compiler and
  interpreter with inline caches, lazy compilation, a code cache, modules,
  import maps, `Intl`, and its own regular expression engine. It passes
  99.39% of test262. Every script runs under time and memory limits.
- WebAssembly 2.0 and the proposals Chrome turns on by default (SIMD and
  relaxed SIMD, threads, exception handling, tail calls, typed function
  references, GC, multi-memory and memory64), run by a bounds-checked
  interpreter with no executable memory, with the JavaScript API and
  streaming compilation.
- `SharedArrayBuffer` and Atomics on cross-origin isolated pages, as in
  Chrome.
- Software WebGL 1 and WebGL 2, with a GLSL ES compiler and a multi-threaded
  rasteriser. On Linux, sites you allow can use the GPU instead, through a
  sandboxed helper process (see Browser below).
- Canvas 2D, SVG (including SMIL animation and `foreignObject`), web fonts
  (WOFF, WOFF2, variable and colour fonts) and OpenType shaping for complex
  scripts (Arabic, Hebrew, Indic, Thai, Khmer, Myanmar, Hangul and others).
- Image decoders written for Ombrine: PNG/APNG, JPEG, GIF, WebP, AVIF, BMP
  and ICO.
- Web platform APIs: fetch, XMLHttpRequest, WebSocket, EventSource, Streams,
  compression streams, Web Crypto (including SHA-3, ML-KEM and ML-DSA),
  workers and service workers, MessageChannel and BroadcastChannel,
  IndexedDB, the Cache API, localStorage, `navigator.storage` with
  quotas, the Storage Access API, Web Locks, the Clipboard API,
  notifications, Intersection, Resize and Performance observers, the
  Fullscreen API, and Web Authentication (passkeys).
- Media: audio decoders (Opus, AAC and HE-AAC, Vorbis, MP3, FLAC, PCM);
  video decoders (VP8, VP9 and AV1, plus H.264 and HEVC through the
  system's hardware or OS codecs); MP4, WebM, Ogg and other containers;
  Media Source Extensions; text tracks; media controls; Web Audio with
  AudioWorklet; MediaRecorder; and WebCodecs.
- WebRTC for video calls: SDP negotiation, ICE, STUN, TURN and mDNS,
  DTLS-SRTP, data channels, congestion control, jitter buffers, echo
  cancellation and noise suppression, a ported Opus encoder, a real-time
  VP8 encoder, camera, microphone and screen capture on every platform,
  and hardware H.264 (VA-API and V4L2 on Linux, Media Foundation on
  Windows, VideoToolbox on macOS), and encoded transforms for end-to-end
  encrypted calls. It is on by default; turn it off in Settings › Site
  settings › Camera, microphone and WebRTC, or for one run with
  `-no-webrtc` (see [docs/calls.md](docs/calls.md)).
- Back/forward cache with Chromium's eligibility rules, sized to the
  device's memory, with Smaller and Off choices in Settings › Advanced ›
  Performance.
- Closing a tab or window, or quitting, unloads pages as Chrome does
  (`visibilitychange`, `pagehide`, then `unload`), so they can save their
  state or send a last beacon.
- Content Security Policy.

#### Browser

- Tabs with pinning, muting, groups, search, a memory saver, and vertical
  tabs; several windows; session restore after a restart or a crash.
- The interface in ten languages: English, French, Spanish, German,
  Italian, Brazilian Portuguese, Russian, Japanese, Korean and Simplified
  Chinese. It follows the system's language; choose another in Settings ›
  Appearance › Language of Ombrine, or for one run with `-ui-lang`. The
  languages after Spanish are machine translated (see
  [docs/getting-started.md](docs/getting-started.md#change-the-language)).
- Memory savings: elements share their computed styles, compiled
  JavaScript and layout boxes are compact, animated images decode their
  frames as they play, pictures far from view are dropped and decoded
  again when needed, and closed pages are freed completely.
- When memory runs short, Ombrine frees its caches, the pages kept for the
  Back button and what background tabs can work out again before it stops
  a tab.
- Background tabs, and tabs in a minimised window, stop drawing and slow
  down their timers as Chrome does. Tabs playing sound or in a call keep
  running (see
  [docs/browsing.md](docs/browsing.md#background-tabs-save-power)).
- One Ombrine per profile: starting it again opens your link in the
  running window, as Chrome does. If that window doesn't answer, a bar
  offers to try again or to continue in a temporary session. Headless,
  `-dump` and `-mcp` runs with `-profile` take the same lock. Ctrl+C or a
  stop signal saves the session and profile before exiting, and a profile
  file that can't be loaded is copied aside before anything is saved
  over it (see [docs/command-line.md](docs/command-line.md)).
- Autoplay setting, as in Firefox: Allow audio and video, Limit sound (Chrome's
  policy), Block audio, or Block audio and video (the default), globally and
  per site (Settings › Site settings › Autoplay, or the site information
  popup). A blocked video shows its play button; video calls keep playing on
  sites with camera or microphone permission; headless runs keep Chrome's
  policy (see [docs/privacy-security.md](docs/privacy-security.md#autoplay)).
- Hardware video per site: hardware and system codecs are used on a
  built-in list of big video and call sites and on the sites you allow
  (Settings › Site settings › Hardware video, or the site information
  popup); other sites use Ombrine's own VP8, VP9 and AV1 decoders, and a
  bar asks once when a video needs H.264 (see
  [docs/privacy-security.md](docs/privacy-security.md#hardware-video)).
- GPU 3D graphics per site, on Linux: WebGL can use the GPU, in a
  sandboxed helper process, for the sites you allow (Settings › Site
  settings › 3D graphics (GPU), or the site information popup). A bar
  offers it when a page's 3D graphics are too slow in software (see
  [docs/privacy-security.md](docs/privacy-security.md#3d-graphics-and-the-gpu)).
- Address bar suggestions from history, bookmarks and open tabs; a
  choice of search engine.
- Bookmarks with folders, a bookmarks bar, an editor, and HTML import and
  export; history pages; find in page.
- Downloads manager with pause, resume and dangerous-file warnings.
- Settings page (about:settings) with per-site settings, and a customisable
  toolbar.
- Light and dark themes for the browser and its internal pages, and a
  forced dark mode for pages.
- Smooth scrolling for the mouse wheel in Settings › Appearance (off by
  default so wheel notches jump immediately, applying live to open tabs
  and honouring the system's reduced-motion setting; see
  [docs/browsing.md](docs/browsing.md#scroll-pages)).
- Private windows (Ctrl+Shift+N), and an option to always open private
  windows (off by default).
- Containers: separate identities (such as Work or Banking), each with its
  own cookies, cache and site data.
- JavaScript controls: on by default, with "Blocked by default" and "First
  party only" choices in settings, a per-site toolbar button, and an
  infobar when scripts are blocked.
- Content blocker compatible with Adblock Plus and uBlock Origin filter
  lists, with an element picker and zapper, your own filters, a request
  log (about:blocked), and per-site styles.
- Scriptlet rules of uBlock Origin lists (`##+js(...)`, such as
  `set-constant` and `json-prune`) run natively in Go on pages where
  JavaScript is on: they remove in-player ads and anti-adblock walls.
  Filter lists cannot hand pages free-form code: scriptlets that put
  list-supplied values into page JavaScript or the DOM may only choose
  from Ombrine's fixed vocabulary (plus bounded JSON whose string leaves
  are in that vocabulary for trusted rules), free-form text and regex
  backreferences are refused, and executable targets stay blocked;
  skipped rules are counted in `about:blocked`. Known gap, to be closed
  in 0.1.1: storage keys and JSON keys from a list are not yet limited,
  and a page that evaluates or decodes such data could still be steered
  into running list-chosen code.
- The Strict and Balanced starting points also turn on uBlock filters and
  the new uBlock filters – Quick fixes list (from `ublockorigin.github.io`),
  which carry most of the rules against YouTube ads. A profile that already
  used uBlock filters gets Quick fixes once.
- Password manager and autofill, with an encrypted vault protected by the
  OS keyring or a primary password, Chrome-format CSV import and export,
  and passkeys.
- Profile backup and restore to one passphrase-encrypted file.
- Reader view; text mode in the terminal (`-text`) and text dumps
  (`-dump`).
- Built-in PDF viewer with a resizable thumbnails and outline sidebar
  (persisted per profile, with keyboard and touch support) and form
  filling; browser zoom (Ctrl+plus/minus/0, Ctrl+wheel, the menu, pinch)
  zooms the PDF pages while the viewer's toolbar and sidebar stay at
  100%, as in Chromium; printing with print preview, Save as PDF, and
  printing to CUPS, network (IPP Everywhere) and Windows printers; save
  page as a single file (MHTML) or as a complete web page.
- Spell checking with Hunspell-compatible dictionaries.
- Accessibility: an accessibility tree exposed through AT-SPI2 on Linux,
  UI Automation on Windows and NSAccessibility on macOS; caret browsing
  and forced colours.
- AI assistant side panel (off until you configure a provider), working
  with Anthropic, OpenAI, Gemini, Mistral, xAI, OpenRouter and local
  servers, with confirmation before sensitive actions, and translation of
  pages in place.
- Built-in MCP server (`-mcp`) so that AI agents can drive the browser.
- about:inspect, a page console, and "Copy as cURL" / "Copy as fetch" for
  requests.
- HTTP authentication (Basic and Digest), and trusted certificates for
  your own servers (in settings, or for one run with `-extra-ca`).
- about:version with build details. There is no built-in updater: the
  browser never contacts a release server, and new versions come from
  [GitHub Releases](https://github.com/ombrine/ombrine/releases) (see
  [docs/updates.md](docs/updates.md)).
- about:ombrine, a small easter egg.
- Headless mode for screenshots (`-headless -o out.png URL`).

#### Platforms

- Linux: X11 (with MIT-SHM presentation) and Wayland backends, both written
  from scratch in Go; PulseAudio and PipeWire audio; desktop
  notifications, the Secret Service keyring and file portals over D-Bus.
- Windows: a Win32 backend using only system calls (per-monitor DPI, IME,
  WASAPI audio, toast notifications, DPAPI).
- macOS: a Cocoa backend through purego (IME, AudioQueue, the Keychain,
  notifications), and `cmd/mkapp` to build a universal app bundle.
- Android (preview): an APK for Android 10 and later (64-bit phones and
  tablets, Chromebooks, x86_64 emulators) that you install yourself. It
  has a phone layout with a tab switcher, a find bar and the menu as a
  bottom sheet; the system keyboard; touch gestures, text selection and
  pickers for menus and dates; mobile pages with a Desktop site choice;
  and downloads saved to the Downloads folder; video and audio (H.264,
  VP9, AV1 and other formats through the phone's hardware decoders, in a
  separate process), with sound that keeps playing in the background and
  pauses for calls. Hardware video layers: a playing video is decoded
  straight to its own surface behind the page, so YouTube plays at a
  steady 30 frames per second on a Pixel 10a with almost no browser CPU
  per frame; a video that a page reads back (canvas, WebGL, WebCodecs),
  styles with effects a plain rectangle cannot show (rotation, opacity,
  filters, rounded corners), or that sits in a frame, stays on the
  software path. Private tabs and the microphone are not there yet
  (see
  [docs/getting-started.md](docs/getting-started.md#android)).
- WebAssembly (preview): the browser builds to WebAssembly and runs
  inside another browser (`cmd/wasmdemo`, `cmd/wsproxy`), with touch
  support (tap, drag scrolling with momentum, long-press context menu,
  pinch zoom and an on-screen keyboard for editable fields), Safari
  "Add to Home Screen" support, for developers (`cmd/wasmdemo/README.md`).
  Web archives and an iPhone/iPad guide will follow once the setup has
  pairing and HTTPS.
- Product name, logo and icons for every platform (`cmd/mkicons`).

#### Privacy

- New profiles start in the Strict setup: DNS over HTTPS in secure-only
  mode, phishing and malware lists, HTTPS-Only mode and blocked
  third-party cookies. Balanced and Chrome-like setups are offered on the
  welcome page (Chrome-like: no content blocker, third-party cookies
  allowed, no Global Privacy Control). Every setup turns on the phishing
  and malware lists.
- No network until you act: in the browser window, a new profile
  connects nowhere (no list or dictionary download, no DNS lookup) until
  you choose a starting point, press Start browsing or open a site
  yourself. Each starting point says on the welcome page what it
  downloads and from where. A spelling dictionary is downloaded only the
  first time a text field gets the focus, with a note naming the server.
- Third-party cookies are partitioned by top-level site in every setup,
  and so are the HTTP cache, connection pools and storage.
- Global Privacy Control is sent by default.
- Lookalike domain warnings, and an option to clear browsing data on exit.
- The user agent string is Chrome-compatible, with an ` Ombrine/x.y`
  token added.
- Browser identity, for sites that break: Ombrine can present itself as
  Chrome, Edge, Firefox or Safari on Windows, macOS, Linux, Android or
  iOS, or as curl or wget, for all sites (Settings › Site compatibility)
  or one site (site information button), or for one run (`-ua
  firefox-linux`). The user agent, navigator values, client hints and
  Accept headers change together; the engine does not.
- With the default identity, Chrome or Edge, HTTP/2 connections are set
  up the way Chrome sets them up: the same connection settings and
  window sizes, header order and request priorities. The Firefox,
  Safari, curl and wget identities keep the previous behaviour.
- On sites without hardware video, what a page can learn from codec
  support (`canPlayType`, Media Capabilities, WebCodecs, WebRTC) is the
  same on every computer, whatever its graphics hardware. Sites without
  the GPU permission see only the software WebGL renderer.

#### Developer tools and tests

- A differential test harness that compares layout, style, script results
  and pixels with Chromium (`cmd/oracle`, over 1,300 cases), with Firefox
  and WebKitGTK as second opinions.
- Runners for web-platform-tests (`cmd/wpt`), test262 (`cmd/test262`) and
  the WebGL conformance tests (`cmd/webglcts`); a print layout comparison
  with Chromium (`cmd/printoracle`); speed comparisons with Chromium on
  recorded sites and scenarios (`cmd/perfbench`); and WebRTC
  interoperability tests (`cmd/rtcinterop`).
- Memory benchmarks against Chromium (`cmd/membench`) and long scripted
  browsing sessions that track memory and responsiveness over hours
  (`cmd/soak`); see [docs/testing.md](docs/testing.md).
- Fuzz targets for every parser of untrusted input, with time and memory
  budgets checked on each input (`internal/fuzzcheck`).
- Reproducible builds (see [docs/releasing.md](docs/releasing.md)).
- `scripts/release.sh`, one release build script with selectable targets
  (Linux, Windows and macOS on amd64 and arm64, a universal macOS app,
  Android): it writes the archives, `BUILDINFO.txt` and `SHA256SUMS`, and
  signs the APK on the owner's machine in a separate `sign-apk` step.

### Changed

- Automatic downloads are off by default: a download a site starts
  without your click asks first (**Allow** or **Block**), with no free
  first download, and the answer is kept per site in **Settings › Site
  settings › Automatic downloads**. An option there restores Chrome's
  one download per tab without asking (see
  [docs/files-and-printing.md](docs/files-and-printing.md#downloads-that-need-a-decision)).
- Releases publish the archives with a plain `SHA256SUMS` checksum file,
  without a signature or a release signing key. `cmd/release-sign` is
  kept but releases don't use it (see
  [docs/updates.md](docs/updates.md#verify-the-download)).
- Smoother scrolling of pages with side margins or a sticky sidebar, such
  as Settings, on desktop and Android: the compositor no longer redraws
  frames it has already shown and scrolls a lone sticky sidebar itself.

- The per-site data list and the hardware video site lists moved out of
  Settings to pages of their own: **Cookies and site data** shows a
  summary with **See all site data** (search, sort by size, per-site
  delete, Delete all; long lists show 100 sites at a time), and
  **Hardware video** shows a summary with **Manage sites** (see
  [docs/privacy-security.md](docs/privacy-security.md#delete-one-sites-data)).
- Faster JavaScript on scripts that call through bound functions and
  `Function.prototype.call` (common in obfuscated and bundled code):
  these calls no longer allocate, and `call` on common built-ins such as
  `charCodeAt`, `push`, `pop` and `hasOwnProperty` goes straight to their
  fast paths (15% to 40% faster on such workloads).
- Release builds use profile-guided optimization: `go build` applies the
  committed CPU profile `cmd/browser/default.pgo` (JavaScript about 3%
  faster; see [docs/building.md](docs/building.md#profile-guided-optimization)).
- Memory budgets force at most one garbage collection every 5 seconds
  across the whole browser, so many tabs at their limits no longer stall
  it with back-to-back collections; an allocation that still doesn't fit
  is refused.

### Fixed

- Short sounds now end on real audio outputs (PulseAudio and PipeWire):
  a clip used to stop just before its end and never fire `ended`.
- Lines of text that fall back to a taller font (for example Chinese or
  Japanese characters) now get a line box tall enough for that font, as
  in Chromium, so centred labels sit where Chromium puts them.
- Cookie banners that wrap DOM methods and call a clean iframe's copy
  from the wrapper (Osano, on Flickr) no longer freeze the page in
  endless recursion: a method called across same-origin frames runs the
  other frame's original implementation, not the page's replacement.
- Pages with a very large JavaScript heap no longer spend a large share
  of the CPU measuring their memory use: the measurement takes at most
  about 5% of a core and backs off while its answer can't change, and a
  script that allocates without bound is still stopped.
- Discord: its whole theme applies (a limit on custom properties dropped
  part of it), content inside SVG `foreignObject` is placed and measured
  correctly, and its app loader starts.
- Site compatibility: `select` text clipping and arrow position, fixed
  table layouts growing past their percentage columns, the minimum size
  of `fit-content` flex items, `::-webkit-scrollbar` styles, and very
  long unbroken lines, which are now laid out in linear time.
- Calls: Jitsi no longer freezes the H.264 video Ombrine sends, setting
  up the video encoder or decoder is retried when it fails at first, and
  call statistics keep following a stream when the sender changes it.
- Fixes from daily use in text mode, image display, the PDF viewer and
  reader view.
- Quitting, closing a window and stopping Ombrine with a signal no
  longer wait for pages that hang: every tab closes in parallel under
  one shared 3-second deadline, slow `visibilitychange`, `pagehide` and
  `unload` handlers and busy frames are cut off, and a window asks its
  tabs whether they may close within 2 seconds in all instead of one
  after another. The session, cookies and site data are still saved
  before the profile is released.
- Headless mode: screenshots leave out the scrollbar, as Chrome's do;
  `-full` screenshots load the lazy images of the captured area first;
  `BROWSER_COLOR_SCHEME` (and an explicit theme in `-profile`) also
  applies to headless, `-dump` and `-mcp` runs; and `-dump` keeps link
  numbers inside bordered buttons.
- The browser's own pages share one header: Help, History, Bookmarks,
  Downloads and Settings, with the current page marked instead of its
  title repeated beside it, and text mode no longer starts on the
  current page's own link. about:history has a Clear browsing data
  button next to its search box.
- Pages that script a same-origin frame no longer stop settling their
  promises for good after a proxy trap reached back into the frame while
  a property was being defined on it (the page then waited forever, for
  example on a timer set through the frame's `setTimeout`).
- Keyboard navigation and accessibility: permission prompts and the
  downloads bubble are reachable with `F6` and operable by keyboard;
  tab-modal dialogs (`beforeunload`, caret browsing, JavaScript dialogs),
  the find bar and the bookmark editor support full `Tab` cycling with
  clear focus rings (and `F6` no longer traps inside the find bar);
  `about:bookmarks` reflows without horizontal scrolling at 200% zoom;
  and overlay infobars stay hidden over Print Preview and dialogs.
- Menus, popups and overlays: overflowing desktop menus clamp to the
  window height and scroll (including at 2× display scale); the site
  information popup widens to fit translated labels; `Ctrl+A`/`C`/`V`/`X`
  no longer closes the bookmark editor or password bubble; the bookmark
  editor's Remove button and root folder names work in every language;
  toolbar tooltips hide when an overlay opens; and `Ctrl+J` closes the
  downloads bubble.
- First run and settings: before first-run consent, `about:settings`
  shows filter and threat lists as not downloaded instead of queued (and
  **Update now** starts downloading); **Start browsing** focuses the
  address bar on `about:newtab`; primary and danger buttons in Settings
  dialogs keep their accent and red styles, toasts no longer block
  clicks beneath them, and the welcome tour's AI assistant icon and
  shortcut label match the toolbar.
- Text mode (`-text`): arrow keys move spatially between links and fields
  (`Left`/`Right` on the same row, `Up`/`Down` across rows with column
  memory; `Backspace` and `Alt+Left`/`Alt+Right` navigate history),
  `Space` paging no longer toggles scroll-focused checkboxes, search
  highlights stay cleared after `Esc` or navigation, same-document
  fragment jumps clear the loading indicator and move focus on screen,
  and checkbox and multi-select rendering is cleaner.

### Security

- No DRM, by design: Ombrine ships no closed content-decryption module
  (such as Widevine), so all the code that handles web content is open and
  memory-safe. DRM-protected streams (Netflix, Disney+, Prime Video,
  Spotify) don't play; see [docs/faq.md](docs/faq.md).
- Every input from the web is parsed by memory-safe Go code. There is no
  cgo. System libraries are called through purego only for macOS
  frameworks, Linux VA-API (hardware video) and, in the GPU helper, the
  system's OpenGL ES driver.
- Hardware and system video codecs (VA-API and V4L2 on Linux,
  VideoToolbox on macOS, Media Foundation on Windows) run in a separate,
  sandboxed media helper process, not in the browser: namespaces,
  Landlock and seccomp on Linux, a deny-by-default sandbox profile on
  macOS, an AppContainer in a job on Windows. On Windows, GPU video
  decoding is on by default in the helper. GPU drivers for WebGL run only
  in the sandboxed GPU helper, for the sites you allow (see
  [docs/security-model.md](docs/security-model.md#native-drivers-and-codecs)).
- Origin isolation for frames and storage, CORS, mixed-content blocking,
  HSTS with a preload list, sandboxed iframes, `frame-ancestors` and
  `X-Frame-Options`, Permissions-Policy, Subresource Integrity, Trusted
  Types, private network access checks at connection time, and blocked
  access to cloud metadata addresses.
- Every TLS connection (pages, WebSocket, the HTTPS proxy, DNS over HTTPS
  and over TLS, TURN over TLS) sends the same ClientHello, closer to
  Chrome's: its cipher suites and key-exchange groups, with an X25519 key
  share next to the post-quantum one. Private windows now look the same
  on the wire as normal ones, and still never resume a session. The four
  static-RSA cipher suites Chrome still offers are left out, so TLS 1.2
  connections always have forward secrecy.
- The built-in HSTS preload list is now Chromium's full list (about
  98,000 sites) plus Ombrine's own additions, compiled in and refreshed
  with each release.
- Certificate revocation from stapled OCSP responses: a connection whose
  server staples a valid "revoked" status fails with a certificate error,
  and certificates that require stapling (OCSP Must-Staple) fail without a
  valid response. The browser never contacts certificate authorities to
  check revocation.
- The address bar no longer shows the previous page's padlock while a
  navigation is pending, and error pages no longer rename history entries
  or fetch the blocked site's icon.
- `file:` pages get opaque per-file origins, and the profile and system
  folders are protected from them.
- Network, script, layout, image and media work is bounded per page, so a
  hostile page can't exhaust memory or freeze the browser.
- Canvas memory covers `ImageData` buffers and the temporary layers of
  canvas filters and shadows: over the page's canvas budget, creating an
  `ImageData` throws a `RangeError` and the filtered or shadowed drawing
  is skipped.
- Fixes for the findings of several external security reviews, each with
  a regression test (see [docs/security-status.md](docs/security-status.md)).
- WebAssembly: fixed constant-expression reference decoding, validator
  stack and fan-out bounds, interruptible reference and cast branches,
  cross-store GC isolation, AudioWorklet CSP and `SharedArrayBuffer`
  checks, and per-realm Wasm memory limits.
- Networking and DNS: fixed IPv6 literal host checks, multi-dot HSTS
  bypass, local loopback pinning for `*.localhost`, nested decompression
  ratio and buffer limits, HTTPS proxy `407` handling, redirect-chain
  credentials and Fetch Metadata, HTTP cache `304` revalidation, and
  per-identity connection pool separation.
- Content blocker: bounded filter-list regex expansion, per-request
  regex work, procedural cosmetic rules and per-document selectors;
  tightened `trusted-*` scriptlet gating and blocked private-network and
  cloud-metadata redirects during list downloads.
- Android: fixed `:media` session leaks on failed decoder opens,
  authenticated notification click intents with a per-process token,
  strictly validated incoming web URLs, refused package and executable
  file opens, sealed frame buffers against shrinking, and fixed
  touch-gesture and reply-descriptor races.
- Sandboxed helpers and platform backends: tightened Linux seccomp
  (`PR_SET_PDEATHSIG`, `prlimit64`, `sched_setaffinity`) and `-tags
  nogpu` codec and purego confinement, isolated GPU hang attribution and
  zeroed readback memory, fixed D-Bus portal file-descriptor parsing,
  XKB parser recursion, X11 and Wayland bounds, and desktop file-open
  safety rules.

### Known limitations

- Web pages run in a single process: they are isolated from each other by
  the engine, not by an operating-system sandbox. Only video codecs and
  GPU drivers run in sandboxed helper processes.
- There are no extensions and no sync.
- JavaScript is interpreted (bytecode, no JIT): pages that run a lot of
  script, such as large web apps and games, can be slower than in Chrome.
- Sites behind Cloudflare and similar bot checks can take much longer
  than in Chrome to get through the check, and on some sites Cloudflare's
  "Verify you are human" check doesn't complete. This is being worked on.
- WebGL renders in software by default; GPU rendering runs in a
  sandboxed helper only for sites you allow (Settings › Site settings ›
  3D graphics).
- WebAssembly is interpreted (no JIT): SIMD and exception handling
  work, but heavy Wasm apps are much slower than in Chrome.
- On Linux without VA-API (or a V4L2 codec) there is no H.264, so some
  video calls (Teams, Webex) have no video. See
  [docs/calls.md](docs/calls.md) and `rtc/LIMITATIONS.md`.
- The static Linux build (`-tags "novaapi nogpu"`) has no hardware video
  and no GPU WebGL.
- Calls are new. Only Jitsi Meet and BigBlueButton were tested in real
  calls; Whereby, Google Meet, Teams, Webex, Zoom and Discord are not
  verified yet. End-to-end encrypted calls (Discord, and Jitsi with
  encryption on) use much more processor time than in Chrome.
- On Linux, hardware video and GPU 3D graphics need unprivileged user
  namespaces. Where the system disables them, both stay off unless you
  allow a reduced sandbox in Settings.
- On Windows, GPU video decoding in the media helper has not been tested
  on real graphics cards yet. If a hardware decoder fails to open, the
  system's software decoder takes over.
- Desktop release binaries are not code-signed or notarized: Windows
  SmartScreen and macOS Gatekeeper warn the first time you open them (see
  [docs/getting-started.md](docs/getting-started.md#install-ombrine)).
- The release's `SHA256SUMS` file is not signed: it catches a damaged or
  altered download, not a compromised release page. Ombrine doesn't tell
  you about new versions; watch the GitHub releases.
- Android is a preview: a sideloaded APK, no app store and no automatic
  updates.

[0.1.1]: https://github.com/ombrine/ombrine/releases
[0.1.0]: https://github.com/ombrine/ombrine/releases
