import types
import unittest

from app.chirp_client import ChirpBridge, PlaceholderDataError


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

    async def test_placeholder_lookup_is_an_error_but_empty_lookup_is_not(self):
        # Sanitized decoded typeahead response from the live ams test log.
        placeholder = {"id": 0, "label": "", "count": 0, "type": "place"}
        bridge = self.make_bridge([{"items": [placeholder]}, {"items": []}])

        with self.assertRaises(PlaceholderDataError):
            await bridge.lookup("ams")
        empty = await bridge.lookup("unmatched")

        self.assertEqual(empty, {"places": [], "hashtags": [], "people": []})

    async def test_placeholder_posts_are_an_error(self):
        bridge = self.make_bridge([{"items": [{"id": 0, "text": ""}] * 5, "total": 0}])

        with self.assertRaises(PlaceholderDataError):
            await bridge.search_posts({"place_id": 120})

    async def test_zero_count_alone_is_not_a_placeholder(self):
        item = {"id": 7, "label": "@alice", "count": 0, "type": "user"}
        bridge = self.make_bridge([{"items": [item]}])

        self.assertEqual((await bridge.lookup("alice"))["people"], [item])

    async def test_valid_empty_search_preserves_zero_total(self):
        # Synthetic control for an upstream search with no matches.
        bridge = self.make_bridge([{"items": [], "total": 0, "next_cursor": None}])

        result = await bridge.search_posts({"q": "unmatched"})

        self.assertEqual(result["posts"], [])
        self.assertEqual(result["meta"]["total"], 0)
        self.assertEqual(result["pages_fetched"], 1)
        self.assertIsNone(result["next_cursor"])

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
