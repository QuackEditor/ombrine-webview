#!/bin/sh
# Ombrine installer, served at https://ombrine.org/install.sh:
#
#   curl -fsSL https://ombrine.org/install.sh | sh
#
# Linux and macOS: downloads the latest release from GitHub and checks its
# size and SHA-256 against the release list on ombrine.org (a second host:
# a changed file on GitHub alone is caught), then installs it for the
# current user. Linux: ~/.local/share/ombrine/app (beside the profile,
# which it never touches), with ~/.local/bin/ombrine
# and an applications-menu entry. macOS: ~/Applications/Ombrine.app.
#
# Android, in Termux: builds Ombrine from source on the phone (see
# docs/building.md, "On the phone itself") and leaves the APK in
# Downloads for you to install.
#
# Run it again to update. Nothing runs in the background and nothing
# updates itself. Settings:
#   OMBRINE_DIR      Linux install folder (default ~/.local/share/ombrine/app)
#   OMBRINE_REF      Termux: git branch or tag to build (default: the
#                    latest release that builds in Termux, else main)
#
# Licensed under the Apache License 2.0. Source:
# https://github.com/ombrine/ombrine/blob/main/website/static/install.sh

set -eu

SITE=https://ombrine.org
REPO=https://github.com/ombrine/ombrine

say() { printf '%s\n' "ombrine: $*"; }
die() { printf '%s\n' "ombrine: $*" >&2; exit 1; }

fetch() { # fetch URL FILE MAXBYTES
	curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --max-filesize "$3" -o "$2" "$1" || die "could not download $1"
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d' ' -f1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d' ' -f1
	else
		die "need sha256sum or shasum to check the download"
	fi
}

# manifest_get FILE KEY: a top-level string value of the release list.
manifest_get() {
	tr -d '\n' <"$1" | sed -n 's/.*"'"$2"'"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1
}

# manifest_file FILE NAME: "SIZE SHA256" of a release file, or nothing.
manifest_file() {
	re=$(printf '%s' "$2" | sed 's/[].[*^$\\]/\\&/g')
	entry=$(tr -d '\n' <"$1" | grep -o '{[^{}]*"name"[[:space:]]*:[[:space:]]*"'"$re"'"[^{}]*}' | head -n 1) || true
	size=$(printf '%s' "$entry" | sed -n 's/.*"size"[[:space:]]*:[[:space:]]*\([0-9][0-9]*\).*/\1/p')
	hash=$(printf '%s' "$entry" | sed -n 's/.*"sha256"[[:space:]]*:[[:space:]]*"\([0-9a-f]\{64\}\)".*/\1/p')
	[ -n "$size" ] && [ -n "$hash" ] && printf '%s %s\n' "$size" "$hash"
}

# release_version MANIFEST: the latest release, checked (the list holds
# only its files).
release_version() {
	v=$(manifest_get "$1" latest)
	case $v in
	'' | *[!0-9.]* | .* | *. | *..*) die "bad version '$v'" ;;
	esac
	printf '%s\n' "$v"
}

# download_checked MANIFEST VERSION NAME DEST
download_checked() {
	want=$(manifest_file "$1" "$3") || true
	[ -n "$want" ] || die "$3 is not in the release list of $SITE"
	say "downloading $3"
	fetch "$REPO/releases/download/v$2/$3" "$4" "${want%% *}"
	size=$(wc -c <"$4" | tr -d ' ')
	hash=$(sha256 "$4")
	[ "$size $hash" = "$want" ] || die "$3 does not match the release list of $SITE: not installed"
	say "checked: size and SHA-256 match the release list"
}

# The install marker: a folder is replaced only if this installer made it.
MARK=.ombrine-install

# safe_path PATH: no characters that a desktop entry's Exec, sed or the
# shell would treat specially, no control characters, and a plain
# absolute path (no //, /./ or /../), so the checks below are not fooled.
safe_path() {
	case $1 in
	/?*) ;;
	*) return 1 ;;
	esac
	case $1 in
	*[\"\`\$%\|\&\;\'*?#\\[]* | *[[:cntrl:]]* | *//* | */./* | */../* | */. | */..) return 1 ;;
	esac
}

# cleanup, on exit: put an earlier install back if the swap failed
# halfway, then remove the staging folders.
tmp= stage= oldp= restore_old= restore_dest=
cleanup() {
	if [ -n "$restore_old" ] && [ -e "$restore_old" ] && [ ! -e "$restore_dest" ]; then
		if mv "$restore_old" "$restore_dest"; then
			say "kept your earlier install in $restore_dest"
		else
			say "your earlier install is in $restore_old"
			oldp=
		fi
	fi
	for d in "$tmp" "$stage" "$oldp"; do
		if [ -n "$d" ]; then rm -rf "$d"; fi
	done
}

install_linux() { # MANIFEST VERSION TMP
	case $(uname -m) in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) die "no Linux build for $(uname -m) (amd64 and arm64 only)" ;;
	esac
	flavor=
	if ! ldd --version 2>&1 | grep -qi glibc && ! getconf GNU_LIBC_VERSION >/dev/null 2>&1; then
		flavor=-static # musl (Alpine): the static build
	fi

	data=${XDG_DATA_HOME:-${HOME%/}/.local/share}
	while :; do case $data in */) data=${data%/} ;; *) break ;; esac; done
	# the app goes in its own folder: ombrine/profile (the browser's
	# profile) is beside it and never touched
	dest=${OMBRINE_DIR:-$data/ombrine/app}
	while :; do case $dest in */) dest=${dest%/} ;; *) break ;; esac; done
	bin=${HOME%/}/.local/bin
	[ "$dest" != "$bin" ] || die "the install folder cannot be $bin"
	for p in "$dest" "$data" "$bin"; do
		safe_path "$p" || die "unusable path $p: it must be absolute, plain (no //, /./, /../) and without \" \` \$ % | & ; ' * ? # [ or control characters"
	done
	home=$(cd "$HOME" && pwd -P) || die "cannot read your home folder"
	case $HOME/ in "$dest"/*) die "the install folder cannot be your home folder or above it" ;; esac
	case $home/ in "$dest"/*) die "the install folder cannot be your home folder or above it" ;; esac
	if [ -d "$dest" ]; then
		real=$(cd "$dest" && pwd -P) || die "cannot read $dest"
		case $home/ in "$real"/*) die "the install folder cannot be your home folder or above it" ;; esac
		[ ! -e "$dest/profile" ] || die "$dest holds a browser profile: set OMBRINE_DIR to another folder"
	fi
	# replace only a folder this installer made (or an empty one)
	if [ -e "$dest" ] || [ -L "$dest" ]; then
		if [ ! -d "$dest" ] || [ -L "$dest" ]; then
			die "$dest exists and is not an Ombrine install: set OMBRINE_DIR to another folder"
		fi
		if [ ! -f "$dest/$MARK" ]; then
			[ -r "$dest" ] && [ -z "$(ls -A "$dest")" ] ||
				die "$dest exists and is not an Ombrine install from this script: set OMBRINE_DIR to another folder"
		fi
	fi

	name=ombrine-$2-linux-$arch$flavor.tar.gz
	download_checked "$1" "$2" "$name" "$3/$name"

	parent=$(dirname "$dest")
	mkdir -p "$parent"
	# stage next to the target (same file system), under fresh names
	stage=$(mktemp -d "$parent/.ombrine-new.XXXXXX")
	tar -xzf "$3/$name" -C "$stage"
	[ -f "$stage/ombrine" ] && [ -x "$stage/ombrine" ] || die "the archive has no ombrine program"
	: >"$stage/$MARK"
	if [ -e "$dest" ]; then
		oldp=$(mktemp -d "$parent/.ombrine-old.XXXXXX")
		restore_old=$oldp/ombrine restore_dest=$dest
		mv "$dest" "$restore_old"
	fi
	mv "$stage" "$dest"
	restore_old= stage=
	if [ -n "$oldp" ]; then rm -rf "$oldp"; fi
	oldp=

	mkdir -p "$bin"
	ln -sf "$dest/ombrine" "$bin/ombrine"
	apps=$data/applications
	mkdir -p "$apps"
	sed "s|^Exec=ombrine |Exec=\"$dest/ombrine\" |" "$dest/share/applications/org.ombrine.Ombrine.desktop" \
		>"$apps/org.ombrine.Ombrine.desktop.tmp"
	mv "$apps/org.ombrine.Ombrine.desktop.tmp" "$apps/org.ombrine.Ombrine.desktop"
	(cd "$dest/share" && find icons -type f) | while read -r f; do
		mkdir -p "$data/$(dirname "$f")"
		cp "$dest/share/$f" "$data/$f"
	done
	command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$apps" >/dev/null 2>&1 || true

	say "installed Ombrine $2 in $dest"
	case :$PATH: in
	*":$bin:"*) say "start it from the applications menu, or run: ombrine" ;;
	*) say "start it from the applications menu, or run: $bin/ombrine ($bin is not on your PATH)" ;;
	esac
}

install_macos() { # MANIFEST VERSION TMP
	name=ombrine-$2-macos.zip
	download_checked "$1" "$2" "$name" "$3/$name"
	mkdir -p "$3/x"
	ditto -x -k "$3/$name" "$3/x"
	[ -d "$3/x/Ombrine.app" ] || die "the archive has no Ombrine.app"
	apps=$HOME/Applications
	mkdir -p "$apps"
	# stage next to the target, then swap; the earlier app is kept beside
	# it until the new one is in place, and put back on failure
	stage=$(mktemp -d "$apps/.ombrine-new.XXXXXX")
	ditto "$3/x/Ombrine.app" "$stage/Ombrine.app"
	if [ -e "$apps/Ombrine.app" ]; then
		oldp=$(mktemp -d "$apps/.ombrine-old.XXXXXX")
		restore_old=$oldp/Ombrine.app restore_dest=$apps/Ombrine.app
		mv "$apps/Ombrine.app" "$restore_old"
	fi
	mv "$stage/Ombrine.app" "$apps/Ombrine.app"
	restore_old=
	rm -rf "$stage"
	if [ -n "$oldp" ]; then rm -rf "$oldp"; fi
	stage= oldp=
	say "installed Ombrine $2 in $apps/Ombrine.app"
	say "start it from Launchpad or Spotlight, or run: open -a Ombrine"
}

build_termux() { # MANIFEST VERSION
	ref=${OMBRINE_REF:-}
	if [ -z "$ref" ]; then
		case $2 in
		0.[0-5].* | 0.6.0) ref=main ;; # 0.6.0 and older need the SDK to build
		*) ref=v$2 ;;
		esac
	fi
	case $ref in -* | *[!A-Za-z0-9._/-]*) die "bad OMBRINE_REF '$ref'" ;; esac
	src=$HOME/ombrine
	if [ -d "$src/.git" ]; then
		url=$(git -C "$src" config remote.origin.url || true)
		case $url in "$REPO" | "$REPO.git") ;; *)
			die "$src is a clone of '$url', not $REPO: move it away first" ;;
		esac
	elif [ -e "$src" ]; then
		die "$src exists and is not a git clone: move it away first"
	fi
	say "updating Termux packages (this can take a while)"
	# answers for dpkg's questions: keep the current configuration files
	pkg upgrade -y -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold </dev/null
	pkg install -y -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold \
		git golang openjdk-21 python zip aapt2 d8 apksigner </dev/null
	if [ -d "$src/.git" ]; then
		say "updating the source in $src"
		git -C "$src" fetch --tags origin </dev/null
	else
		say "getting the source into $src"
		git clone "$REPO" "$src" </dev/null
	fi
	git -C "$src" -c advice.detachedHead=false checkout -q "$ref" -- </dev/null || die "no branch or tag $ref (or local changes in $src)"
	case $ref in v*) ;; *) git -C "$src" merge -q --ff-only "origin/$ref" </dev/null ;; esac
	say "building Ombrine from $ref ($(git -C "$src" describe --tags --always))"
	(cd "$src" && sh android/build.sh) </dev/null

	if [ ! -d "$HOME/storage/downloads" ]; then
		say "allow Termux to use your files, so the APK can go to Downloads"
		termux-setup-storage </dev/null || true
		i=0
		while [ ! -d "$HOME/storage/downloads" ] && [ $i -lt 60 ]; do sleep 1; i=$((i + 1)); done
	fi
	if [ -d "$HOME/storage/downloads" ]; then
		cp "$src/android/out/ombrine.apk" "$HOME/storage/downloads/ombrine.apk"
		say "built. In the Files app, open Internal storage > Download > ombrine.apk to install it"
	else
		say "built: $src/android/out/ombrine.apk (run termux-setup-storage to copy it to Downloads)"
	fi
	say "builds are signed with this phone's key (~/.config/ombrine/android-dev.p12): keep it to update in place"
}

main() {
	command -v curl >/dev/null 2>&1 || die "need curl"
	case ${HOME:-} in /?*) ;; *) die "HOME must be an absolute path" ;; esac
	export GIT_TERMINAL_PROMPT=0 # fail, never wait for a password
	tmp=$(mktemp -d 2>/dev/null || mktemp -d -t ombrine)
	trap cleanup EXIT
	trap 'exit 1' INT TERM HUP
	fetch "$SITE/release.json" "$tmp/release.json" 65536
	ver=$(release_version "$tmp/release.json")
	expires=$(manifest_get "$tmp/release.json" expires)
	today=$(date -u +%Y%m%d)
	exp=$(printf '%s' "$expires" | tr -d '-')
	case $exp in '' | *[!0-9]*) exp= ;; esac
	if [ -n "$exp" ] && [ "$today" -gt "$exp" ]; then
		say "warning: the release list expired on $expires; check $SITE for news"
	fi

	if [ -n "${TERMUX_VERSION:-}" ] || case ${PREFIX:-} in */com.termux/*) true ;; *) false ;; esac; then
		build_termux "$tmp/release.json" "$ver"
		return
	fi
	case $(uname -s) in
	Linux) install_linux "$tmp/release.json" "$ver" "$tmp" ;;
	Darwin) install_macos "$tmp/release.json" "$ver" "$tmp" ;;
	*) die "this installer is for Linux, macOS and Termux; see $SITE/download.html" ;;
	esac
}

# Everything above only defines functions: a download cut short runs nothing.
main "$@"
