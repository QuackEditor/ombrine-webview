#!/bin/sh
# Fetch the JetStream 3.0 assets for BenchmarkJetStreamWasm outside the tree.
# Reuse matching files and check downloads before installing them.
set -eu
: "${JETSTREAM_DIR:?Set JETSTREAM_DIR to the local JetStream cache directory}"
if [ "$#" -gt 1 ] || { [ "$#" -eq 1 ] && [ "$1" != "--compose" ]; }; then
    echo "Usage: $0 [--compose]" >&2
    exit 2
fi
manifest=$(dirname "$0")/jetstream-wasm.sha256
mkdir -p "$JETSTREAM_DIR"
while read -r hash path; do
    case "$path" in
        Kotlin-compose/*) [ "${1:-}" = "--compose" ] || continue ;;
    esac
    target=$JETSTREAM_DIR/$path
    if [ -f "$target" ] && [ "$(sha256sum < "$target" | cut -d' ' -f1)" = "$hash" ]; then
        continue
    fi
    mkdir -p "$(dirname "$target")"
    tmp=$(mktemp "$target.XXXXXX")
    trap 'rm -f "$tmp"' EXIT
    echo "Fetching $path"
    trap 'exit 130' INT
    trap 'exit 143' TERM
    curl -fsSL --retry 2 "https://browserbench.org/JetStream3.0/$path" -o "$tmp"
    if [ "$(sha256sum < "$tmp" | cut -d' ' -f1)" != "$hash" ]; then
        echo "Checksum mismatch for $path" >&2
        exit 1
    fi
    mv "$tmp" "$target"
    trap - EXIT INT TERM
done < "$manifest"
