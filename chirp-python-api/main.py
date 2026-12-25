import asyncio
import os
import time
from dataclasses import dataclass
from typing import Any

import httpx
import quickjs  # pip install quickjs (runs the boot VM without a full browser)


@dataclass
class SessionState:
    token: str | None = None
    seq: int = 0
    valid_until: float = 0.0
    vm_ready: bool = False


class ChirpClient:
    def __init__(
        self,
        tester_key: str,
        base_url: str = "https://chirp.clerix.io",
        proxy_url: str | None = None,
        user_agent: str = (
            "Mozilla/5.0 (Windows NT 10.0; Win64; x64) "
            "AppleWebKit/537.36 (KHTML, like Gecko) "
            "Chrome/158.0.0.0 Safari/537.36"
        ),
    ) -> None:
        self.tester_key = tester_key
        self.base_url = base_url.rstrip("/")
        self.user_agent = user_agent
        self.state = SessionState()
        self._lock = asyncio.Lock()

        client_kwargs: dict[str, Any] = {
            "base_url": self.base_url,
            "timeout": 20.0,
        }
        if proxy_url:
            client_kwargs["proxy"] = proxy_url
        self.http = httpx.AsyncClient(**client_kwargs)

        # Minimal browser shims so boot's device() fingerprint can execute.
        self.ctx = quickjs.Context()
        self.ctx.eval(
            """
            var globalThis = this;
            var navigator = {
                platform: "Win32",
                hardwareConcurrency: 12,
                deviceMemory: 32,
                language: "en-US",
                maxTouchPoints: 0
            };
            var screen = { width: 1920, height: 1080 };
            var window = { devicePixelRatio: 1 };
            var document = {
                createElement: function() {
                    return {
                        width: 0, height: 0, style: {},
                        getContext: function() { return null; }
                    };
                },
                body: { appendChild: function() {}, removeChild: function() {} }
            };
            """
        )

    def _base_headers(self, include_session: bool = True) -> dict[str, str]:
        headers = {
            "Accept": "*/*",
            "User-Agent": self.user_agent,
            "Referer": f"{self.base_url}/?t={self.tester_key}",
            "Origin": self.base_url,
            "x-tester": self.tester_key,
        }
        if include_session and self.state.token:
            headers["x-session"] = self.state.token
        return headers

    def _sign_headers(self, method: str, path: str) -> dict[str, str]:
        ts = str(int(time.time() * 1000))
        self.state.seq += 1
        seq = str(self.state.seq)

        edge = self.ctx.eval("globalThis.__chirp.edge")
        sig = self.ctx.eval(
            f"globalThis.__chirp.sign({method!r}, {path!r}, {ts!r}, {seq!r}, {self.state.token!r})"
        )
        headers = {
            "x-ts": ts,
            "x-seq": seq,
            "x-sig": str(sig),
        }
        if edge:
            headers["x-edge-key"] = str(edge)
        return headers

    async def ensure_validated(self, force_reauth: bool = False) -> None:
        async with self._lock:
            now = time.time()
            if not force_reauth and self.state.token and self.state.vm_ready and now < self.state.valid_until - 20:
                return

            if force_reauth or not self.state.token:
                r = await self.http.post("/api/v1/session", headers=self._base_headers(include_session=False))
                r.raise_for_status()
                self.state.token = r.json()["token"]
                self.state.seq = 0
                self.state.vm_ready = False

            boot_r = await self.http.get("/api/v1/boot", headers=self._base_headers())
            if boot_r.status_code == 401:
                self.state.token = None
                await self.ensure_validated(force_reauth=True)
                return
            boot_r.raise_for_status()

            # Bind the returned IIFE into quickjs.
            boot_js = boot_r.text.strip()
            if boot_js.endswith(")()") and boot_js.startswith("("):
                boot_js = boot_js[:-2]
            self.ctx.eval(f"globalThis.__chirp = ({boot_js})();")
            self.state.vm_ready = True

            ch_r = await self.http.get("/api/v1/challenge", headers=self._base_headers())
            ch_r.raise_for_status()
            ch = ch_r.json()

            nonce = ch["nonce"]
            bits = int(ch["bits"])
            ttl_ms = float(ch.get("ttlMs", 150000))

            pow_val = self.ctx.eval(f"globalThis.__chirp.pow({nonce!r}, {bits})")
            device_json = self.ctx.eval("JSON.stringify(globalThis.__chirp.device())")
            proof = self.ctx.eval(
                f"globalThis.__chirp.proof({nonce!r}, {pow_val}, JSON.parse({device_json!r}))"
            )

            validate_path = "/api/v1/validate"
            headers = {
                **self._base_headers(),
                **self._sign_headers("POST", validate_path),
                "content-type": "application/json",
            }
            payload = {
                "nonce": nonce,
                "pow": pow_val,
                "proof": str(proof),
                "device": httpx.Response(200, text=device_json).json(),
            }
            v_r = await self.http.post(validate_path, headers=headers, json=payload)
            v_r.raise_for_status()
            v_data = v_r.json()
            self.state.valid_until = time.time() + float(v_data.get("ttlMs", ttl_ms)) / 1000.0

    async def call_api(
        self,
        method: str,
        path_with_query: str,
        body: dict[str, Any] | None = None,
        proto_top: str | None = None,
    ) -> Any:
        await self.ensure_validated()
        sign_path = path_with_query.split("?", 1)[0]

        for attempt in range(2):
            headers = {
                **self._base_headers(),
                **self._sign_headers(method.upper(), sign_path),
            }
            if body is not None:
                headers["content-type"] = "application/json"

            resp = await self.http.request(method.upper(), path_with_query, headers=headers, json=body)
            if resp.status_code == 401 and attempt == 0:
                self.state.token = None
                await self.ensure_validated(force_reauth=True)
                continue
            resp.raise_for_status()

            ctype = resp.headers.get("content-type", "")
            if "protobuf" in ctype and proto_top:
                raw_bytes = list(resp.content)
                decoded_json = self.ctx.eval(
                    f"JSON.stringify(globalThis.__chirp.decode(new Uint8Array({raw_bytes!r}), {proto_top!r}))"
                )
                return httpx.Response(200, text=decoded_json).json()
            return resp.json()

    async def typeahead(self, query: str) -> Any:
        q = httpx.QueryParams({"q": query})
        return await self.call_api("GET", f"/api/v1/typeahead?{q}", proto_top="TA")

    async def search_posts(self, params: dict[str, Any]) -> Any:
        return await self.call_api("POST", "/api/v1/search/posts", body=params, proto_top="Resp")

    async def close(self) -> None:
        await self.http.aclose()


async def main() -> None:
    tester_key = os.environ.get("TESTER_KEY")
    if not tester_key:
        raise RuntimeError("Set TESTER_KEY environment variable first.")

    proxy_url = os.environ.get("CHIRP_PROXY")
    client = ChirpClient(tester_key=tester_key, proxy_url=proxy_url)
    try:
        suggestions = await client.typeahead("new")
        print("Typeahead:", suggestions)

        posts = await client.search_posts({"place_id": 140})
        print("Posts keys:", list(posts.keys()) if isinstance(posts, dict) else type(posts))
    finally:
        await client.close()


if __name__ == "__main__":
    asyncio.run(main())