"""Fetch the pinned Android SDK platform (android.jar) for android/build.sh.

    python3 android/platform.py SDKDIR

Used when no Android SDK provides platforms/android-37.0, as in Termux on
a phone, where aapt2, d8 and apksigner come from Termux packages. Downloads
Google's platform archive named in platform.lock once into a cache
($ANDROID_PLATFORM_CACHE, default ~/.cache/ombrine/android), checks its size
and SHA-256, and writes SDKDIR/platforms/android-37.0/android.jar (checked
too) and data/api-versions.xml. Only verified files are ever used.
"""
import hashlib
import os
from pathlib import Path
import sys
import tempfile
import urllib.request
import zipfile

ROOT = Path(__file__).resolve().parent
PLATFORM = "android-37.0"


def pins():
    lines = [l.split() for l in (ROOT / "platform.lock").read_text().splitlines()
             if l and not l.startswith("#")]
    if len(lines) != 2 or any(len(l) != 3 for l in lines):
        raise ValueError("platform.lock: expected two pins")
    (zsum, zsize, url), (jsum, jsize, jname) = lines
    if not url.startswith("https://dl.google.com/") or jname != PLATFORM + "/android.jar":
        raise ValueError("platform.lock: unexpected pin")
    return zsum, int(zsize), url, jsum, int(jsize)


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def fetch(cache, digest, size, url):
    cached = cache / digest
    if cached.exists() and cached.stat().st_size == size and sha256_file(cached) == digest:
        return cached
    cache.mkdir(parents=True, exist_ok=True)
    print(f"Downloading {url} ({size >> 20} MiB)", flush=True)
    with tempfile.TemporaryDirectory(dir=cache) as tmp:
        staged = Path(tmp) / digest
        h, n = hashlib.sha256(), 0
        with urllib.request.urlopen(url, timeout=60) as stream, open(staged, "wb") as out:
            while n <= size:
                chunk = stream.read(1 << 20)
                if not chunk:
                    break
                n += len(chunk)
                h.update(chunk)
                out.write(chunk)
        if n != size or h.hexdigest() != digest:
            raise ValueError(f"{url}: size or SHA-256 mismatch")
        staged.replace(cached)
    return cached


def main():
    if len(sys.argv) != 2:
        sys.exit("usage: platform.py SDKDIR")
    zsum, zsize, url, jsum, jsize = pins()
    cache = Path(os.getenv("ANDROID_PLATFORM_CACHE") or
                 Path(os.getenv("XDG_CACHE_HOME") or Path.home() / ".cache") / "ombrine" / "android")
    archive = fetch(cache, zsum, zsize, url)
    dest = Path(sys.argv[1]) / "platforms" / PLATFORM
    (dest / "data").mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(archive) as z:
        jar = z.read(PLATFORM + "/android.jar")
        if len(jar) != jsize or hashlib.sha256(jar).hexdigest() != jsum:
            raise ValueError("android.jar: size or SHA-256 mismatch")
        api = z.read(PLATFORM + "/data/api-versions.xml")
    (dest / "android.jar").write_bytes(jar)
    (dest / "data" / "api-versions.xml").write_bytes(api)


if __name__ == "__main__":
    main()
