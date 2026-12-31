# Local apps

Replaced by [widgets.md](widgets.md). The local apps design (proposed
2026-12-29, commit 1a29c4840) was simplified the same day into small
sandboxed widgets and games, named "Apps and games" in the UI since
2026-12-30 (`about:apps`, `app://<id>/`).

What carried over: every app is its own origin with its own storage; an
offline app never uses the network; an online app reaches only the
servers the user approved; the built-in assistant can make and fix apps;
a reviewed library (the Ombrine Library at apps.ombrine.org). What was
dropped: general web apps with arbitrary network access, and a store.

See the [desktop implementation](widgets.md#desktop-implementation)
for current support and limitations: App Library, signed packages and
catalogs, AI-built previews, live tiles and sandboxed app tabs. More
starter apps remain planned.
