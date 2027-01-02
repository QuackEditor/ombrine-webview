"""Pack the standalone release page from the repository root."""
import base64
import html
import sys
from pathlib import Path
from string import Template

module, output = map(Path, sys.argv[1:])
demo = Path(__file__).parent
runtime = (demo / "wasm_exec.js").read_text(encoding="utf-8")
if "</script" in runtime.lower():
    sys.exit("wasm_exec.js contains a closing script tag")
notices = "\n\n".join(Path(f).read_text(encoding="utf-8")
                      for f in ("LICENSE", "THIRD_PARTY_NOTICES.md"))
template = Template((demo / "standalone.html").read_text(encoding="utf-8"))
page = template.substitute(runtime=runtime, notices=html.escape(notices),
                           payload=base64.b64encode(module.read_bytes()).decode("ascii"))
output.write_bytes(page.encode("utf-8"))
