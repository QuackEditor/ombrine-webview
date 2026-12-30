"""Package an unpackable Chromium extension from the repository root."""
import json
import re
import sys
import zipfile
from pathlib import Path

module, version, output = sys.argv[1:]
demo = Path(__file__).parent
extension = demo / "extension"
manifest = json.loads((extension / "manifest.json").read_text(encoding="utf-8"))
# Chrome only accepts dotted integers. Keep prerelease labels in version_name.
match = re.fullmatch(r"(\d+\.\d+\.\d+)(?:[-+].*)?", version)
if not match or any(int(n) > 65535 for n in match[1].split(".")):
    sys.exit("Chromium requires a numeric major.minor.patch version")
manifest.update(version=match[1], version_name=version)
files = [Path("LICENSE"), Path("THIRD_PARTY_NOTICES.md"), Path(module),
         demo / "wasm_exec.js", *(extension / f for f in
         ("index.html", "style.css", "background.js", "launch.js")),
         *(Path("internal/brand/assets") / f"icon-{size}.png" for size in (48, 128))]
with zipfile.ZipFile(output, "w") as archive:
    # Fixed timestamps and modes, with no second compression of the gzip.
    archive.writestr(zipfile.ZipInfo("manifest.json"), json.dumps(manifest, indent=2) + "\n")
    for path in files:
        archive.writestr(zipfile.ZipInfo(path.name), path.read_bytes())
