# Other independent browsers

When two engines disagree about how to lay out a page, the difference
can expose a browser bug, an assumption in the page or a gap in a
standard. Different implementations also give us ideas. For example,
studying Servo, Ladybird and NetSurf helped us plan how to
[share styles](roadmap.md) between similar elements so Ombrine can
avoid repeating work on long lists.

These browsers and embeddable engines render pages independently of
Blink, WebKit and Gecko. Some share components such as a JavaScript
engine. For browsers with several backends, only the independent
build is covered.

## Activity on 2027-01-01

Dates show the latest public activity we could verify in each project's
own sources. For GitHub we use the default branch and the release marked
latest. A recent commit shows development activity even between releases.
“Not stated” means the sources we checked did not give an answer.
It says nothing about whether work has stopped.
Ombrine's own row is kept current with each release.

| Project | Website | Main languages | Page JavaScript | Last commit | Release and date |
|---|---|---|---|---|---|
| Arachne | [www.glennmcc.org](https://www.glennmcc.org/) | C | No | 2026-12-11 | 1.99 · 2021-12-23 |
| Assemblium | [github.com/abedelez/assemblium](https://github.com/abedelez/assemblium) | Assembly | Own | 2026-12-28 | 0.10.1 · 2026-12-28 |
| Aura | [github.com/matjam/aura](https://github.com/matjam/aura) | C | QuickJS-ng | 2026-11-23 | 0.10.0 · 2026-11-23 |
| Blitz | [github.com/DioxusLabs/blitz](https://github.com/DioxusLabs/blitz) | Rust | Not stated | 2027-01-01 | Not stated |
| Chawan | [chawan.net](https://chawan.net/) | Nim | QuickJS | 2026-12-30 | 0.5.5 · 2026-12-21 |
| Dillo | [dillo-browser.org](https://dillo-browser.org/) | C, C++ | No | 2026-12-21 | 3.3.0 · 2026-04-26 |
| eBrowser | [github.com/embeddedos-org/eBrowser](https://github.com/embeddedos-org/eBrowser) | C11 | Stub | 2027-01-01 | 1.9.0 · 2026-05-31 |
| ELinks | [github.com/rkd77/elinks](https://github.com/rkd77/elinks) | C, C++ | Optional | 2026-12-23 | 0.20.1.1 · 2026-12-13 |
| Flow | [www.ekioh.com/flow-browser](https://www.ekioh.com/flow-browser/) | Not stated | SpiderMonkey | Not stated | Not stated |
| Freedom | [github.com/grisuno/FreeDom](https://github.com/grisuno/FreeDom) | C11 | QuickJS-ng | 2026-12-27 | 0.0.86 · 2026-12-24 |
| Gosub | [github.com/gosub-io/gosub-engine](https://github.com/gosub-io/gosub-engine) | Rust | No | 2027-01-01 | Not stated |
| Hemoglobin | [hemoglobin.io](https://hemoglobin.io/) | Blood | Own | 2027-01-01 | 0.9.1 · 2027-01-01 |
| Ladybird | [ladybird.org](https://ladybird.org/) | C++, Rust | LibJS | 2027-01-01 | 2026.53.1 · 2026-12-31 |
| Links | [links.twibright.com](https://links.twibright.com/) | C | No | Not stated | 2.30 · 2024-07-28 (archive) |
| Lynx | [lynx.invisible-island.net](https://lynx.invisible-island.net/) | C | Not stated | Not stated | 2.9.3 · 2026-05-26 |
| MicroWeb | [github.com/jhhoward/MicroWeb](https://github.com/jhhoward/MicroWeb) | C++ | No | 2026-06-30 | 2.1 · 2026-03-12 |
| NetSurf | [www.netsurf-browser.org](https://www.netsurf-browser.org/) | C | Duktape | 2027-01-01 | 3.13 · 2026-12-28 |
| Nordstjernen | [nordstjernen.org](https://nordstjernen.org/) | C, Rust | QuickJS | 2027-01-01 | 1.0.62 · 2027-01-01 |
| Ombrine | [ombrine.org](https://ombrine.org/) | Go | Own interpreter | 2027-01-01 | 1.0.0 · 2027-01-01 |
| Sciter | [sciter.com](https://sciter.com/) | C, C++ | QuickJS | 2026-12-31 | 6.0.5.10 · 2026-12-31 |
| Servo | [servo.org](https://servo.org/) | Rust | SpiderMonkey | 2027-01-01 | 0.9.0 · 2026-12-11 |
| Snowlark | [snowlark.org](https://snowlark.org/) | Rust | V8 | 2026-12-13 | Preview · 2026-12-12 |
| Soie | [soie.slitaz.org](https://soie.slitaz.org/) | C99 | QuickJS | 2026-12-24 | 0.2.2 · 2026-12-24 |
| Starling | [starlingbrowser.com](https://starlingbrowser.com/) | C# | Own | 2026-12-31 | 0.10.0 · 2026-12-15 |
| Tilefinch | [github.com/stjanovitz/tilefinch](https://github.com/stjanovitz/tilefinch) | C, C++ | QuickJS | 2026-12-30 | 0.1.70 · 2026-12-30 |
| tinybrowser | [tinybrowser.ericc.ch](https://tinybrowser.ericc.ch/) | Rust | QuickJS-ng | 2026-12-31 | 0.0.31 · 2026-12-29 |
| Toile (Soie) | [lab.slitaz.org/toile](https://lab.slitaz.org/toile/) | C99 | QuickJS | 2026-12-24 | 1.6 · 2026-12-20 |
| Untitled Browser | [github.com/lucid-softworks/browser](https://github.com/lucid-softworks/browser) | Rust | Lumen | 2027-01-01 | 0.1.11 · 2027-01-01 |
| Wisp | [github.com/mcirsta/wisp](https://github.com/mcirsta/wisp) | C, C++ | Stub | 2026-11-12 | 0.1 · 2026-02-05 |
| w3m (Debian fork) | [github.com/tats/w3m](https://github.com/tats/w3m) | C | Not stated | 2023-07-18 | Not stated |

Web Platform Tests (WPT) numbers below come from the projects.
One file can contain many subtests. A reference test compares rendered
pages. Projects run different selections and handle skipped tests
differently, so percentages across projects are not directly comparable.
Where no result is given, a WPT or Acid score was not stated in the
sources checked.

## Arachne

[Arachne](https://www.glennmcc.org/) is a GPLv2 graphical browser and
Internet suite for DOS, with later SDL2 and svgalib builds for Linux.
Its own renderer displays HTML pages and images, and the project
offers both 8086 and 386 DOS builds. Version 1.99 dates to December
2021, while a community source repository received commits in
December 2026. It has no JavaScript engine and its maintainer has
noted the lack of HTTPS support.

## Assemblium

[Assemblium](https://github.com/abedelez/assemblium) is an
MIT-licensed browser and headless automation engine written in pure
x86-64 NASM assembly. It builds for Linux, Windows and macOS with its
own HTML and CSS layout, an ES2022 JavaScript engine and a
WebAssembly runtime with JIT compilation. The project reports Acid1
and Acid2 support and exposes headless screenshots, MCP tools and a
Chrome DevTools Protocol interface. Version 0.10.1 was released in
December 2026.

## Aura

[Aura](https://github.com/matjam/aura) targets PowerPC Macs running
Mac OS 9 and also has Linux and macOS test builds. Its portable C engine
parses HTML and CSS, lays out and paints pages, and uses QuickJS-ng for
scripts. The project is in development under the MIT license.

## Blitz

[Blitz](https://github.com/DioxusLabs/blitz) is a beta Rust rendering
engine used by Dioxus Native, with browser builds for Windows, macOS,
Linux and Android. It combines Stylo for CSS with Taffy for layout,
including [flexbox and grid](https://blitz.is/status/css).
The project describes browsing sites that work without scripts.
Its [December 22 WPT run](https://blitz.is/wpt) passed 124,428 of
229,720 CSS subtests in the dashboard's shared test set.
Blitz offers a choice of MIT or Apache-2.0.

## Chawan

[Chawan](https://chawan.net/) is a TUI web browser and pager for
Unix-like systems written from scratch in Nim under the Unlicense.
Its own engine parses HTML5, applies CSS including flow, table and
flex layout, and renders to a terminal canvas; CSS grid is not yet
implemented. Page scripts run in QuickJS when enabled, and inline
images use Sixel or the Kitty protocol. It runs document and network
work in separate processes with syscall sandboxing on Linux, FreeBSD
and OpenBSD. Version 0.5.5 was released in December 2026.

## Dillo

[Dillo](https://dillo-browser.org/) is a graphical browser with its own
C and C++ renderer for Linux, BSD, macOS and Windows via Cygwin, among
other platforms. Its [manual](https://dillo-browser.org/user_help.html)
describes partial HTML 4.01 and CSS 2.1 support, some HTML5 and CSS3
features and no JavaScript. Development continued after the April
release under GPLv3.

## eBrowser

[eBrowser](https://github.com/embeddedos-org/eBrowser) is an
MIT-licensed C11 browser for embedded devices and desktops. It has its
own HTML, CSS, DOM and layout engine with block, inline and flex
layout, draws its interface with LVGL and uses mbedTLS for TLS. It
builds for SDL2, the EmbeddedOS platform and WebAssembly. The project
describes it as experimental, with a stub JavaScript engine, and says
new feature work is on hold while the EmbeddedOS platform matures.
Version 1.9.0 was released in May 2026.

## ELinks

[ELinks](https://github.com/rkd77/elinks) is a text browser for
Unix systems written in C and C++. Its renderer handles frames and
tables, and build options include CSS and JavaScript via QuickJS,
MuJS or SpiderMonkey. The GPLv2 project released an update in December.

## Flow

[Ekioh's Flow](https://www.ekioh.com/flow-browser/) is an embedded HTML
browser with multithreaded layout and SpiderMonkey for JavaScript.
It supports flexbox, CSS variables and transforms, with SDKs for Linux,
Android, iOS, macOS and Windows. Implementation language, license and
maintenance dates are not stated on the product page.

## Freedom

[Freedom](https://github.com/grisuno/FreeDom) is a C11 browser with
a Wayland interface. Its own engine handles flexbox, grid and nested CSS
rules, with author styles and QuickJS-ng scripts enabled per site.
The project released an update in December and uses a custom license
called AGPL-NOAI-1.0.

## Gosub

[Gosub](https://github.com/gosub-io/gosub-engine) is an experimental
MIT-licensed Rust engine with HTML5 and CSS3 parsers and Taffy layout.
It supports process isolation on Linux. V8 bindings exist, but pages
do not run JavaScript. A separate QuickJS binding drives its
[WPT checks](https://github.com/gosub-io/gosub-engine/blob/main/docs/wpt.md),
which report 2,348 of 50,310 subtests passing in DOM events and HTML DOM.

## Hemoglobin

[Hemoglobin](https://hemoglobin.io/) is a GPL-3.0 browser written in
[Blood](https://blood-lang.org) for Linux, macOS and Windows. Its own
engines cover HTML, CSS, layout, fonts, painting, JavaScript,
WebAssembly, media decoding and networking. It can share an open tab
with an AI agent through MCP, with per-tab permission prompts. The
project cautions that it is young and has not been security-audited.
Version 0.9.1 was released on January 1, 2027.

## Ladybird

[Ladybird](https://ladybird.org/) is in alpha on Linux and macOS.
Its BSD-2-Clause codebase uses C++ and Rust, with LibWeb for rendering
and LibJS for JavaScript. It supports CSS animations and scroll snapping.
Its [November report](https://ladybird.org/newsletter/2026-11-30/)
records a gain of 20,088 WPT subtests that month.

## Links

[Links](https://links.twibright.com/features.php) is a GPL browser in C
with text and graphical modes on Unix, OS/2 and Windows via Cygwin.
Its renderer supports HTML 4.0 without CSS, and the project removed
JavaScript support. The [download directory](https://links.twibright.com/download/)
dates the current 2.30 archive to July 2024.

## Lynx

[Lynx](https://lynx.invisible-island.net/) renders HTML as text on
character displays, including Unix, VMS and Windows terminals.
The browser is written in C and distributed under GPLv2.
CSS and page scripting support are not stated in the project overview.
The [development page](https://lynx.invisible-island.net/current/index.html)
lists work towards 2.9.4.

## MicroWeb

[MicroWeb](https://github.com/jhhoward/MicroWeb) is a 16-bit C++ DOS
browser designed to run on machines as early as the 8088. Its renderer
displays GIF images and uses PNG and JPEG dimensions for layout.
It omits CSS and JavaScript and can truncate pages to fit memory.
The GPLv2 project released 2.1 in March and had further changes in June.

## NetSurf

[NetSurf](https://www.netsurf-browser.org/) is a GPLv2 browser in C
for RISC OS, Linux and other systems. It has its own layout engine,
Hubbub for HTML parsing, LibCSS for styles and Duktape for JavaScript.
It lists HTML 4.01 and CSS 2.1 support, with flex layout improvements
in 3.11. The project moved to GitHub in December and released 3.13 on
28 December 2026.

## Nordstjernen

[Nordstjernen](https://nordstjernen.org/) is a C browser for Windows,
macOS and Linux, with Rust HTML5 and URL parsers, its own CSS layout
and a QuickJS interpreter. The [specifications](https://nordstjernen.org/specs.html)
report 91.5% of HTML, DOM and URL subtests and 73.2% of CSS subtests
passing in October. A later, broader WPT run reported 49.4% across
73,879 tests. The [1.0.62 release](https://github.com/nordstjernen-web/nordstjernen-sol-browser/releases/tag/1.0.62)
continues a project offered under GPL-3.0-or-later or NSL-1.0.

## Ombrine

Ombrine uses its own Go engines for HTML5 parsing, CSS layout
(including flexbox and grid) and interpreted JavaScript.
It runs on Linux, Windows and macOS, with Android and iOS previews.
A full WPT run before the 0.3.0 release passed 97.6% of about
1.5 million subtests ([WPT measurements](../testdata/wpt/README.md)),
and since 0.4.0 Ombrine passes all 100 numbered Acid3 tests.
The Apache-2.0 project releases [1.0.0](../CHANGELOG.md) on January 1, 2027.

## Sciter

[Sciter](https://sciter.com/) is an embeddable HTML, CSS and
JavaScript engine for desktop application interfaces rather than a
general web browser. Its own renderer implements CSS 2.1 and selected
CSS3 modules, and Sciter.JS runs scripts with QuickJS. It supports
Windows, Linux and macOS, including X11 and Wayland, and the SDK
source is under BSD-3-Clause. Version 6.0.5.10 was released in
December 2026.

## Servo

[Servo](https://servo.org/) is an embeddable Rust engine developed for
Linux, Windows, macOS, Android and OpenHarmony under MPL-2.0.
It uses SpiderMonkey for JavaScript. The
[December release](https://servo.org/blog/2026/12/11/servo-0.9.0-release/)
added HTML popovers and CSS text underline offsets.
Its [WPT dashboard](https://servo.org/wpt/) distinguishes a score
that weights each file equally from one that weights each subtest equally.

## Snowlark

[Snowlark](https://snowlark.org/) is an MPL-2.0 browser written in Rust,
in early preview for Windows 10 and 11 and Linux on Wayland.
Its [rendering engine](https://github.com/snowlark-browser/snowlark)
implements the DOM, block and inline layout and painting. It uses Stylo
for CSS, Taffy for flex and grid layout and V8 for JavaScript.
In its 4 December 2026 WPT run, the project reports passing 972,276 of
1,083,993 testharness subtests (89.7%) and 20,974 of 28,527 reference
tests (73.5%).

## Soie

[Soie](https://soie.slitaz.org/) is a BSD-2-Clause C99 engine for SliTaz
Linux with X11 and Wayland browsers. It parses HTML, implements the CSS
cascade and runs scripts with QuickJS. It reports passing 66 of 100
flexbox and 53 of 100 grid WPT reference tests in a fixed sample.
The [0.2.2 release](https://hg.slitaz.org/soie/rev/4d021932d97c)
includes work on styling speed.

## Starling

[Starling](https://starlingbrowser.com/) is an experimental
Apache-2.0 web engine for .NET written in C#. It parses HTML and CSS,
lays out and paints pages, and runs page scripts in its own JavaScript
engine, Starling.Js. It can be embedded in desktop, mobile and
WebAssembly hosts, with samples for MAUI, Uno, Avalonia and Blazor, or
run from the command line. Version 0.10.0 was released in December
2026.

## Tilefinch

[Tilefinch](https://github.com/stjanovitz/tilefinch) is an
experimental web browser for the Sony PSP built on libtilefinch, a
custom browser engine for constrained devices. It is written mainly in
C and C++, runs page scripts with QuickJS, and supports WebAssembly,
WebSockets, Canvas 2D and a subset of WebGL 1. On the PSP it also
plays compatible video through a native player. The engine is under
the Tilefinch Community License 1.0 and the frontend under MIT.
Version 0.1.70 was released in December 2026.

## tinybrowser

[tinybrowser](https://tinybrowser.ericc.ch/) is an experimental,
MIT-licensed Rust browser for embedding and automation. Its engine
runs natively on macOS, Linux and Windows and can also render pages
in WebAssembly. It uses QuickJS-ng without a JIT and handles CSS
transforms. Its [December 26 WPT report](https://tinybrowser.ericc.ch/wpt/)
shows 72.7% of reported subtests passing, including 91% in the Acid3
group.

## Toile

[Toile](https://lab.slitaz.org/toile/) is a C99 and GTK 3 browser
released under GPLv3. On SliTaz Linux it uses Soie for HTML, CSS and
QuickJS scripting, so the Soie results above describe the underlying
engine. Version 1.6 shipped in December. The separate WebKitGTK build
is outside this comparison.

## Untitled Browser

[Untitled Browser](https://github.com/lucid-softworks/browser) is an
MIT-licensed browser written in Rust for Windows, Linux and macOS.
Its own engine parses HTML and CSS, lays out and paints pages; the
Lumen engine runs page JavaScript and Rune draws the desktop
controls. Default builds render WebGL 1 on the CPU. The project says
web-platform support is still incomplete. Version 0.1.11 was released
on January 1, 2027.

## Wisp

[Wisp](https://github.com/mcirsta/wisp) develops the NetSurf engine
in C and C++, with tested frontends for Linux and Windows.
Its CSS font handling uses family, weight and style to select web fonts.
The project describes its QuickJS integration as a stub.
Work on this GPLv2 fork continued into November.

## w3m

[Debian's w3m](https://github.com/tats/w3m) is a pager and text browser
written in C for Linux and other Unix systems. Its HTML renderer lets
readers follow links and view images. CSS and page scripting support
are not stated in the overview. The license permits redistribution
with the copyright notice, and the dates above cover only this fork.
