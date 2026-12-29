# F-Droid listing metadata

The upstream app listing uses the Fastlane directory structure supported
by F-Droid, under `fastlane/metadata/android/`. Fastlane itself is not a
build dependency. The fallback language is `en-US`; French text is in
`fr-FR`.

Each locale contains:

- `title.txt`: the app name, at most 50 characters.
- `short_description.txt`: a summary, at most 80 characters.
- `full_description.txt`: the app description, at most 4,000 characters.
- `changelogs/<versionCode>.txt`: release notes, at most 500 characters.

The English locale also supplies the shared artwork in `images/`:

- `icon.png`: the existing 512 px app icon, copied unchanged from
  `internal/brand/assets/icon-512.png`.
- `phoneScreenshots/`: unedited captures of the Android app. F-Droid
  falls back to these when a locale has no localized screenshots.

The icon and screenshots are covered by the repository's Apache-2.0
license. Screenshots show Ombrine's own website and browser controls;
do not include browsing history, personal accounts or private tabs.

The initial screenshots are full-resolution 1080 x 2424 captures from a
Pixel 10a running the `1c89c4d3` Android development build:

1. Browsing `https://ombrine.org/`.
2. The site's permission and content-blocking controls.
3. Reader view with its appearance controls.

## Updating the listing

Update both descriptions when user-visible features change. Keep the
Android preview limitations accurate; desktop-only features should not
be advertised as Android features.

Release-note filenames must match the APK's actual `VERSION_CODE`, not
its version name or a local test build number. The release convention
in [Releasing](releasing.md) is `MAJOR*10000 + MINOR*100 + PATCH`, so
version 0.5.0 uses `changelogs/500.txt`. Its notes summarize the 0.5.0
entry in `CHANGELOG.md`; unreleased changes belong to the next release.
If the packaging recipe chooses a different code, use that code instead.

For new screenshots, use a build matching the intended listing on an
Android phone, open Ombrine's public website, and capture the screen with `adb exec-out
screencap -p`. Keep full-resolution PNGs in display order. Check each
capture before committing it and close the temporary tabs afterward.
Copy a revised app icon from the brand assets rather than redrawing it.

F-Droid reads upstream metadata from the release revision it builds.
These files must therefore be included in the release tag selected for
the initial packaging recipe; adding them to `main` does not update an
older tag. Do not move an existing published tag to add metadata.

This directory supplies the store listing. Inclusion still needs an
F-Droid build recipe for `org.ombrine.browser` in `fdroiddata`.

References:

- [Descriptions, graphics and screenshots](https://f-droid.org/docs/All_About_Descriptions_Graphics_and_Screenshots/)
- [Submission guide](https://f-droid.org/docs/Submitting_to_F-Droid_Quick_Start_Guide/)
