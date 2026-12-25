"""Offline tests for retries, proxy selection, error mapping and logging."""
import json
import os
import tempfile
import time
import unittest
from unittest.mock import AsyncMock, patch

import httpx

from app.chirp_client import ChirpBridge
from app.config import ProxyEntry, Settings
from app.proxy_pool import ProxyPool


PROXIES = [ProxyEntry(host=f"p{i}.invalid", port=1, username="u", password="p") for i in (1, 2, 3)]


class RetryTests(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        sleeper = patch("app.chirp_client.asyncio.sleep", new_callable=AsyncMock)
        self.sleep = sleeper.start()
        self.addCleanup(sleeper.stop)

    def make_bridge(self, handler, proxies=PROXIES, session=True):
        """handler(proxy_host, request) returns a response or raises."""
        bridge = ChirpBridge(Settings("offline", "https://upstream.invalid", list(proxies), False, ""))
        bridge._signed_headers = lambda *args: {}
        self.used = []

        def client(proxy):
            host = proxy.host if proxy else "DIRECT"
            self.used.append(host)
            return httpx.AsyncClient(
                base_url="https://upstream.invalid",
                transport=httpx.MockTransport(lambda request: handler(host, request)),
            )

        bridge._client = client
        if session:
            self.start_session(bridge, bridge.pool.next_proxy())
        return bridge

    @staticmethod
    def start_session(bridge, proxy):
        bridge._session_token, bridge._vm_ready = "token", True
        bridge._valid_until = time.time() + 999
        bridge._active_proxy = proxy

    async def test_exhausted_retries_raise_and_never_go_direct(self):
        for status in (429, 500):
            with self.subTest(status=status):
                bridge = self.make_bridge(lambda host, request: httpx.Response(status))
                for _ in range(2):
                    with self.assertRaises(httpx.HTTPStatusError) as caught:
                        await bridge.search_posts({"q": "x"})
                    self.assertEqual(caught.exception.response.status_code, status)
                self.assertEqual(len(self.used), 6)
                self.assertEqual(set(self.used[:3]), {p.host for p in PROXIES})
                self.assertNotIn("DIRECT", self.used)

    async def test_no_configured_proxies_still_connects_directly(self):
        bridge = self.make_bridge(lambda host, request: httpx.Response(200, json={"items": []}), proxies=[])
        await bridge.lookup("x")
        self.assertEqual(self.used, ["DIRECT"])

    async def test_rejected_request_is_not_retried(self):
        bridge = self.make_bridge(lambda host, request: httpx.Response(400))
        with self.assertRaises(httpx.HTTPStatusError):
            await bridge.lookup("x")
        self.assertEqual(len(self.used), 1)
        self.assertEqual(bridge.pool._cooldown_until, {})

    async def test_dead_proxy_during_session_setup_fails_over(self):
        boot = """(function(){return {
            edge: "", pow: function(){return 1}, device: function(){return {}},
            proof: function(){return "p"}
        }})()"""
        replies = {
            "/api/v1/session": httpx.Response(201, json={"token": "token"}),
            "/api/v1/boot": httpx.Response(200, text=boot),
            "/api/v1/challenge": httpx.Response(200, json={"nonce": "n", "bits": 1}),
            "/api/v1/validate": httpx.Response(200, json={"ttlMs": 150000}),
            "/api/v1/typeahead": httpx.Response(200, json={"items": []}),
        }

        def handler(host, request):
            if host == "p1.invalid":
                raise httpx.ConnectError("dead proxy", request=request)
            return replies[request.url.path]

        bridge = self.make_bridge(handler, session=False)
        await bridge.lookup("x")
        self.assertEqual(self.used, ["p1.invalid", "p2.invalid", "p2.invalid"])
        self.assertIn(PROXIES[0].url, bridge.pool._cooldown_until)

    async def test_recorded_device_is_sent_only_when_enabled(self):
        boot = """(function(){return {
            edge: "", pow: function(){return 1}, device: function(){return {tz: "mock"}},
            proof: function(nonce, pow, device){return device.tz},
            sign: function(){return "s"}
        }})()"""
        with tempfile.TemporaryDirectory() as folder:
            path = os.path.join(folder, "device.json")
            with open(path, "w", encoding="utf-8") as handle:
                json.dump({"tz": "recorded"}, handle)
            for device_file, expected in (("", "mock"), (path, "recorded")):
                with self.subTest(expected=expected):
                    sent = []

                    def handler(request):
                        if request.url.path == "/api/v1/validate":
                            sent.append(json.loads(request.content))
                        return {
                            "/api/v1/session": httpx.Response(201, json={"token": "token"}),
                            "/api/v1/boot": httpx.Response(200, text=boot),
                            "/api/v1/challenge": httpx.Response(200, json={"nonce": "n", "bits": 1}),
                            "/api/v1/validate": httpx.Response(200, json={"ttlMs": 150000}),
                        }[request.url.path]

                    bridge = ChirpBridge(Settings(
                        "offline", "https://upstream.invalid", [], False, "", device_file))
                    bridge._client = lambda proxy: httpx.AsyncClient(
                        base_url="https://upstream.invalid", transport=httpx.MockTransport(handler))
                    await bridge.ensure_session()
                    self.assertEqual((sent[0]["device"], sent[0]["proof"]), ({"tz": expected}, expected))

    async def test_expired_session_is_recreated_and_its_proxy_used(self):
        replies = iter([httpx.Response(401), httpx.Response(200, json={"items": []})])
        bridge = self.make_bridge(lambda host, request: next(replies))

        async def ensure_session():
            if not bridge._session_token:
                self.start_session(bridge, PROXIES[2])

        bridge.ensure_session = ensure_session
        await bridge.lookup("x")
        self.assertEqual(self.used, ["p1.invalid", "p3.invalid"])

    async def test_response_content_is_logged_only_in_debug(self):
        for debug in ("0", "1"):
            with self.subTest(debug=debug), patch.dict(os.environ, {"CHIRP_DEBUG": debug}):
                bridge = self.make_bridge(lambda host, request: httpx.Response(
                    200, content=b"x", headers={"content-type": "application/x-protobuf"}))
                bridge._js.eval("globalThis.__chirp = {decode: function(){return {secret: 'BODY'}}}")
                with patch("app.chirp_client.logger.info") as log:
                    await bridge._request("GET", "/x", None, "TA")
                self.assertEqual("BODY" in str(log.call_args_list), debug == "1")

    async def test_api_reports_rate_limits_and_placeholders(self):
        with patch.dict(os.environ, {"TESTER_KEY": "offline", "CHIRP_PROXIES": "", "CHIRP_DEBUG": "0"}):
            from app import main

        blank = {"items": [{"id": 0, "label": "", "count": 0, "type": "place"}]}
        for reply, status, error in (
            (httpx.Response(429), 429, "upstream_http_error"),
            (httpx.Response(200, json=blank), 502, "upstream_placeholder_data"),
        ):
            with self.subTest(error=error):
                bridge = self.make_bridge(lambda host, request: reply)
                with patch.object(main, "bridge", bridge):
                    async with httpx.AsyncClient(
                        transport=httpx.ASGITransport(app=main.app), base_url="http://wrapper.test"
                    ) as api:
                        response = await api.get("/v1/lookup", params={"q": "x"})
                self.assertEqual((response.status_code, response.json()["error"]), (status, error))


class ProxyPoolTests(unittest.TestCase):
    def test_all_cooling_down_uses_the_first_to_recover(self):
        pool = ProxyPool(list(PROXIES))
        for proxy, seconds in zip(PROXIES, (60, 10, 30)):
            pool.penalize(proxy, seconds)
        self.assertEqual(pool.next_proxy(), PROXIES[1])


if __name__ == "__main__":
    unittest.main()
