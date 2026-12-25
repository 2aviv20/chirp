"""Replay the Amsterdam HAR's first place-search response, entirely in memory."""
import base64
import json
import os
from pathlib import Path
import re
import unittest
from unittest.mock import AsyncMock, patch
from urllib.parse import urlsplit

import httpx
import quickjs


class SearchProtobufTests(unittest.IsolatedAsyncioTestCase):
    async def test_amsterdam_page_matches_direct_decode(self):
        har = (Path(__file__).resolve().parents[2] / "network_har"
               / "chirp.clerix.io_main_amsterdam_2.har")
        if not har.exists():
            self.skipTest(f"Local capture not available: {har.name}")
        entries = json.loads(har.read_text(encoding="utf-8-sig"))["log"]["entries"]
        boot = None
        for entry in entries:
            request = entry["request"]
            path = urlsplit(request["url"]).path
            content = entry["response"]["content"]
            if path == "/api/v1/boot" and entry["response"]["status"] == 200:
                boot = content["text"]
            if (path == "/api/v1/search/posts" and request["method"] == "POST"
                    and json.loads(request["postData"]["text"]) == {"place_id": 120}):
                break
        else:
            self.fail("Amsterdam first-page response missing from HAR")
        self.assertEqual(entry["response"]["status"], 200)
        self.assertEqual(content["encoding"], "base64")
        self.assertIn("protobuf", content["mimeType"])
        raw = base64.b64decode(content["text"], validate=True)
        self.assertIsNotNone(boot)
        # Extract only the capture's schema, timestamp offset and response decoder.
        parts = re.search(
            r"var PL=(\{[^\n]+?\}),PK=[^\n]+?,PT=(-?\d+);\s*"
            r"(function DM\(.*?function DEC\(b,top\)\{return DM\(b,0,b.length,top\)\})",
            boot, re.S,
        )
        self.assertIsNotNone(parts, "Unexpected decoder layout in the fixture")
        schema, epoch, functions = parts.groups()
        vm = quickjs.Context()
        vm.eval(f"var PL={json.dumps(json.loads(schema))}, PT={int(epoch)};\n{functions}")
        direct = json.loads(vm.eval(
            f"JSON.stringify(DEC(new Uint8Array({list(raw)}), 'Resp'))"
        ))
        self.assertEqual(len(direct["items"]), 20)
        self.assertTrue(all(row["id"] and row["text"] for row in direct["items"]))
        self.assertTrue(direct["next_cursor"])
        vm.eval("globalThis.__chirp = {decode: DEC}")

        with patch.dict(os.environ, {"TESTER_KEY": "offline", "CHIRP_PROXIES": "", "CHIRP_DEBUG": "0"}):
            from app.main import app, bridge

        def replay(request):
            self.assertEqual(request.url.raw_path, b"/api/v1/search/posts")
            self.assertEqual(request.method, "POST")
            self.assertEqual(json.loads(request.content), {"place_id": 120})
            return httpx.Response(200, content=raw, headers={"Content-Type": content["mimeType"]})

        async with httpx.AsyncClient(
            transport=httpx.ASGITransport(app=app), base_url="http://wrapper.test"
        ) as api:
            with (
                patch.object(bridge, "_js", vm),
                patch.object(bridge, "ensure_session", new_callable=AsyncMock),
                patch.object(bridge, "_signed_headers", return_value={}),
                patch.object(bridge, "_headers", return_value={}),
                patch.object(bridge, "_client", return_value=httpx.AsyncClient(
                    transport=httpx.MockTransport(replay), base_url="https://upstream.invalid"
                )) as transport_factory,
            ):
                response = await api.post("/v1/search", json={"place_id": 120, "max_pages": 1})
        transport_factory.assert_called_once()
        self.assertEqual(response.status_code, 200)
        result = response.json()
        self.assertEqual(result["pages_fetched"], 1)
        for field in ("id", "text"):
            self.assertEqual([row[field] for row in result["posts"]],
                             [row[field] for row in direct["items"]])
        self.assertEqual(result["next_cursor"], direct["next_cursor"])
