"""Serve recorded Chirp responses. This module never opens a network connection."""
import base64
import json
from pathlib import Path
from typing import Any
from urllib.parse import parse_qs, urlsplit

import quickjs

from app.chirp_client import ChirpBridge
from app.config import Settings

DATA_FILE = Path(__file__).with_name("demo_data.json")


class NotRecordedError(Exception):
    """The demo has no recording for this request. It never invents a result."""


def recording_key(method: str, target: str, body: dict[str, Any] | None) -> str:
    url = urlsplit(target)
    params = {k: v[0] for k, v in parse_qs(url.query, keep_blank_values=True).items()}
    return f"{method} {url.path} {json.dumps(params if body is None else body, sort_keys=True)}"


def decoder_vm(decoder: dict[str, Any]) -> quickjs.Context:
    vm = quickjs.Context()
    vm.eval(f"var PL={json.dumps(decoder['schema'])}, PT={int(decoder['epoch'])};\n{decoder['functions']}")
    return vm


class ReplayBridge(ChirpBridge):
    """ChirpBridge with its network request replaced by a recording lookup."""

    def __init__(self, data_file: Path = DATA_FILE) -> None:
        super().__init__(Settings("offline-demo", "https://recorded.invalid", [], False, ""))
        data = json.loads(data_file.read_text(encoding="utf-8"))
        self._recordings = data["recordings"]
        # Each response needs the decoder from its own session: field numbers differ.
        self._decoders = [decoder_vm(d) for d in data["decoders"]]

    def available(self) -> dict[str, list[Any]]:
        requests = [(key.split(" ", 2)[0], json.loads(key.split(" ", 2)[2])) for key in self._recordings]
        return {
            "lookups": sorted(params["q"] for method, params in requests if method == "GET"),
            "searches": [body for method, body in requests if method == "POST" and "cursor" not in body],
        }

    async def _request(self, method: str, path_with_query: str, body: dict[str, Any] | None, proto_top: str) -> Any:
        recording = self._recordings.get(recording_key(method, path_with_query, body))
        if recording is None:
            raise NotRecordedError("This request is not in the recorded demo data")
        raw = list(base64.b64decode(recording["body"]))
        vm = self._decoders[recording["decoder"]]
        return json.loads(vm.eval(f"JSON.stringify(DEC(new Uint8Array({raw}), {proto_top!r}))"))

    async def search_posts(
        self, params: dict[str, Any], max_pages: int = 20, cursor: str | None = None
    ) -> dict[str, Any]:
        """Stop at the last recorded page, leaving next_cursor set to show more existed."""
        pages, current = 0, cursor
        while pages < max_pages:
            body = {**params, "cursor": current} if current else params
            if recording_key("POST", "/api/v1/search/posts", body) not in self._recordings:
                break
            pages += 1
            current = (await self._request("POST", "/api/v1/search/posts", body, "Resp")).get("next_cursor")
            if not current:
                break
        # With nothing recorded, one page is still requested so NotRecordedError is raised.
        return await super().search_posts(params, max_pages=max(pages, 1), cursor=cursor)
