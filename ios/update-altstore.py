#!/usr/bin/env python3
"""Update the AltStore source from a checksum-verified, released arm64 IPA."""
import argparse
import datetime
import hashlib
import json
from pathlib import Path
import plistlib
import struct
import zipfile

ROOT = Path(__file__).resolve().parent.parent


def entitlements(binary):
    """Read the XML entitlement slot of an arm64 Mach-O code signature.

    This reads metadata, not signature validity. The installer re-signs the app at
    installation; the published SHA256SUMS is checked separately below.
    """
    def unpack(fmt, offset, end=None):
        if offset < 0 or offset + struct.calcsize(fmt) > (len(binary) if end is None else end):
            raise ValueError("truncated Mach-O signature")
        return struct.unpack_from(fmt, binary, offset)

    magic, cpu, _, _, count, commands_size, _, _ = unpack("<8I", 0)
    if magic != 0xFEEDFACF or cpu != 0x100000C:
        raise ValueError("expected a thin arm64 device executable")
    end = 32 + commands_size
    if end > len(binary) or count > commands_size // 8:
        raise ValueError("invalid Mach-O load commands")
    pos = 32
    for _ in range(count):
        command, size = unpack("<2I", pos, end)
        if size < 8 or pos + size > end:
            raise ValueError("invalid Mach-O load command")
        if command == 0x1D:  # LC_CODE_SIGNATURE
            if size < 16:
                raise ValueError("truncated code signature command")
            start, length = unpack("<2I", pos + 8, end)
            if start + length > len(binary):
                raise ValueError("truncated code signature")
            sig_end = start + length
            sig_magic, total, slots = unpack(">3I", start, sig_end)
            if sig_magic != 0xFADE0CC0 or total > length or total < 12:
                raise ValueError("invalid code signature container")
            sig_end = start + total
            if slots > (total - 12) // 8:
                raise ValueError("invalid code signature slots")
            for i in range(slots):
                kind, relative = unpack(">2I", start + 12 + i * 8, sig_end)
                if kind != 5:  # CSSLOT_ENTITLEMENTS
                    continue
                blob = start + relative
                blob_magic, blob_length = unpack(">2I", blob, sig_end)
                if blob_magic != 0xFADE7171 or not 8 <= blob_length <= 65536 or blob + blob_length > sig_end:
                    raise ValueError("invalid XML entitlement blob")
                result = plistlib.loads(binary[blob + 8:blob + blob_length])
                if not isinstance(result, dict):
                    raise ValueError("entitlements must be a dictionary")
                return sorted(result)
            raise ValueError("code signature has no XML entitlements")
        pos += size
    raise ValueError("executable has no code signature")


def ipa_metadata(ipa, checksums):
    digest = hashlib.sha256()
    with ipa.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    matches = [line.split()[0] for line in checksums.read_text().splitlines()
               if len(line.split()) == 2 and line.split()[1].lstrip("*") == ipa.name]
    if matches != [digest.hexdigest()]:
        raise ValueError("IPA does not match exactly one entry in SHA256SUMS")
    with zipfile.ZipFile(ipa) as archive:
        infos = [n for n in archive.namelist()
                 if n.startswith("Payload/") and n.endswith("/Info.plist")]
        if len(infos) != 1 or infos[0].count("/") != 2 or len(set(archive.namelist())) != len(archive.namelist()):
            raise ValueError("expected one app with no extensions or nested bundles")
        info_entry = archive.getinfo(infos[0])
        if info_entry.file_size > 1024 * 1024:
            raise ValueError("oversized Info.plist")
        info = plistlib.loads(archive.read(info_entry))
        executable = info["CFBundleExecutable"]
        if not executable or "/" in executable or executable in (".", ".."):
            raise ValueError("invalid executable name")
        entry = archive.getinfo(infos[0].rsplit("/", 1)[0] + "/" + executable)
        if entry.file_size > 256 * 1024 * 1024:
            raise ValueError("executable exceeds the metadata reader's 256 MiB limit")
        permissions = {
            "entitlements": entitlements(archive.read(entry)),
            "privacy": {k: v for k, v in info.items()
                        if k.startswith("NS") and k.endswith("UsageDescription")},
        }
    return info, permissions


def timestamp(value):
    parsed = datetime.datetime.fromisoformat(value.replace("Z", "+00:00"))
    return parsed.replace(tzinfo=parsed.tzinfo or datetime.timezone.utc)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ipa", type=Path)
    parser.add_argument("--checksums", type=Path, help="defaults to SHA256SUMS next to the IPA")
    parser.add_argument("--date", required=True, help="ISO 8601 release publication date")
    parser.add_argument("--notes", type=Path, help="UTF-8 release notes; preserve existing notes if omitted")
    parser.add_argument("--source", type=Path, default=ROOT / "website/static/altstore.json")
    parser.add_argument("--output", type=Path, help="defaults to updating --source in place")
    parser.add_argument("--check", action="store_true", help="verify the source is already up to date")
    args = parser.parse_args()
    try:
        date = timestamp(args.date)
        info, permissions = ipa_metadata(args.ipa, args.checksums or args.ipa.parent / "SHA256SUMS")
        source = json.loads(args.source.read_text())
        app, = source["apps"]
        if info["CFBundleIdentifier"] != app["bundleIdentifier"]:
            raise ValueError("IPA bundle identifier does not match the source")
        version, build = info["CFBundleShortVersionString"], info["CFBundleVersion"]
        if args.ipa.name != "ombrine-" + version + "-ios-unsigned.ipa":
            raise ValueError("IPA filename does not match its version")
        versions = app["versions"]
        key = lambda v: (v["version"], v["buildVersion"])
        previous = next((v for v in versions if key(v) == (version, build)), {})
        if versions and key(versions[0]) != (version, build) and date < timestamp(versions[0]["date"]):
            raise ValueError("refusing to promote an older release to the top of the source")
        entry = {
            "version": version, "buildVersion": build, "date": args.date,
            "localizedDescription": args.notes.read_text().strip() if args.notes else previous.get("localizedDescription", ""),
            "downloadURL": "https://github.com/ombrine/ombrine/releases/download/v" + version + "/" + args.ipa.name,
            "size": args.ipa.stat().st_size, "minOSVersion": info["MinimumOSVersion"],
        }
        app["versions"] = [entry] + [v for v in versions if key(v) != (version, build)]
        # The source must also cover permissions of retained older versions.
        old = app.get("appPermissions", {})
        permissions["entitlements"] = sorted(set(permissions["entitlements"]) | set(old.get("entitlements", [])))
        permissions["privacy"] = {**old.get("privacy", {}), **permissions["privacy"]}
        app["appPermissions"] = permissions
        if args.check:
            if source != json.loads(args.source.read_text()):
                raise ValueError("source metadata differs from the verified IPA")
        else:
            (args.output or args.source).write_text(json.dumps(source, indent=2, ensure_ascii=False) + "\n")
        print("AltStore metadata verified for " + version + " (" + build + ")")
    except (OSError, ValueError, KeyError, TypeError, zipfile.BadZipFile, struct.error) as error:
        parser.exit(1, "update-altstore: " + str(error) + "\n")


if __name__ == "__main__":
    main()
