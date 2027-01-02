# Terminal in the browser (experiment)

Ombrine can open a terminal in a browser tab. It runs your real shell on a
pseudo-terminal, so you can start the text-mode browser inside the
graphical browser and other programs such as `top`:

```sh
ombrine -text https://example.org/   # browse while you browse
top
```

## Opening it

- In the **☰ menu**, choose **New terminal** (Ctrl+Alt+T; ⌥⌘T on macOS),
  or right-click the **+** button (new tab) and choose **New terminal**.
- Or type `about:terminal` in the address bar.
- On phones and narrow layouts, **New terminal** is in the tab menu.

The terminal is a normal tab: switch tabs with the tab strip or
Ctrl+Tab, close it with the tab close button or Ctrl+Shift+W, and click
a tab or use Alt+D (⌘L on macOS) to focus the address bar. Typing a URL
there and pressing Enter replaces the terminal with that page.

## Keys and mouse

Terminal keystrokes go to the program in the terminal, including Ctrl+C,
Ctrl+D, Ctrl+L and most control keys. A few browser shortcuts are kept:

| Keys | Action |
|---|---|
| Ctrl+Tab, Ctrl+Shift+Tab | switch browser tabs |
| Ctrl+Shift+T | reopen the last closed tab |
| Ctrl+Shift+W | close the terminal tab |
| Ctrl+Shift+Q | quit Ombrine |
| F11 | fullscreen |
| F12 | developer tools |
| Alt+D (⌘L on macOS) | focus the address bar |
| F6 | cycle browser panes |

Clipboard:

- **Paste:** Ctrl+Shift+V (⌘V on macOS), Shift+Insert, or middle click
  when the program has not enabled mouse reporting.
  Paste strips terminal control characters. When the program has not
  enabled bracketed paste, line breaks and tabs become spaces.
- **Copy:** drag with the left mouse button to select text, then
  Ctrl+Shift+C (⌘C on macOS). Holding Shift while dragging selects text
  even when a program (like the text-mode browser) has enabled mouse
  reporting.
- The mouse wheel scrolls the terminal's scrollback; in full-screen
  programs (such as the text-mode browser) it goes to the program.

The title set by the program (OSC 0/2) becomes the tab title.
Ctrl+wheel zooms the terminal font.

## Limits of the experiment

This feature deliberately relaxes Ombrine's usual no-subprocess rule for
this experiment: `terminal/` starts one shell per terminal tab (on Linux
and macOS over a pseudo-terminal, on Windows over the console
infrastructure, ConPTY, which Windows 10 version 1809 and later provide;
other systems report an error in the tab). It is only reachable
from browser UI (`about:terminal`, the menus), never from web content.
Terminal input and output are still bounded; escape-sequence parsing,
scrollback rows/cells and string lengths are capped, and OSC 52 clipboard
requests from programs are ignored.
