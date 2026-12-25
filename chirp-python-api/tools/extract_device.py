"""Save the device values from one of your own browser captures to .device.json.

Used only for the organiser-approved experiment. The output identifies your
machine, so it is git-ignored. Values are not printed.

Run from chirp-python-api:  python tools/extract_device.py <capture.har>
"""
import json
from pathlib import Path
import sys

OUTPUT = Path(__file__).resolve().parents[1] / ".device.json"

entries = json.loads(Path(sys.argv[1]).read_text(encoding="utf-8-sig"))["log"]["entries"]
bodies = [json.loads(e["request"]["postData"]["text"]) for e in entries
          if e["request"]["url"].endswith("/api/v1/validate")]
if not bodies:
    raise SystemExit("This capture has no /api/v1/validate request")
OUTPUT.write_text(json.dumps(bodies[0]["device"]), encoding="utf-8")
print(f"Wrote {OUTPUT.name} with fields: {', '.join(sorted(bodies[0]['device']))}")
