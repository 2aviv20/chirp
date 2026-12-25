"""Exercise the offline demo in its own process, as a reviewer without a key would."""
import json
import os
from pathlib import Path
import subprocess
import sys
import unittest

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = """
import asyncio, json, socket, httpx
def blocked(*args, **kwargs): raise AssertionError("network access attempted")
from app.demo import app
from app import main
socket.getaddrinfo = blocked
async def run():
    out = {"key": main.settings.tester_key, "proxies": len(main.settings.proxies)}
    async with httpx.AsyncClient(transport=httpx.ASGITransport(app=app), base_url="http://demo") as api:
        for name, method, url, body in [
            ("demo", "GET", "/demo", None),
            ("lookup", "GET", "/v1/lookup?q=new%20york", None),
            ("search", "POST", "/v1/search", {"place_id": 140}),
            ("tag_lookup", "GET", "/v1/lookup?q=sunri", None),
            ("tag_search", "POST", "/v1/search", {"hashtag_id": 42798}),
            ("text_lookup", "GET", "/v1/lookup?q=smooth%20early%20moment", None),
            ("text_search", "POST", "/v1/search", {"q": "smooth early moment"}),
            ("one_page", "POST", "/v1/search", {"place_id": 140, "max_pages": 1}),
            ("empty", "POST", "/v1/search", {"q": "classic_travel120"}),
            ("unknown_lookup", "GET", "/v1/lookup?q=atlantis", None),
            ("unknown_search", "POST", "/v1/search", {"place_id": 999999}),
        ]:
            r = await api.request(method, url, json=body)
            out[name] = [r.status_code, r.headers.get("x-chirp-data"), r.json()]
    print("RESULT" + json.dumps(out))
asyncio.run(run())
"""


class DemoTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        env = {k: v for k, v in os.environ.items() if k != "TESTER_KEY" and not k.startswith("CHIRP_")}
        env.update(PYTHONPATH=str(ROOT), PYTHONIOENCODING="utf-8")
        done = subprocess.run([sys.executable, "-W", "ignore", "-c", SCRIPT], cwd=ROOT, env=env,
                              capture_output=True, text=True, encoding="utf-8", timeout=60)
        if done.returncode:
            raise AssertionError(done.stderr)
        line = next(line for line in done.stdout.splitlines() if line.startswith("RESULT"))
        cls.result = json.loads(line[len("RESULT"):])

    def test_uses_no_real_credentials_and_marks_every_response(self):
        self.assertEqual((self.result["key"], self.result["proxies"]), ("offline-demo", 0))
        for name, value in self.result.items():
            if isinstance(value, list):
                self.assertEqual(value[1], "recorded", name)

    def test_lookup_then_paginated_search(self):
        place = self.result["lookup"][2]["results"]["places"][0]
        self.assertEqual((place["id"], place["label"]), (140, "New York"))
        search = self.result["search"][2]
        self.assertEqual((search["pages_fetched"], len(search["posts"])), (3, 60))
        self.assertEqual(len({post["id"] for post in search["posts"]}), 60)
        self.assertTrue(search["next_cursor"], "The recording ends before the real results do")
        self.assertEqual(len(self.result["one_page"][2]["posts"]), 20)

    def test_hashtag_lookup_then_paginated_search(self):
        tag = self.result["tag_lookup"][2]["results"]["hashtags"][0]
        self.assertEqual((tag["id"], tag["label"]), (42798, "#sunrise"))
        search = self.result["tag_search"][2]
        self.assertEqual(search["pages_fetched"], 3)
        self.assertEqual(len({post["id"] for post in search["posts"]}), 60)
        self.assertTrue(all("sunrise" in post["hashtags"] for post in search["posts"]))
        self.assertEqual(search["meta"]["total"], tag["count"])

    def test_free_text_search_works_without_a_matching_suggestion(self):
        status, _, lookup = self.result["text_lookup"]
        self.assertEqual((status, lookup["results"]), (200, {"places": [], "hashtags": [], "people": []}))
        search = self.result["text_search"][2]
        self.assertEqual((len(search["posts"]), search["meta"]["total"]), (20, 61))
        for post in search["posts"]:
            for word in ("smooth", "early", "moment"):
                self.assertIn(word, post["text"].lower())

    def test_real_empty_result_differs_from_unrecorded_request(self):
        status, _, body = self.result["empty"]
        self.assertEqual((status, body["posts"], body["meta"]["total"]), (200, [], 0))
        for name in ("unknown_lookup", "unknown_search"):
            self.assertEqual((self.result[name][0], self.result[name][2]["error"]), (404, "not_recorded"))


if __name__ == "__main__":
    unittest.main()
