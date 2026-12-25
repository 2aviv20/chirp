"""Build app/demo_data.json from the git-ignored browser captures.

Only response bodies, the query they answer and the matching Protobuf schema are
kept. Headers, keys, session tokens and the rest of the boot script are dropped,
and the build fails if any captured credential still appears in the output.

Run from chirp-python-api:  python tools/build_demo_data.py
"""
import base64
import json
from pathlib import Path
import re
import sys
from urllib.parse import parse_qs, urlsplit

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))
from app.replay import decoder_vm, recording_key  # noqa: E402

CAPTURES = ROOT.parent / "network_har"
OUTPUT = ROOT / "app" / "demo_data.json"
TOPS = {"/api/v1/typeahead": "TA", "/api/v1/search/posts": "Resp"}
CREDENTIAL_HEADERS = {"x-tester", "x-session", "x-sig", "x-edge-key", "cookie", "authorization"}
DECODER = re.compile(
    r"var PL=(\{[^\n]+?\}),PK=[^\n]+?,PT=(-?\d+);\s*"
    r"(function DM\(.*?function DEC\(b,top\)\{return DM\(b,0,b.length,top\)\})", re.S)


def usable(data, top, encoded):
    """A response read with the wrong schema comes out blank, so reject blanks."""
    if not encoded:
        return top == "TA"  # A lookup without matches is a zero-byte message.
    items, text = data["items"], "label" if top == "TA" else "text"
    if items:
        return all(item.get("id") and item.get(text) for item in items)
    return top == "Resp" and data.get("total") == 0 and bool(data.get("request_id"))


def main():
    boots, exchanges, credentials = {}, [], set()
    # The paginated capture goes first so its pages form one unbroken chain.
    for path in sorted(CAPTURES.glob("*.har"), key=lambda p: ("load_more" not in p.name, p.name)):
        for entry in json.loads(path.read_text(encoding="utf-8-sig"))["log"]["entries"]:
            request, url = entry["request"], urlsplit(entry["request"]["url"])
            headers = {h["name"].lower(): h["value"] for h in request["headers"]}
            credentials |= {v for k, v in headers.items() if k in CREDENTIAL_HEADERS}
            credentials |= set(parse_qs(url.query).get("t", []))
            content, session = entry["response"]["content"], headers.get("x-session")
            if url.path == "/api/v1/session" and content.get("text"):
                credentials.add(json.loads(content["text"]).get("token", ""))
            if url.path == "/api/v1/boot" and (match := DECODER.search(content.get("text") or "")):
                boot = {"schema": json.loads(match[1]), "epoch": int(match[2]), "functions": match[3]}
                boots.setdefault(session, [])
                if boot not in boots[session]:
                    boots[session].append(boot)
            if (url.path in TOPS and entry["response"]["status"] == 200
                    and "protobuf" in content.get("mimeType", "")
                    and (content.get("encoding") == "base64" or content.get("size") == 0)):
                body = json.loads(request["postData"]["text"]) if request["method"] == "POST" else None
                exchanges.append((path.name, session, request["method"], url, body, content.get("text") or ""))

    decoders, recordings, skipped = [], {}, []
    for name, session, method, url, body, encoded in exchanges:
        target = url.path + (f"?{url.query}" if url.query else "")
        key, top = recording_key(method, target, body), TOPS[url.path]
        if key in recordings:
            continue
        for boot in boots.get(session, []):
            data = json.loads(decoder_vm(boot).eval(
                f"JSON.stringify(DEC(new Uint8Array({list(base64.b64decode(encoded))}), {top!r}))"))
            if usable(data, top, encoded):
                if boot not in decoders:
                    decoders.append(boot)
                recordings[key] = {"decoder": decoders.index(boot), "body": encoded}
                break
        else:
            skipped.append(f"{name}: {key}")

    output = json.dumps({"decoders": decoders, "recordings": recordings}, indent=1)
    readable = output + "".join(base64.b64decode(r["body"]).decode("latin-1") for r in recordings.values())
    if any(len(value) > 5 and value in readable for value in credentials):
        raise SystemExit("Refusing to write: a captured credential appears in the output")
    OUTPUT.write_text(output + "\n", encoding="utf-8", newline="\n")
    print(f"{len(recordings)} recordings, {len(decoders)} decoders, {OUTPUT.stat().st_size} bytes")
    for key in recordings:
        print("  kept   ", key[:110])
    for line in skipped:
        print("  skipped", line[:150])


if __name__ == "__main__":
    main()
