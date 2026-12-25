import json
import os
import unittest
from unittest.mock import AsyncMock, patch

import httpx


class SearchTransportTests(unittest.IsolatedAsyncioTestCase):
    async def test_first_page_forwards_only_place_id(self):
        with patch.dict(os.environ, {"TESTER_KEY": "offline", "CHIRP_PROXIES": "", "CHIRP_DEBUG": "0"}):
            from app.main import app, bridge

        requests = []

        def capture(request):
            requests.append(request)
            return httpx.Response(200, json={"items": [], "next_cursor": "second-page"})

        upstream = httpx.AsyncClient(
            base_url="https://upstream.invalid", transport=httpx.MockTransport(capture)
        )
        with (
            patch.object(bridge, "ensure_session", new_callable=AsyncMock),
            patch.object(bridge, "_signed_headers", return_value={}),
            patch.object(bridge, "_headers", return_value={}),
            patch.object(bridge, "_client", return_value=upstream),
        ):
            async with httpx.AsyncClient(
                transport=httpx.ASGITransport(app=app), base_url="http://wrapper.test"
            ) as api:
                response = await api.post("/v1/search", json={"place_id": 120, "max_pages": 1})

        self.assertEqual(response.status_code, 200)
        self.assertEqual(response.json()["pages_fetched"], 1)
        self.assertEqual(len(requests), 1)
        request = requests[0]
        self.assertEqual(request.method, "POST")
        self.assertEqual(request.url.raw_path, b"/api/v1/search/posts")
        self.assertEqual(request.headers["content-type"], "application/json")
        self.assertEqual(json.loads(request.content), {"place_id": 120})
