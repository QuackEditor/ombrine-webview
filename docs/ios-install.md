# Installing Ombrine on iPhone and iPad

Ombrine for iPhone and iPad (iOS and iPadOS 15.0 or later) is not on the
App Store. With each release, the project publishes an **`.ipa` file**
for 64-bit iPhone and iPad (`arm64`) on
[GitHub Releases](https://github.com/ombrine/ombrine/releases), next to
the Android APK and listed in `SHA256SUMS`.

The `.ipa` carries an ad-hoc signature with `get-task-allow` for debugging.
As with any development-signed app, a computer your device trusts can
attach a debugger if your new signature keeps this entitlement and
Developer Mode is enabled.

You still need to sign it with your own Apple ID (called **Apple Account** on
iOS 18 and later) using a sideloading tool or Xcode. This works anywhere,
including in the EU; see [AltStore PAL in the EU](#altstore-pal-in-the-eu)
below for why EU alternative app marketplaces cannot install unsigned
`.ipa` files.

## What works in the preview

- **Works:** browsing, tabs, bookmarks, history, saved passwords (wrapped
  with the iOS Keychain), dark mode, portrait and landscape rotation,
  file uploads, share sheet, content blocker, reader view, and left-edge
  swipe to go back.
- On iPhone, pull down at the top of a page until the arrow changes
  color, then release to reload. To turn this off, go to **Settings ›
  Appearance › Pull down to reload**.
- The address bar keyboard includes a space key. Number fields that
  accept negative values have a minus key. Page password fields omit
  the system Passwords button because its logins aren't tied to the site.
- **Local notifications** for sites and completed downloads ask for
  permission on first use. Tap a site alert to return to its open tab.
  There is no remote push.
- **Downloads** can finish briefly in the background. iOS then suspends
  Ombrine. Return to the app to continue, or retry interrupted transfers
  from Downloads if iOS closed the app.
- **Not yet supported:** sound, camera, and microphone.
- **No tab processes:** iOS lets an app run as one process only, so
  pages are not isolated from each other and from your saved data as
  they can be on other systems. See "Why iOS stays single-process" in
  [Tab isolation](tab-isolation.md).
- **Downloads** appear in Files under On My iPhone or On My iPad → Ombrine.
  This includes downloads from private tabs. The browser keeps a separate
  copy. Deleting one copy leaves the other in place. Choose Open in the
  downloads list to share the browser’s copy.
- **Graphics and video:** WebGL runs in software (no GPU WebGL); H.264
  and HEVC video use the system's VideoToolbox decoder. VP9 and AV1 can
  use hardware decoding on supported devices. Sound is not supported yet.

Scrolling follows the measured display refresh rate, including system
changes for power saving or heat. Until the rate is known, pacing uses
60 Hz. Page complexity can still lower the rendered frame rate.

### Read pages with VoiceOver

With VoiceOver on, explore the address bar, tabs, menus and page
controls. Use the rotor to move between headings, links or form
controls. The rotor covers what's on screen. Scroll to reach more items.
Double-tap a text field to edit it.

### Fonts

Browser controls follow the system text size, including live changes.
Pages can opt in to Dynamic Type with `font: -apple-system-body`;
ordinary CSS text keeps its size. See [Text size and page
zoom](browsing.md#zoom-in-and-out).

Ombrine includes Noto fonts for color emoji and Simplified Chinese.
You don't need to download fonts to read that text offline.

## Download and verify the `.ipa`

On [GitHub Releases](https://github.com/ombrine/ombrine/releases),
download two files from the newest release into the same folder:

- `ombrine-VERSION-ios-unsigned.ipa`
- `SHA256SUMS`

Replace `VERSION` with the release version, for example `1.0.0`.

Before you sign or install the `.ipa`, check its SHA-256 hash against
`SHA256SUMS`. This confirms the file was not corrupted or modified in
transit (for example by a proxy, mirror, or cache). `SHA256SUMS` itself
is not signed; see [Verify the download](updates.md#verify-the-download)
for what it does and does not protect against.

Run the command for your computer in the folder where you saved both
files:

**macOS** (Terminal):

```sh
grep ' ombrine-VERSION-ios-unsigned.ipa$' SHA256SUMS | shasum -a 256 -c
```

**Linux** (terminal):

```sh
sha256sum -c --ignore-missing SHA256SUMS
```

Both commands must print `OK` for `ombrine-VERSION-ios-unsigned.ipa`.

**Windows** (PowerShell):

```powershell
(Get-FileHash .\ombrine-VERSION-ios-unsigned.ipa -Algorithm SHA256).Hash.ToLower()
Select-String 'ombrine-VERSION-ios-unsigned.ipa' .\SHA256SUMS
```

The two hex hashes must match exactly. If they do not, delete the file
and download it again; do not sign or install it.

## Before you install: Apple limits and iOS settings

Every method below is subject to Apple's signing rules and two iOS
security settings.

### Free Apple ID vs. paid Apple Developer account

- **Free Apple ID:** apps you sign expire after **7 days** and stop
  opening until you refresh (re-sign) them. Apple also limits each
  device to **3 active sideloaded apps** at a time and **10 App IDs**
  per rolling 7-day window.
- **Paid Apple Developer Program ($99/year):** apps stay valid for
  **1 year**, and the 3-app limit does not apply.

### Choose a method

| Method | Computer needed | Computer OS | Refreshes without a computer | Free-account slots left for your apps |
|---|---|---|---|---|
| [iLoader (direct install)](#iloader-direct-install) | Yes (install and refresh) | Linux, macOS, Windows | No (repeat the USB install) | 3 (no store app on device) |
| [AltStore Classic](#altstore-classic) | Yes (install and refresh) | macOS, Windows | No (Wi-Fi or USB with AltServer) | 2 (AltStore takes 1 of 3) |
| [SideStore](#sidestore) | Setup only | macOS, Windows, Linux | Yes (Wi-Fi + local VPN) | 2 (SideStore takes 1 of 3) |
| [Sideloadly](#sideloadly) | Yes (install and refresh) | macOS, Windows | No (Wi-Fi daemon or USB) | 3 (no store app on device) |
| [Xcode (from source)](#xcode-build-from-source) | Yes (build and refresh) | macOS | No (rebuild over USB) | 3 (no store app on device) |

### Enable Developer Mode (iOS 16 and later)

iOS 16 and later require **Developer Mode** to run locally signed apps.
The setting is hidden until your iPhone or iPad has been paired with
Xcode or has a sideloaded app installed, so if you don't see it yet,
install the app first and come back to these steps:

1. Open **Settings › Privacy & Security**.
2. Scroll to the bottom and tap **Developer Mode**.
3. Turn on **Developer Mode** and tap **Restart** when prompted.
4. After the device restarts, unlock it, tap **Turn On** (or **Enable**)
   in the confirmation dialog, and enter your passcode.

### Trust the developer profile

The first time you install an app signed with your Apple ID, iOS blocks
it with an "Untrusted Developer" message until you trust your profile.
Your iPhone or iPad needs an internet connection once for this step so
iOS can verify the certificate with Apple.

1. Open **Settings › General › VPN & Device Management**.
2. Under **Developer App**, tap your Apple ID.
3. Tap **Trust** (on iOS 18 and later, tap **Allow & Restart** and
   confirm after the restart).

You only need to do this once per Apple ID on the device.

## iLoader (direct install)

[iLoader](https://iloader.app/) signs and installs Ombrine's `.ipa`
directly from Linux, macOS or Windows. It does not need AltStore or an
on-device store app. This route was tested with iLoader **2.4.8** on
Linux and an iPad running **iPadOS 18.6**, using the **iloader** Anisette
server.

### What you need

- **Computer:** Linux with `usbmuxd` installed and running, macOS, or
  Windows with iTunes installed. Download iLoader from
  [iloader.app](https://iloader.app/) or its
  [official releases](https://github.com/nab138/iloader/releases).
- **USB cable**, an unlocked iPhone or iPad, and a **device passcode**.
- **Apple Account:** free or paid, with access to its two-factor
  authentication prompts.
- The [downloaded and verified Ombrine `.ipa`](#download-and-verify-the-ipa).

### Steps

1. Connect your iPhone or iPad by USB, unlock it, and tap **Trust** on
   the device if asked. Enter your device passcode there when prompted.
2. Open iLoader. In **Settings › Anisette Server**, select **iloader**.
   This is the signing helper used in the tested installation.
3. Sign in with your Apple Account in iLoader and complete two-factor
   authentication. Being signed in to iCloud in a web browser does not
   sign you in to iLoader.
4. Select your device's **USB** entry under **Devices**.
5. Click **Import IPA**, choose the verified
   `ombrine-VERSION-ios-unsigned.ipa`, and wait for signing and
   installation to finish.
6. On your iPhone or iPad, enable **Developer Mode** (iOS 16+) and
   **trust the developer profile**, as described
   [above](#before-you-install-apple-limits-and-ios-settings). Then open
   Ombrine.

If selecting the device fails with **Failed to enable Wi-Fi debugging:
MissingValue**, check that a device passcode is set, leave the device
unlocked, and retry. For a missing pairing file, reconnect by USB,
accept any Trust prompt, refresh the device list, and select it again.

If signing fails while contacting an Anisette server, check your
computer's internet connection and confirm **iloader** is selected in
**Settings › Anisette Server**. That selection worked in our test after
an attempt using `mac-ani.jkcoxson.com` failed. Server availability and
Apple's authentication requirements can change; a server error does not
necessarily mean your password is wrong.

### Expiry, refresh and updates

With a free Apple Account, Ombrine expires after **7 days**. Reconnect
over USB and repeat **Import IPA** with the same Apple Account to
re-sign it before expiry, or to install a newer verified release.
**Do not uninstall Ombrine first**: installing over the existing app
preserves its profile when the signing account and bundle ID stay the
same. This route does not set up automatic refreshes.

iLoader does not install a companion app, so all **3 free-account app
slots** remain available for your apps. Paid-account signing limits are
listed [above](#free-apple-id-vs-paid-apple-developer-account).

### Debugging from Linux over USB

The iLoader-installed app can be debugged without SSH access to the
iPhone or iPad. The tested installation retained **`get-task-allow`**,
the entitlement that permits debugger attachment. Keep **Developer Mode**
enabled and the developer profile trusted.

The following route was tested on **iPadOS 18.6**, with
**pymobiledevice3 11.84.0**, **LLDB 19.1.7**, and the iLoader-signed
Ombrine **0.5.0 (build 500)**. Attachment, a native thread backtrace,
register reads, and detachment all worked. These tunnel commands are
for **iOS/iPadOS 17.4 and later**.

1. Install **LLDB**, **Python 3 with venv support**, and **usbmuxd**
   using your Linux distribution's package manager. Install
   [pymobiledevice3](https://github.com/doronz88/pymobiledevice3) in a
   virtual environment:

   ```sh
   python3 -m venv ~/.venvs/ombrine-ios-debug
   . ~/.venvs/ombrine-ios-debug/bin/activate
   python -m pip install pymobiledevice3==11.84.0
   ```

2. Connect the device by USB, unlock it, accept any Trust prompt, and
   open Ombrine. Mount the matching developer image:

   ```sh
   pymobiledevice3 mounter auto-mount
   ```

   This downloads the image if needed and personalizes it through
   Apple's service, so an internet connection is required. A missing
   image can cause the debugger handshake to fail even when other
   developer services work.

3. Start a kernel tunnel on Linux and leave this terminal running:

   ```sh
   sudo "$VIRTUAL_ENV/bin/pymobiledevice3" lockdown start-tunnel
   ```

   `sudo` is for the Linux tunnel interface; no root access on the iPad
   is needed. Note the **RSD Address** and **RSD Port** it prints.

4. In a second terminal, activate the same virtual environment. Find
   Ombrine's installed bundle identifier:

   ```sh
   . ~/.venvs/ombrine-ios-debug/bin/activate
   pymobiledevice3 apps list --type User
   ```

   iLoader appends your Apple Team ID, giving an identifier such as
   `org.ombrine.browser.TEAMID`. Use the actual installed identifier,
   not the unsigned IPA's original `org.ombrine.browser`.

5. Attach using the address, port and bundle identifier from above:

   ```sh
   pymobiledevice3 developer debugserver lldb \
     --rsd RSD_ADDRESS RSD_PORT org.ombrine.browser.TEAMID
   ```

   Replace all three placeholders. Pass the **installed bundle ID**;
   passing an IPA instead would request installation. Attachment stops
   the app. In LLDB, inspect it and detach when finished:

   ```text
   process status
   thread backtrace -c 6
   register read pc sp fp
   process detach
   quit
   ```

   Detachment lets Ombrine resume. Stop the tunnel with **Ctrl+C** in
   the first terminal afterward.

The initial attachment can take several minutes while LLDB reads system
libraries from device memory. An **unable to locate SDK** message or a
missing shared-cache warning did not prevent the tested attachment.
Release builds have limited symbols; source lines and variable inspection
need a matching debug build and symbols. This test does not establish
full Swift or Go source-level debugging support on Linux.

## AltStore Classic

[AltStore Classic](https://altstore.io) installs an on-device store app
from your computer (using **AltServer**) and refreshes sideloaded apps
over Wi-Fi whenever your computer is awake on the same network.

### AltStore PAL in the EU

If you are in the European Union, you may have seen **AltStore PAL**
(Apple's DMA alternative app marketplace for iOS 17.4 and later). Apple
requires every app distributed through an EU alternative marketplace to
be **notarized by Apple**. Because of that rule, **AltStore PAL does
not accept arbitrary or unsigned `.ipa` files.**

To install Ombrine's `.ipa` in the EU, use **AltStore Classic**
below, or one of the other methods on this page.

### What you need

- **Computer:** a Mac running **macOS 11 or later**, or a PC running
  **Windows 10 or later**. (AltServer does not support Linux.)
  - On **Windows**, install **iTunes from the Microsoft Store** (iCloud
    is no longer required by current AltServer versions).
  - On **macOS 14 (Sonoma) and later**, AltServer 1.7 and later no
    longer need the Apple Mail plug-in.
- **USB cable** for the initial setup (and optional later refreshes).
- **Apple ID:** free (7-day expiry, 3-app limit) or paid Apple Developer
  account (1-year expiry, no 3-app limit).
- **Same Wi-Fi network** for wireless refreshes.

### Steps

1. Download and install **AltServer** from
   [altstore.io](https://altstore.io) on your Mac or Windows PC, and
   start it (it lives in the macOS menu bar or Windows system tray).
2. Connect your iPhone or iPad to your computer with a USB cable, unlock
   it, and tap **Trust** if asked.
3. Enable Wi-Fi sync so AltStore can refresh wirelessly later:
   - **macOS:** open **Finder**, select your device in the sidebar, and
     turn on **Show this iPhone/iPad when on Wi-Fi**.
   - **Windows:** open **iTunes**, select your device, and turn on
     **Sync with this iPhone/iPad over Wi-Fi**.
4. Click the AltServer icon, choose **Install AltStore**, select your
   device, and sign in with your Apple ID when prompted.
5. On your iPhone or iPad, turn on **Developer Mode** (iOS 16+,
   **Settings › Privacy & Security › Developer Mode**) and trust your
   developer profile (**Settings › General › VPN & Device Management ›
   Developer App**). See [Before you install](#before-you-install-apple-limits-and-ios-settings).
6. In AltStore Classic, open **Sources**, tap **+**, and add Ombrine's
   official source URL:

   ```text
   https://ombrine.org/altstore.json
   ```

7. Open the Ombrine listing, review its permissions, and install it.
   Sign in with your Apple ID if prompted. The source lists versioned
   GitHub release downloads and lets AltStore show future updates.

You can still install manually: copy the verified
`ombrine-VERSION-ios-unsigned.ipa` to Files on your iPhone or iPad, then
open **My Apps › +** in AltStore and select it.

You can also push an `.ipa` straight from AltServer without installing
the AltStore app (hold **Option** on macOS or **Shift** on Windows while
clicking the AltServer icon, then choose **Sideload .ipa…**), but
direct-sideloaded apps are not refreshed automatically by AltStore.

### 7-day expiry and refresh

- **Free Apple ID:** both AltStore and Ombrine expire after **7 days**.
  AltStore refreshes them automatically in the background when your
  device and your computer (running AltServer) are on the same Wi-Fi
  network. You can also open AltStore › **My Apps** and tap **Refresh
  All** over Wi-Fi or USB. If an app has already expired, refresh it
  over USB (or reinstall AltStore from AltServer if AltStore expired).
- **Paid Apple Developer account:** apps stay valid for **1 year**.

### 3-app limit

With a free Apple ID, **AltStore counts as 1 of your 3 active apps**,
leaving **2 slots** for other apps (Ombrine plus one more). AltStore lets
you **deactivate** an app in **My Apps** to free a slot without deleting
its saved data, then reactivate it later. A paid Apple Developer account
has no 3-app limit.

## SideStore

[SideStore](https://sidestore.io) is a fork of AltStore that refreshes
apps directly on your iPhone or iPad over Wi-Fi, with no computer needed
after the initial setup. Its initial setup also supports **Linux** via
[iLoader](#iloader-direct-install).

After setting up SideStore, add `https://ombrine.org/altstore.json` in
its **Sources** screen, then install Ombrine from the listing. The same
source works in AltStore Classic. It is not an AltStore PAL source.

### What you need

- **iPhone or iPad:** iOS or iPadOS **15.0 or later** with a device
  passcode set.
- **Computer (initial setup only):** **Windows 8 or later** (64-bit,
  with iTunes installed), **macOS 10.13 (High Sierra) or later**, or
  **Linux**.
- **USB cable** for the initial setup.
- **Apple ID:** free (7-day expiry, 3-app limit) or paid Apple Developer
  account (1-year expiry, no 3-app limit).
- **Wi-Fi connection:** cellular data does not work for SideStore
  installs or refreshes.
- **LocalDevVPN** (or **StosVPN**) from the iOS App Store. SideStore
  uses this local loopback VPN (replacing the older WireGuard setup) so
  it can talk to your device's own signing service without a computer;
  it does not send your browsing traffic to a remote VPN server.

### Steps

1. On your iPhone or iPad, install **LocalDevVPN** from the App Store,
   open it, tap **Connect**, and tap **Allow** when iOS asks to add a
   VPN configuration. (You only need to turn it on when installing,
   updating, or refreshing apps in SideStore.)
2. On your computer, download **iloader** by following the official
   [SideStore getting started guide](https://docs.sidestore.io). On
   Windows, make sure iTunes is installed first so your PC recognizes
   the device.
3. Connect your iPhone or iPad by USB, unlock it, and tap **Trust** if
   asked.
4. Open **iloader**, sign in with your Apple ID, select your device, and
   choose **Install SideStore**. `iloader` installs SideStore and places
   the device's pairing file (`.mobiledevicepairing`) on it. Disconnect
   the cable once it finishes.
5. On your iPhone or iPad, turn on **Developer Mode** (iOS 16+,
   **Settings › Privacy & Security › Developer Mode**) and trust your
   developer profile (**Settings › General › VPN & Device Management ›
   Developer App**). See [Before you install](#before-you-install-apple-limits-and-ios-settings).
6. Connect your iPhone or iPad to **Wi-Fi** and turn on **LocalDevVPN**.
7. Open **SideStore**, sign in with the same Apple ID, and refresh
   SideStore once in **My Apps** if prompted.
8. Save the verified `ombrine-VERSION-ios-unsigned.ipa` in the **Files**
   app on your device. In SideStore, go to **My Apps**, tap **+**, and
   select `ombrine-VERSION-ios-unsigned.ipa`.

### 7-day expiry and refresh

- **Free Apple ID:** both SideStore and Ombrine expire after **7 days**.
  To refresh without a computer, connect to **Wi-Fi**, turn on
  **LocalDevVPN**, open SideStore › **My Apps**, and tap **Refresh All**
  (or the remaining-days button next to each app). Turn LocalDevVPN back
  off afterward if you like.
- **Pairing file:** an iOS update or device restore can invalidate the
  pairing file. If SideStore reports a pairing file error, reconnect
  your device to your computer once and generate a new pairing file with
  `iloader`.
- **Paid Apple Developer account:** apps stay valid for **1 year**.

### 3-app limit

With a free Apple ID, **SideStore counts as 1 of your 3 active apps**,
leaving **2 slots** for other apps (Ombrine plus one more). A paid Apple
Developer account removes the 3-app limit.

## Sideloadly

[Sideloadly](https://sideloadly.io) runs on your Mac or Windows PC and
installs `.ipa` files straight onto your iPhone or iPad without placing
a store app on the device.

### What you need

- **Computer:** **macOS 10.12 or later**, or **Windows 7 or later**
  (32-bit or 64-bit). Sideloadly does not support Linux.
  - On **Windows**, install the **direct web versions of iTunes and
    iCloud** from Apple's website (linked from sideloadly.io). The
    Microsoft Store versions do not work with Sideloadly; uninstall them
    first if present.
- **USB cable** for the initial install (and optional later refreshes).
- **Apple ID:** free (7-day expiry, 3-app limit) or paid Apple Developer
  account (1-year expiry, no 3-app limit).

### Steps

1. Download and install **Sideloadly** from
   [sideloadly.io](https://sideloadly.io).
2. Connect your iPhone or iPad by USB, unlock it, and tap **Trust** if
   asked.
3. Optional, for automatic Wi-Fi refreshes: enable Wi-Fi sync for your
   device in **Finder** (macOS: **Show this iPhone/iPad when on Wi-Fi**)
   or **iTunes** (Windows: **Sync with this iPhone/iPad over Wi-Fi**).
4. Open Sideloadly and verify your device appears under **iDevice**.
5. Drag the verified `ombrine-VERSION-ios-unsigned.ipa` onto the IPA
   icon (or click the icon to browse for it).
6. Enter your Apple ID in the **Apple Account** field. Leave the bundle
   ID unchanged (`org.ombrine.browser`) so future updates keep your
   profile.
7. If you want automatic wireless refreshes, open **Advanced options**
   and make sure **Automatic Refresh** is enabled.
8. Click **Start** and enter your Apple ID password (and two-factor
   code) when prompted. Wait until Sideloadly shows **Done**.
9. On your iPhone or iPad, turn on **Developer Mode** (iOS 16+,
   **Settings › Privacy & Security › Developer Mode**) and trust your
   developer profile (**Settings › General › VPN & Device Management ›
   Developer App**). See [Before you install](#before-you-install-apple-limits-and-ios-settings).

### 7-day expiry and refresh

- **Free Apple ID:** Ombrine expires after **7 days**. With **Automatic
  Refresh** enabled, the **Sideloadly Daemon** (in the macOS menu bar or
  Windows system tray) refreshes enrolled apps over Wi-Fi before they
  expire, as long as your computer is awake and both devices are on the
  same Wi-Fi network. You can also trigger a refresh from the daemon
  menu, or plug the device in by USB and click **Start** again with the
  same Apple ID and bundle ID.
- **Paid Apple Developer account:** apps stay valid for **1 year**.

### 3-app limit

Because Sideloadly does not install a companion app on your iPhone or
iPad, **all 3 active slots** on a free Apple ID remain available for
your apps. A paid Apple Developer account removes the 3-app limit.

## Xcode (build from source)

If you have a Mac and prefer not to enter your Apple ID into any
third-party signing tool, you can build Ombrine from source with
`ios/build.sh` and sign it directly in Xcode.

### What you need

- **Computer:** a Mac running macOS with **Xcode** (free from the Mac
  App Store). Windows and Linux cannot run Xcode.
- **Go toolchain:** the version listed in `go.mod` (see
  [Building Ombrine](building.md#what-you-need)). Unlike desktop builds,
  building for iOS uses cgo (Xcode's iOS SDK provides the C toolchain).
- **USB cable** to connect your iPhone or iPad.
- **Apple ID:** a free Apple ID (Xcode's **Personal Team**: 7-day
  expiry, 3-app limit) or a paid Apple Developer Program account (1-year
  expiry, no 3-app limit).

### Steps

1. Clone the repository and build the Go library and ad hoc signed `.ipa`
   with `ios/build.sh`:

   ```sh
   git clone https://github.com/ombrine/ombrine.git
   cd ombrine
   TARGETS=device ./ios/build.sh
   ```

2. Open `ios/Ombrine.xcodeproj` in **Xcode** (with `OMBRINE_LIB_DIR`
   pointing to `ios/out/lib/iphoneos`, which `ios/build.sh` populates).
3. Add your Apple ID in **Xcode › Settings › Accounts** (click **+** ›
   **Apple Account**).
4. Select the Ombrine app target, open the **Signing & Capabilities**
   tab, check **Automatically manage signing**, and choose your
   **Personal Team** (or your paid developer team) under **Team**.
5. Check the **Bundle Identifier**:
   - The default is `org.ombrine.browser`.
   - Apple requires every App ID to be unique across developer teams. If
     Xcode says `org.ombrine.browser` cannot be registered to your team,
     change it to your own reverse-domain identifier (for example,
     `com.example.ombrine`) and keep using that exact identifier on
     every future rebuild so your Ombrine profile stays intact.
6. Connect your iPhone or iPad by USB, unlock it, and tap **Trust** if
   asked. Select your device as the run destination in Xcode's toolbar.
7. Press **⌘R** (or click the **Run** button) to build, sign, and
   install Ombrine on your device.
8. On your iPhone or iPad, turn on **Developer Mode** (iOS 16+,
   **Settings › Privacy & Security › Developer Mode**) and trust your
   developer profile (**Settings › General › VPN & Device Management ›
   Developer App**). See [Before you install](#before-you-install-apple-limits-and-ios-settings).

### 7-day expiry and refresh

- **Free Apple ID (Personal Team):** the provisioning profile expires
  after **7 days**, after which Ombrine will not open. Xcode does not
  auto-refresh free profiles; reconnect your device to your Mac and run
  the project again (**⌘R**) to re-sign it.
- **Paid Apple Developer account:** development provisioning profiles
  last up to **1 year**.

### 3-app limit

With a free Personal Team, Apple allows up to **3 active sideloaded
apps** on a device (up to 3 registered devices per platform, and 10 App
IDs per 7 days). Because Xcode does not install a store app on your
device, **all 3 slots** remain available. A paid Apple Developer account
removes the 3-app limit.

## Updating Ombrine

Ombrine checks for security updates weekly by default. You install
[updates](updates.md) yourself.

To update Ombrine on iPhone or iPad:

1. Download the new `ombrine-VERSION-ios-unsigned.ipa` and `SHA256SUMS`
   from [GitHub Releases](https://github.com/ombrine/ombrine/releases)
   and [verify the SHA-256 hash](#download-and-verify-the-ipa). (If you
   build with Xcode, run `git pull` and rebuild with `ios/build.sh`.)
2. **Do not uninstall the old Ombrine app.** Deleting an app on iOS
   permanently removes its data container (bookmarks, history, settings,
   and saved tabs).
3. Install the new `.ipa` **over the existing app** using the **same
   signing tool** and the **same Apple ID**.

Your Ombrine profile carries over as long as the installed app keeps the
same bundle ID (`org.ombrine.browser`, or the custom bundle ID you chose
in Xcode). Note that iLoader, AltStore and SideStore append your
Apple Team ID to `org.ombrine.browser` when signing; as long as you keep
using the same tool and Apple ID, the bundle ID stays the same and the
update overwrites the old app in place. Switching to a different signing
tool or Apple ID can change the bundle ID and install a separate copy
with an empty profile.

## Privacy and security

- **Your Apple ID is used only by the signing tool.** The tool signs in
  to Apple's developer servers to create a signing certificate and
  provisioning profile for your device. Ombrine itself never sees your
  Apple ID, never contacts Apple, and sends no telemetry.
- **Prefer tools you trust.** You are giving your Apple ID credentials
  to the signing tool you pick:
  - **Xcode** is Apple's own tool, with no third-party code between you
    and Apple.
  - **AltStore Classic** and **SideStore** are open-source. AltServer
    generates Apple's signing headers (Anisette data) locally on your
    computer; SideStore uses a remote Anisette server by default (its
    documentation states no Apple ID credentials are sent to Anisette
    servers, and you can self-host your own).
  - **Sideloadly** is closed-source and uses a remote Anisette server by
    default (with a local Anisette option).
  - **iLoader** is open-source and uses a remote Anisette server for
    signing headers. The tested route uses its **iloader** server
    selection. Enter your Apple Account credentials only in iLoader's
    sign-in window.
  - If you prefer not to enter your main Apple ID into a third-party
    tool, you can use a separate Apple ID for sideloading.
- **Verify the hash first.** Always download Ombrine from the official
  [GitHub Releases](https://github.com/ombrine/ombrine/releases) page
  and check `SHA256SUMS` before signing the `.ipa`. Once you sign an
  `.ipa` with your own certificate, iOS trusts whatever is inside it.
- **Device sandbox.** Turning on Developer Mode allows locally signed
  apps to run on your device, which slightly relaxes iOS's default
  restrictions. Ombrine still runs inside the iOS app sandbox, isolated
  from other apps.
