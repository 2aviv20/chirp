"""Replay the New York browser capture through the FastAPI routes, fully offline.

The capture is git-ignored, so the test is skipped where the file is absent.
Session, signing and header code is patched out: only response handling is tested.
"""
import base64
import json
import os
from pathlib import Path
import re
import unittest
from unittest.mock import AsyncMock, patch
from urllib.parse import parse_qs, urlsplit

import httpx
import quickjs


HAR = (Path(__file__).resolve().parents[2] / "network_har"
       / "chirp.clerix.io_main_search_new_york_2.har")
LOOKUP_PATH = "/api/v1/typeahead"
SEARCH_PATH = "/api/v1/search/posts"
RECORDED_QUERIES = ["n", "ne", "new", "new", "new y", "new yo"]
BUCKETS = {"place": "places", "hashtag": "hashtags", "tag": "hashtags",
           "user": "people", "person": "people"}


def session_of(entry):
    return next((h["value"] for h in entry["request"]["headers"]
                 if h["name"].lower() == "x-session"), None)


def body_of(entry):
    content = entry["response"]["content"]
    if content.get("encoding") != "base64":
        raise AssertionError("Expected a base64 Protobuf body in the capture")
    return base64.b64decode(content["text"], validate=True)


def decoder_vm(boot):
    """Load only the schema, timestamp offset and decoder from the boot script."""
    parts = re.search(
        r"var PL=(\{[^\n]+?\}),PK=[^\n]+?,PT=(-?\d+);\s*"
        r"(function DM\(.*?function DEC\(b,top\)\{return DM\(b,0,b.length,top\)\})",
        boot, re.S,
    )
    if parts is None:
        raise AssertionError("Unexpected decoder layout in the captured boot")
    schema, epoch, functions = parts.groups()
    vm = quickjs.Context()
    vm.eval(f"var PL={json.dumps(json.loads(schema))}, PT={int(epoch)};\n{functions}")
    vm.eval("globalThis.__chirp = {decode: DEC}")
    return vm


def grouped(items):
    """Expected /v1/lookup output, built independently from the decoded items."""
    result = {"places": [], "hashtags": [], "people": []}
    for item in items:
        result.setdefault(BUCKETS.get(item["type"], "other"), []).append(
            {key: item[key] for key in ("id", "label", "type", "count")})
    return result


def new_york_id(items):
    return next((item["id"] for item in items
                 if item["type"] == "place" and item["label"] == "New York" and item["id"]), None)


@unittest.skipUnless(HAR.exists(), f"Local capture not available: {HAR.name}")
class NewYorkReplayTests(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        entries = json.loads(HAR.read_text(encoding="utf-8-sig"))["log"]["entries"]
        by_path = {}
        for entry in entries:
            by_path.setdefault(urlsplit(entry["request"]["url"]).path, []).append(entry)

        boots = by_path.get("/api/v1/boot", [])
        self.lookups = by_path.get(LOOKUP_PATH, [])
        self.searches = by_path.get(SEARCH_PATH, [])
        self.assertEqual(len(boots), 1, "The matching decoder is ambiguous or missing")
        self.assertEqual(len(self.searches), 1)
        self.assertEqual(
            [parse_qs(urlsplit(e["request"]["url"]).query)["q"][0] for e in self.lookups],
            RECORDED_QUERIES,
        )
        # A boot decodes only its own session's responses. assertTrue keeps tokens out of output.
        token = session_of(boots[0])
        self.assertTrue(
            token and all(session_of(e) == token for e in self.lookups + self.searches),
            "Captured responses do not belong to the captured boot's session",
        )
        boot = boots[0]["response"]["content"]["text"]
        self.direct_vm, self.wrapper_vm = decoder_vm(boot), decoder_vm(boot)

    def direct(self, raw, top):
        return json.loads(self.direct_vm.eval(
            f"JSON.stringify(DEC(new Uint8Array({list(raw)}), {top!r}))"))

    async def test_recorded_new_york_flow(self):
        with patch.dict(os.environ, {"TESTER_KEY": "offline", "CHIRP_PROXIES": "", "CHIRP_DEBUG": "0"}):
            from app.main import app, bridge

        pending = self.lookups + self.searches
        sent = []

        def replay(request):
            self.assertLess(len(sent), len(pending), "Wrapper sent an unrecorded request")
            entry = pending[len(sent)]
            sent.append(request)
            recorded = urlsplit(entry["request"]["url"])
            self.assertEqual(request.method, entry["request"]["method"])
            self.assertEqual(request.url.path, recorded.path)
            self.assertEqual(parse_qs(request.url.query.decode()), parse_qs(recorded.query))
            return httpx.Response(
                entry["response"]["status"], content=body_of(entry),
                headers={"Content-Type": entry["response"]["content"]["mimeType"]},
            )

        rows = []
        try:
            async with httpx.AsyncClient(
                transport=httpx.ASGITransport(app=app), base_url="http://wrapper.test"
            ) as api:
                with (
                    patch.object(bridge, "_js", self.wrapper_vm),
                    patch.object(bridge, "ensure_session", new_callable=AsyncMock),
                    patch.object(bridge, "_signed_headers", return_value={}),
                    patch.object(bridge, "_headers", return_value={}),
                    # A fresh client per call, because the wrapper closes each one.
                    patch.object(bridge, "_client", side_effect=lambda proxy: httpx.AsyncClient(
                        transport=httpx.MockTransport(replay), base_url="https://upstream.invalid")),
                ):
                    await self.check_flow(api, sent, rows)
        finally:
            print("\nquery    | bytes | items | New York ID | wrapper == direct")
            for query, size, count, place_id, agrees in rows:
                print(f"{query:<8} | {size:>5} | {count:>5} | {place_id!s:>11} | {agrees}")

    async def check_flow(self, api, sent, rows):
        for index, (query, entry) in enumerate(zip(RECORDED_QUERIES, self.lookups), start=1):
            raw = body_of(entry)
            items = self.direct(raw, "TA")["items"]
            response = await api.get("/v1/lookup", params={"q": query})
            self.assertEqual(response.status_code, 200)
            results = response.json()["results"]
            agrees = results == grouped(items)
            rows.append((query, len(raw), len(items), new_york_id(results["places"]), agrees))
            self.assertTrue(agrees, f"First divergence: lookup {index} ({query!r})")

        first, second = (body_of(e) for q, e in zip(RECORDED_QUERIES, self.lookups) if q == "new")
        self.assertEqual(first, second, "The two recorded 'new' bodies differ")
        self.assertEqual(next((row[0] for row in rows if row[3]), None), "n",
                         "Unexpected earliest prefix suggesting New York")

        # The ID comes only from the wrapper's final lookup. There is no fallback.
        place_id = new_york_id(results["places"])
        self.assertIsNotNone(place_id, "Final lookup has no populated New York place")

        response = await api.post("/v1/search", json={"place_id": place_id, "max_pages": 1})
        self.assertEqual(response.status_code, 200)
        recorded_body = json.loads(self.searches[0]["request"]["postData"]["text"])
        self.assertEqual(recorded_body, {"place_id": 140})
        self.assertEqual(json.loads(sent[-1].content), recorded_body,
                         "First divergence: outgoing search body")

        raw = body_of(self.searches[0])
        direct, result = self.direct(raw, "Resp"), response.json()
        agrees = (
            [(p["id"], p["text"]) for p in result["posts"]]
            == [(p["id"], p["text"]) for p in direct["items"]]
            and result["next_cursor"] == direct["next_cursor"]
        )
        rows.append(("(search)", len(raw), len(direct["items"]), place_id, agrees))
        self.assertTrue(direct["items"], "Captured search response has no posts")
        self.assertTrue(all(p["id"] and p["text"] for p in direct["items"]))
        self.assertTrue(direct["next_cursor"])
        self.assertTrue(agrees, "First divergence: search posts or next_cursor")
        self.assertEqual(result["pages_fetched"], 1)
        self.assertEqual(len(sent), len(RECORDED_QUERIES) + 1)


if __name__ == "__main__":
    unittest.main()
