# The ombrine.org website

The project's website is a small static site: plain HTML and one style
sheet, with no JavaScript, no cookies, no analytics and no requests to
other sites. `cmd/mksite` builds it from this directory and from the
user manual in `docs/`.

## Build it

```sh
go run ./cmd/mksite -o _site
```

This writes the site to `_site/` (gitignored), then checks it and exits
with status 1 if a check fails. Existing files in the output directory
are overwritten, and files that are no longer generated are left alone,
so use a fresh directory when you remove a page. To look at it, open
`_site/index.html` or serve the directory with any static file server.

`go test ./cmd/mksite` builds the real site and runs the checks, plus
unit and fuzz tests for the Markdown renderer
(`go test -fuzz=FuzzMarkdown ./cmd/mksite`).

## What comes from where

| Output | Source |
|---|---|
| `index.html`, `features.html`, `download.html`, `privacy.html`, `licence.html`, `404.html` | `website/pages/*.html` (Go `html/template`) |
| `docs/*.html` | `docs/README.md` and the user chapters listed in `manual` in `cmd/mksite/site.go` |
| `changelog.html` | `CHANGELOG.md` |
| `security.html` | `.github/SECURITY.md`, with the intro in `website/pages/security.html` |
| the third-party list on `licence.html` | the "Summary" section of `THIRD_PARTY_NOTICES.md` |
| `docs/images/*.png` | copied from `docs/images/`, only the images a page uses |
| `style.css`, logos, favicons, `CNAME` | `website/static/` (logos and icons copied from `internal/brand/assets`) |
| `altstore.json`, `altstore-*.png` | `website/static/` (the AltStore Classic/SideStore source, icon and iOS screenshots) |

Every page uses `website/templates/base.html`. The manual pages use
`website/templates/doc.html`.

Developer and internal documents (building, testing, internals,
architecture, the security model and status, releasing) aren't rendered:
links to them go to the files on GitHub. `docs/js-native-surface-review.md`
is left out. Links to other sites are real links when they use https;
an `http:` address is written as text followed by the address (see
`externalAllowed`). Pages send no referrer. `docs/other-browsers.md`
has no "On this page" box (`noTOC`).

To add a chapter to the manual, add its name to `manual` in
`cmd/mksite/site.go`.

## Release facts for 1.0

The pages describe 1.0.0, dated January 1, 2027. The signed release
manifest and AltStore entries describe published artifacts. Update them
only from the final release files: do not relabel old hashes, sizes,
signatures or IPA metadata. The terminal installers select the manifest's
latest version, which can lag the page text until publication.

The shell installer builds from source in Termux. Its development key
cannot update an official APK in place. The PowerShell installer uses
the x64 setup or the arm64 ZIP. Both desktop installers compare size and
SHA-256 with the website's release list; they do not verify its detached
signature themselves. The browser's download verifier does.

## Settings

### AltStore Classic and SideStore

`website/static/altstore.json` is served at
`https://ombrine.org/altstore.json`. It points to versioned IPA assets in
GitHub Releases, not to a mutable `latest` download. The initial entry is
0.5.0 (build 500), checked against the published IPA and `SHA256SUMS`.
It declares the IPA's `get-task-allow` entitlement and location usage
description so the installer can show its permissions before signing.

After publishing an iOS release, download its IPA and `SHA256SUMS` into
the same directory and update the source from those exact files:

```sh
python3 ios/update-altstore.py /path/to/ombrine-VERSION-ios-unsigned.ipa \
  --date RELEASE_PUBLICATION_TIMESTAMP --notes /path/to/release-notes.txt
```

Use an ISO 8601 date, for example `2026-12-28T05:17:30Z`. The helper checks
the checksum, reads the bundle identifier, version, build, minimum OS,
entitlements and privacy strings, then puts the release first while
retaining older entries. It supports the current single-app arm64 IPA;
extensions or nested bundles require updating the reader first.
`--check` verifies an existing entry without writing, and `--output FILE`
creates a review copy instead of changing the source. Commit and push
the updated source to publish it through the normal website workflow.

The `altstore-*.png` assets are covered by the repository's Apache-2.0
license. The icon is copied unchanged from `internal/brand/assets`.
Screenshots are unedited Xcode Simulator captures of tag `v0.5.0`:
iPhone 17 Pro (1206 x 2622), browsing and the welcome page; iPad Pro
11-inch (1668 x 2420), browsing. The webpage is Ombrine's own homepage.
Update screenshots when the released interface changes, and keep their
dimensions in the JSON in step with the PNGs. Do not use Android captures
or include personal browsing data.

Check changes with `python3 -m unittest discover -s ios -p test_altstore.py`
and `go test ./cmd/mksite`. The latter also checks that the published
source's icon and screenshots exist with the declared dimensions.
This source is for self-signing with AltStore Classic and SideStore;
it does not distribute notarized AltStore PAL packages.

### Website configuration

- **GitHub branch.** Links to files in the repository (developer docs,
  "View the source" links) point to the branch in `repoBranch` in
  `cmd/mksite/site.go` (default `main`). Change it there, or pass
  `-branch NAME` for one build. Templates use `{{.Blob}}` for the
  prefix, never a hard-coded branch.
- **Android certificate.** `download.html` shows the SHA-256 fingerprint
  of the APK signing certificate from
  `website/release/android-cert-sha256.txt` (one line, as
  `apksigner verify --print-certs` prints it). Without that file, the page
  says the fingerprint isn't published yet.

## Rules

- No JavaScript, no inline styles and no event handlers. Every page
  carries the Content Security Policy
  `default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'`.
- No external requests: system fonts only, every image and style from
  the site itself. Links may go to other sites over https, nothing a
  page loads.
- At most 60 KB of HTML and CSS per page, images excluded.
- Every claim must come from `README.md`, `docs/`, `CHANGELOG.md` or the
  code.
- Accessibility: landmarks, a skip link, alt text, visible focus, and
  color contrast of at least 4.5:1 in both themes (`TestContrast`).

The checker (`checkSite` in `cmd/mksite/check.go`) enforces the
structural rules: links, images and fragments resolve, no forbidden tags,
handlers or inline styles, the policy is present, and pages stay within
the size budget.

## Deployment

`.github/workflows/pages.yml` tests the generator, builds the site and
deploys it to GitHub Pages on every push to `main` that touches the site
or the docs. It uses only the official `actions/*` actions. The custom
domain is set by `website/static/CNAME` (`ombrine.org`) and in the
repository's Pages settings.
