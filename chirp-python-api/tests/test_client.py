import types
import unittest

from app.chirp_client import ChirpBridge


class NoWaitLimiter:
    async def acquire(self):
        return None


class ChirpBridgeTests(unittest.IsolatedAsyncioTestCase):
    def make_bridge(self, responses):
        bridge = ChirpBridge.__new__(ChirpBridge)
        bridge.lookup_limiter = NoWaitLimiter()
        bridge.search_limiter = NoWaitLimiter()
        queue = iter(responses)

        async def fake_request(self, method, path, body, proto_top):
            return next(queue)

        bridge._request = types.MethodType(fake_request, bridge)
        return bridge

    async def test_lookup_groups_all_supported_types(self):
        bridge = self.make_bridge([
            {
                "items": [
                    {"id": 1, "label": "Amsterdam", "type": "place", "count": 3},
                    {"id": 2, "label": "#travel", "type": "hashtag", "count": 4},
                    {"id": 3, "label": "@alice", "type": "user", "count": 0},
                ]
            }
        ])

        result = await bridge.lookup("amsterdam")

        self.assertEqual(result["places"][0]["id"], 1)
        self.assertEqual(result["hashtags"][0]["id"], 2)
        self.assertEqual(result["people"][0]["id"], 3)

    async def test_search_pages_until_cursor_is_exhausted(self):
        bridge = self.make_bridge([
            {
                "items": [{"id": 10, "text": "first", "author": {}, "place": None}],
                "next_cursor": "page-2",
                "total": 2,
            },
            {
                "items": [{"id": 11, "text": "second", "author": {}, "place": None}],
                "next_cursor": None,
                "total": 2,
            },
        ])

        result = await bridge.search_posts({"place_id": 120}, max_pages=10)

        self.assertEqual([post["id"] for post in result["posts"]], [10, 11])
        self.assertEqual(result["pages_fetched"], 2)
        self.assertIsNone(result["next_cursor"])


if __name__ == "__main__":
    unittest.main()
