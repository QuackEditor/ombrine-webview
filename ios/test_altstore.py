"""Host tests for the IPA metadata reader (no Xcode or network needed)."""
import hashlib
import importlib.util
from pathlib import Path
import plistlib
import struct
import tempfile
import unittest
import zipfile

spec = importlib.util.spec_from_file_location("update_altstore", Path(__file__).with_name("update-altstore.py"))
metadata = importlib.util.module_from_spec(spec)
spec.loader.exec_module(metadata)


def executable():
    xml = plistlib.dumps({"get-task-allow": True})
    blob = struct.pack(">2I", 0xFADE7171, 8 + len(xml)) + xml
    signature = struct.pack(">5I", 0xFADE0CC0, 20 + len(blob), 1, 5, 20) + blob
    header = struct.pack("<8I", 0xFEEDFACF, 0x100000C, 0, 2, 1, 16, 0, 0)
    return header + struct.pack("<4I", 0x1D, 16, 48, len(signature)) + signature


class AltStoreTests(unittest.TestCase):
    def setUp(self):
        self.directory = Path(tempfile.mkdtemp(prefix="ombrine-altstore-test-"))

    def fixture(self, path, nested=False):
        ipa = path / "ombrine-0.5.0-ios-unsigned.ipa"
        info = {
            "CFBundleIdentifier": "org.ombrine.browser", "CFBundleExecutable": "Ombrine",
            "CFBundleShortVersionString": "0.5.0", "CFBundleVersion": "500",
            "MinimumOSVersion": "15.0", "NSLocationWhenInUseUsageDescription": "Location with consent",
        }
        with zipfile.ZipFile(ipa, "w") as archive:
            archive.writestr("Payload/Ombrine.app/Info.plist", plistlib.dumps(info))
            archive.writestr("Payload/Ombrine.app/Ombrine", executable())
            if nested:
                archive.writestr("Payload/Ombrine.app/PlugIns/Example.appex/Info.plist", plistlib.dumps(info))
        sums = path / "SHA256SUMS"
        sums.write_text(hashlib.sha256(ipa.read_bytes()).hexdigest() + "  " + ipa.name + "\n")
        return ipa, sums

    def test_reads_actual_bundle_values_and_signed_permissions(self):
        ipa, sums = self.fixture(self.directory)
        info, permissions = metadata.ipa_metadata(ipa, sums)
        self.assertEqual(info["CFBundleVersion"], "500")
        self.assertEqual(permissions, {
            "entitlements": ["get-task-allow"],
            "privacy": {"NSLocationWhenInUseUsageDescription": "Location with consent"},
        })

    def test_rejects_wrong_checksum(self):
        ipa, sums = self.fixture(self.directory)
        sums.write_text("0" * 64 + "  " + ipa.name + "\n")
        with self.assertRaisesRegex(ValueError, "SHA256SUMS"):
            metadata.ipa_metadata(ipa, sums)

    def test_rejects_unaccounted_extension(self):
        ipa, sums = self.fixture(self.directory, nested=True)
        with self.assertRaisesRegex(ValueError, "nested bundles"):
            metadata.ipa_metadata(ipa, sums)

    def test_rejects_truncated_signature_and_bad_slot(self):
        with self.assertRaises(ValueError):
            metadata.entitlements(executable()[:-1])
        binary = bytearray(executable())
        struct.pack_into(">I", binary, 48 + 16, 0xFFFFFFFF)
        with self.assertRaises(ValueError):
            metadata.entitlements(binary)


if __name__ == "__main__":
    unittest.main()
