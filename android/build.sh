#!/bin/sh
# android/build.sh: build the Ombrine Android APK without Gradle.
#
#   ANDROID_SDK=/path/to/sdk android/build.sh            # debug-signed APK
#   android/build.sh                                    # in Termux, on a phone
#   ANDROID_SDK=... KEYSTORE=release.p12 KS_ALIAS=ombrine \
#     KS_PASS=env:OMBRINE_KS_PASS android/build.sh        # release signing
#
# Steps: the Go browser for each ABI (arm64-v8a: GOOS=android PIE;
# x86_64: a static GOOS=linux binary, since android/amd64 needs cgo),
# shipped as lib/<abi>/libombrine.so; the Java shell compiled with javac
# (Java 8 language level, against android.jar) and dexed with d8; the
# manifest and icon linked with aapt2; zip, zipalign, apksigner. Build
# tools are used at build time only; nothing of them ships in the APK
# but the dex of our own Java code. See docs/building.md (Android).
#
# Without an SDK (Termux: pkg install aapt2 d8 apksigner), aapt2, d8 and
# apksigner come from PATH, zipalign is cmd/zipalign (byte-identical to
# the SDK's for our APKs), and android/platform.py fetches the pinned
# android.jar. Each tool the SDK lacks falls back the same way.
#
# Environment:
#   ANDROID_SDK    SDK root with build-tools/$BUILD_TOOLS and platforms/$PLATFORM
#                  (optional: tools it lacks come from PATH, see above)
#   ANDROID_PLATFORM_CACHE  platform download cache (default ~/.cache/ombrine/android)
#   ANDROID_FONT_CACHE  verified emoji download (default: android/out/fonts)
#   BUILD_TOOLS    pinned build-tools version (default 37.0.0)
#   PLATFORM       pinned platform (default android-37.0)
#   ABIS           ABIs to build (default "arm64-v8a x86_64"; in Termux, the device's own)
#   OUT            output directory (default android/out in the repo; git-ignored)
#   VERSION_NAME   versionName (default: git describe, e.g. 0.6.0-15-g777e3cc, else 0.0.0-dev)
#   VERSION_CODE   versionCode (default: 1)
#   KEYSTORE       signing keystore (default: ~/.config/ombrine/android-dev.p12, created if missing)
#   KS_ALIAS, KS_PASS   alias and apksigner password spec (default: dev key, pass:ombrine-dev)
#   SOURCE_DATE_EPOCH   timestamp for zip entries (default: the last commit's time, else 0)
#   GO             go command (default: go)
#   UNSIGNED_ONLY  set to 1 to skip signing (write ombrine-unsigned.apk only)
set -eu

export LC_ALL=C TZ=UTC
export CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0 GOEXPERIMENT='' GOWORK=off GOFIPS140=off

repo=$(cd "$(dirname "$0")/.." && pwd)
die() { echo "build.sh: $*" >&2; exit 1; }
ANDROID_SDK=${ANDROID_SDK:-}
BUILD_TOOLS=${BUILD_TOOLS:-37.0.0}
PLATFORM=${PLATFORM:-android-37.0}
# In Termux, build only for the device's own CPU.
case ${PREFIX:-}:$(uname -m) in
  */com.termux/*:x86_64) ABIS=${ABIS:-x86_64} ;;
  */com.termux/*:*)      ABIS=${ABIS:-arm64-v8a} ;;
  *)                     ABIS=${ABIS:-arm64-v8a x86_64} ;;
esac
OUT=${OUT:-$repo/android/out}
# Default versionName: what git describe says (0.6.0-15-g777e3cc, with
# -dirty for local changes), so a self-built app tells which code it is.
if [ -z "${VERSION_NAME:-}" ]; then
  VERSION_NAME=$(git -C "$repo" describe --tags --always --dirty 2>/dev/null | sed 's/^v//')
  VERSION_NAME=${VERSION_NAME:-0.0.0-dev}
fi
case $VERSION_NAME in *[!A-Za-z0-9._+-]*) die "VERSION_NAME may only use letters, digits and . _ + -" ;; esac
COMMIT=$(git -C "$repo" rev-parse HEAD 2>/dev/null || true)
case $COMMIT in *[!0-9a-f]*) COMMIT= ;; esac
VERSION_CODE=${VERSION_CODE:-1}
GO=${GO:-go}
BT=
[ -n "$ANDROID_SDK" ] && BT=$ANDROID_SDK/build-tools/$BUILD_TOOLS
# tool NAME: the SDK's build-tools copy, else the one on PATH.
tool() {
  if [ -n "$BT" ] && [ -x "$BT/$1" ]; then echo "$BT/$1"
  else command -v "$1" || die "missing $1: set ANDROID_SDK (build-tools/$BUILD_TOOLS), or put $1 on PATH (Termux: pkg install aapt2 d8 apksigner)"
  fi
}
AAPT2=$(tool aapt2); D8=$(tool d8); APKSIGNER=$(tool apksigner)
command -v javac >/dev/null || die "javac (a JDK, 17 or later) is required (Termux: pkg install openjdk-21)"
command -v zip >/dev/null || { echo "build.sh: zip is required" >&2; exit 1; }
command -v python3 >/dev/null || { echo "build.sh: python3 is required (emoji font, Android platform download)" >&2; exit 1; }
if [ -z "${SOURCE_DATE_EPOCH:-}" ]; then
  SOURCE_DATE_EPOCH=$(git -C "$repo" log -1 --format=%ct 2>/dev/null || echo 0)
fi
export SOURCE_DATE_EPOCH

mkdir -p "$OUT"
# zipalign: the SDK's, else cmd/zipalign, whose output is the same bytes
# (never another zipalign on PATH, which may differ).
if [ -n "$BT" ] && [ -x "$BT/zipalign" ]; then
  ZIPALIGN=$BT/zipalign
else
  ZIPALIGN=$OUT/tools/zipalign
  # On an Android host (Termux) a static linux binary: android/amd64
  # would need cgo, and linux binaries run on Android.
  zgoos=$("$GO" env GOHOSTOS)
  [ "$zgoos" = android ] && zgoos=linux
  echo "go build cmd/zipalign"
  (cd "$repo" && GOOS=$zgoos GOARCH= "$GO" build -trimpath -o "$ZIPALIGN" ./cmd/zipalign)
fi
# android.jar: the SDK's, else the pinned platform download (platform.lock).
PSDK=$ANDROID_SDK
if [ -z "$PSDK" ] || [ ! -f "$PSDK/platforms/$PLATFORM/android.jar" ]; then
  [ "$PLATFORM" = android-37.0 ] || die "no android.jar for PLATFORM=$PLATFORM: install that platform in ANDROID_SDK, or use the default android-37.0"
  PSDK=$OUT/sdk
  python3 "$repo/android/platform.py" "$PSDK"
fi
AJ=$PSDK/platforms/$PLATFORM/android.jar
# The same staging dirs every run, overwritten: the script deletes nothing,
# and only files written after $stamp go into the APK, so a class, resource
# or ABI left from an earlier run is never packaged.
stage=$OUT/stage; classes=$OUT/classes; res=$OUT/res; flat=$OUT/res-flat
stamp=$OUT/.build-start
mkdir -p "$stage" "$classes" "$res/mipmap-xxxhdpi" "$flat"
sleep 1 # a whole second between the stamp and older files (coarse mtimes)
touch "$stamp"
python3 "$repo/ios/fonts.py" --android "$stage/assets/Fonts"
sleep 1

# 1. the Go browser, once per ABI
for abi in $ABIS; do
  case $abi in
    arm64-v8a) goos=android; goarch=arm64; tags= ;;
    # a static GOOS=linux binary (android/amd64 needs cgo); the tags leave
    # out the purego backends, which would make it need glibc's ld.so
    x86_64)    goos=linux;   goarch=amd64; tags="novaapi nogpu" ;;
    *) echo "build.sh: unsupported ABI $abi" >&2; exit 1 ;;
  esac
  mkdir -p "$stage/lib/$abi"
  echo "go build $goos/$goarch -> lib/$abi/libombrine.so"
  (cd "$repo" && CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch "$GO" build -tags "$tags" -trimpath -buildvcs=false \
      -ldflags="-s -w -buildid= -X browser/internal/buildinfo.Version=$VERSION_NAME -X browser/internal/buildinfo.Commit=$COMMIT" \
      -o "$stage/lib/$abi/libombrine.so" ./cmd/browser)
done

# 2. the Java shell
echo "javac + d8"
javac -nowarn -Xlint:-options -encoding UTF-8 -source 8 -target 8 -bootclasspath "$AJ" -d "$classes" \
    $(find "$repo/android/shell/src" -name '*.java' | sort)
if command -v python3 >/dev/null 2>&1 && [ -f "$PSDK/platforms/$PLATFORM/data/api-versions.xml" ]; then
  python3 "$repo/android/check-api.py" --sdk "$PSDK" --platform "$PLATFORM" \
      --manifest "$repo/android/shell/AndroidManifest.xml" --src "$repo/android/shell/src" \
      --classes "$classes"
fi
"$D8" --release --min-api 29 --lib "$AJ" --output "$stage" $(find "$classes" -name '*.class' -newer "$stamp" | LC_ALL=C sort)

# 3. manifest and resources
echo "aapt2"
cp "$repo/internal/brand/assets/icon-256.png" "$res/mipmap-xxxhdpi/ic_launcher.png"
cp -R "$repo/android/shell/res/." "$res/" # strings.xml (values, values-fr, values-es)
find "$res" -type f -newer "$stamp" | LC_ALL=C sort | while read -r f; do
  "$AAPT2" compile -o "$flat" "$f"
done
"$AAPT2" link --manifest "$repo/android/shell/AndroidManifest.xml" -I "$AJ" \
    --min-sdk-version 29 --target-sdk-version 37 \
    --version-code "$VERSION_CODE" --version-name "$VERSION_NAME" \
    -o "$OUT/unsigned.apk" $(find "$flat" -name '*.flat' -newer "$stamp" | LC_ALL=C sort)

# 4. dex, fonts and native libs into the APK, with fixed timestamps and order
echo "zip + zipalign"
files=$({
  echo classes.dex
  echo assets/Fonts/Noto-COLRv1.ttf
  echo assets/Fonts/OFL.txt
  for abi in $ABIS; do echo "lib/$abi/libombrine.so"; done
} | LC_ALL=C sort)
touchts=$(date -u -d "@$SOURCE_DATE_EPOCH" +%Y%m%d%H%M.%S 2>/dev/null ||
          date -u -r "$SOURCE_DATE_EPOCH" +%Y%m%d%H%M.%S)
(cd "$stage" && touch -h -t "$touchts" $files && echo "$files" | zip -q -X -D "$OUT/unsigned.apk" -@)
"$ZIPALIGN" -f -p 4 "$OUT/unsigned.apk" "$OUT/aligned.apk"

# 5. signing (APK Signature Scheme v2+v3; minSdk 29 needs no v1)
cp "$OUT/aligned.apk" "$OUT/ombrine-unsigned.apk"
if command -v sha256sum >/dev/null 2>&1; then
  sum=$(sha256sum "$OUT/ombrine-unsigned.apk")
else
  sum=$(shasum -a 256 "$OUT/ombrine-unsigned.apk")
fi
echo "unsigned (reproducible) sha256: ${sum%% *}"
if [ "${UNSIGNED_ONLY:-0}" = 1 ]; then
  ls -l "$OUT/ombrine-unsigned.apk"
  exit 0
fi
KS_ALIAS=${KS_ALIAS:-ombrine-dev}
KS_PASS=${KS_PASS:-pass:ombrine-dev}
if [ -z "${KEYSTORE:-}" ]; then
  KEYSTORE=$HOME/.config/ombrine/android-dev.p12
  if [ ! -f "$KEYSTORE" ]; then
    echo "creating the development signing key $KEYSTORE (never use it for releases)"
    mkdir -p "$(dirname "$KEYSTORE")"
    keytool -genkeypair -storetype PKCS12 -keystore "$KEYSTORE" -storepass ombrine-dev -keypass ombrine-dev \
        -alias ombrine-dev -keyalg EC -groupname secp256r1 -validity 10000 -dname "CN=Ombrine development" >/dev/null
  fi
fi
"$APKSIGNER" sign --ks "$KEYSTORE" --ks-key-alias "$KS_ALIAS" --ks-pass "$KS_PASS" \
    --v1-signing-enabled false --v2-signing-enabled true --v3-signing-enabled true \
    --out "$OUT/ombrine.apk" "$OUT/aligned.apk"
"$APKSIGNER" verify "$OUT/ombrine.apk"
ls -l "$OUT/ombrine.apk"
