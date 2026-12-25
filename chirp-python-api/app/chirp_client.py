import asyncio
import hashlib
import json
import logging
import os
import time
from typing import Any
import httpx
import quickjs

from app.config import ProxyEntry, Settings
from app.proxy_pool import ProxyPool
from app.rate_limiter import AsyncRateLimiter


logger = logging.getLogger("uvicorn.error")
logger.setLevel(logging.INFO)


def _masked_secret(value: str) -> str:
    if len(value) <= 8:
        return "*" * len(value)
    return f"{value[:4]}...{value[-4:]}"


def _debug_enabled() -> bool:
    return os.environ.get("CHIRP_DEBUG", "").lower() in {"1", "true", "yes", "on"}


MAX_ATTEMPTS = 3


class PlaceholderDataError(Exception):
    """Upstream answered successfully, but every record it sent was blank."""


def _reject_placeholders(items: list[dict[str, Any]], text_field: str) -> None:
    # A zero count alone can be legitimate, so require both a missing ID and blank text.
    if items and all(not it.get("id") and not it.get(text_field) for it in items):
        raise PlaceholderDataError(f"All {len(items)} upstream records were blank")


class ChirpBridge:
    def __init__(self, settings: Settings) -> None:
        self.settings = settings
        self.pool = ProxyPool(settings.proxies, settings.proxy_state_file)
        self.lookup_limiter = AsyncRateLimiter(20.0)
        self.search_limiter = AsyncRateLimiter(5.0)
        self._session_lock = asyncio.Lock()

        self._session_token: str | None = None
        self._seq: int = 0
        self._valid_until: float = 0.0
        self._vm_ready: bool = False
        self._active_proxy: ProxyEntry | None = None

        logger.info(
            "Chirp client configured: tester_key=%s length=%d base_url=%s proxies=%d",
            _masked_secret(settings.tester_key),
            len(settings.tester_key),
            settings.base_url,
            len(settings.proxies),
        )

        # Organiser-approved experiment, off by default: send the device values
        # recorded from the tester's own browser instead of the mocked ones.
        self._recorded_device: dict[str, Any] | None = None
        if settings.device_file:
            with open(settings.device_file, encoding="utf-8") as handle:
                self._recorded_device = json.load(handle)
            logger.warning("Device experiment is ON: using recorded browser device values")

        self._js = quickjs.Context()
        self._js.eval(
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
                    return { width: 0, height: 0, style: {}, getContext: function() { return null; } };
                },
                body: { appendChild: function() {}, removeChild: function() {} }
            };
            """
        )

    def _client(self, proxy: ProxyEntry | None) -> httpx.AsyncClient:
        kwargs: dict[str, Any] = {
            "base_url": self.settings.base_url,
            "timeout": 20.0,
        }
        if proxy:
            kwargs["proxy"] = proxy.url
        return httpx.AsyncClient(**kwargs)

    def _headers(self, include_session: bool = True) -> dict[str, str]:
        h = {
            "Accept": "*/*",
            "User-Agent": (
                "Mozilla/5.0 (Windows NT 10.0; Win64; x64) "
                "AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36"
            ),
            "Origin": self.settings.base_url,
            "Referer": f"{self.settings.base_url}/?t={self.settings.tester_key}",
            "x-tester": self.settings.tester_key,
        }
        if include_session and self._session_token:
            h["x-session"] = self._session_token
        return h

    def _signed_headers(self, method: str, path: str) -> dict[str, str]:
        ts = str(int(time.time() * 1000))
        self._seq += 1
        seq = str(self._seq)
        edge = self._js.eval("globalThis.__chirp.edge")
        sig = self._js.eval(
            f"globalThis.__chirp.sign({method!r}, {path!r}, {ts!r}, {seq!r}, {self._session_token!r})"
        )
        headers = {"x-ts": ts, "x-seq": seq, "x-sig": str(sig)}
        if edge:
            headers["x-edge-key"] = str(edge)
        return headers

    async def ensure_session(self, force: bool = False) -> None:
        async with self._session_lock:
            reauthenticate = force
            for _ in range(2):
                now = time.time()
                if (
                    not reauthenticate
                    and self._session_token
                    and self._vm_ready
                    and now < self._valid_until - 20
                ):
                    return

                proxy = self.pool.next_proxy()
                self._active_proxy = proxy
                if _debug_enabled():
                    logger.info(
                        "Chirp session initialization: tester_key=%s proxy=%s reauthenticate=%s",
                        _masked_secret(self.settings.tester_key),
                        proxy.host if proxy else "direct",
                        reauthenticate,
                    )
                async with self._client(proxy) as http:
                    if reauthenticate or not self._session_token:
                        r = await http.post("/api/v1/session", headers=self._headers(include_session=False))
                        r.raise_for_status()
                        self._session_token = r.json()["token"]
                        self._seq = 0
                        self._vm_ready = False
                        reauthenticate = False

                    boot_r = await http.get("/api/v1/boot", headers=self._headers())
                    if _debug_enabled():
                        logger.info(
                            "Chirp boot response: status=%d bytes=%d sha256=%s",
                            boot_r.status_code,
                            len(boot_r.content),
                            hashlib.sha256(boot_r.content).hexdigest()[:16],
                        )
                    if boot_r.status_code == 401:
                        self._session_token = None
                        self._vm_ready = False
                        reauthenticate = True
                        continue
                    boot_r.raise_for_status()

                    boot_js = boot_r.text.strip()
                    if boot_js.startswith("(") and boot_js.endswith(")()"):
                        boot_js = boot_js[:-2]
                    self._js.eval(f"globalThis.__chirp = ({boot_js})();")
                    self._vm_ready = True

                    ch_r = await http.get("/api/v1/challenge", headers=self._headers())
                    ch_r.raise_for_status()
                    ch = ch_r.json()
                    if _debug_enabled():
                        logger.info(
                            "Chirp challenge received: bits=%s ttl_ms=%s",
                            ch.get("bits"),
                            ch.get("ttlMs"),
                        )

                    pow_val = self._js.eval(f"globalThis.__chirp.pow({ch['nonce']!r}, {int(ch['bits'])})")
                    device_obj = json.loads(self._js.eval("JSON.stringify(globalThis.__chirp.device())"))
                    if self._recorded_device is not None:
                        if set(self._recorded_device) != set(device_obj):
                            raise RuntimeError("Recorded device fields do not match the current boot script")
                        device_obj = self._recorded_device
                    proof = self._js.eval(
                        f"globalThis.__chirp.proof({ch['nonce']!r}, {pow_val}, JSON.parse({json.dumps(json.dumps(device_obj))}))"
                    )

                    validate_path = "/api/v1/validate"
                    v_headers = {
                        **self._headers(),
                        **self._signed_headers("POST", validate_path),
                        "content-type": "application/json",
                    }
                    payload = {"nonce": ch["nonce"], "pow": pow_val, "proof": str(proof), "device": device_obj}
                    v_r = await http.post(validate_path, headers=v_headers, json=payload)
                    v_r.raise_for_status()
                    ttl_ms = float(v_r.json().get("ttlMs", ch.get("ttlMs", 150000)))
                    self._valid_until = time.time() + ttl_ms / 1000.0
                    if _debug_enabled():
                        logger.info("Chirp session validated: ttl_ms=%s", ttl_ms)
                    return

            raise RuntimeError("Unable to establish a valid Chirp session after re-authentication")

    async def _request(self, method: str, path_with_query: str, body: dict[str, Any] | None, proto_top: str) -> Any:
        # The browser signs the complete path, including the query string.
        sign_path = path_with_query

        for attempt in range(MAX_ATTEMPTS):
            last_attempt = attempt == MAX_ATTEMPTS - 1
            try:
                await self.ensure_session()
                # A failed attempt clears the active proxy. Pick another one here:
                # None must only ever mean that no proxies are configured.
                if self._active_proxy is None:
                    self._active_proxy = self.pool.next_proxy()
                proxy = self._active_proxy

                async with self._client(proxy) as http:
                    headers = {**self._headers(), **self._signed_headers(method, sign_path)}
                    if body is not None:
                        headers["content-type"] = "application/json"
                    resp = await http.request(method, path_with_query, headers=headers, json=body)

                if _debug_enabled():
                    logger.info(
                        "Chirp response: method=%s path=%s status=%d content_type=%s bytes=%d attempt=%d",
                        method,
                        path_with_query,
                        resp.status_code,
                        resp.headers.get("content-type", ""),
                        len(resp.content),
                        attempt + 1,
                    )
                    logger.info(
                        "Chirp current proxy: %s",
                        f"{proxy.host}:{proxy.port}" if proxy else "direct",
                    )

                if resp.status_code in (401, 403) and not last_attempt:
                    self.pool.penalize(proxy, seconds=15.0)
                    # The next attempt creates a new session and selects its proxy.
                    self._session_token = None
                    continue

                resp.raise_for_status()
            except httpx.HTTPError as exc:
                status = exc.response.status_code if isinstance(exc, httpx.HTTPStatusError) else None
                if status is not None and status < 500 and status != 429:
                    # The request itself was rejected; another proxy will not help.
                    raise
                self.pool.penalize(self._active_proxy, seconds=60.0 if status == 429 else 20.0)
                self._active_proxy = None
                if last_attempt:
                    raise
                if status == 429:
                    await asyncio.sleep(min(2.0 * (attempt + 1), 5.0))
                continue

            if "protobuf" not in resp.headers.get("content-type", ""):
                return resp.json()

            raw_bytes = list(resp.content)
            decoded = self._js.eval(
                f"JSON.stringify(globalThis.__chirp.decode(new Uint8Array({raw_bytes!r}), {proto_top!r}))"
            )
            if _debug_enabled():
                logger.info(
                    "Chirp protobuf raw: message_type=%s hex=%s",
                    proto_top,
                    resp.content.hex(),
                )
                logger.info(
                    "Chirp protobuf decoded: message_type=%s response_bytes=%d decoded=%s",
                    proto_top,
                    len(resp.content),
                    decoded[:1000],
                )
            return json.loads(decoded)

        raise AssertionError("unreachable: the last attempt returns or raises")

    async def lookup(self, query: str) -> dict[str, list[dict[str, Any]]]:
        await self.lookup_limiter.acquire()
        q = httpx.QueryParams({"q": query})
        data = await self._request("GET", f"/api/v1/typeahead?{q}", None, "TA")
        raw_items = data.get("items") or []
        _reject_placeholders(raw_items, "label")

        places, hashtags, people, other = [], [], [], []
        for it in raw_items:
            kind = (it.get("type") or "").lower()
            norm = {
                "id": it.get("id"),
                "label": it.get("label"),
                "type": kind,
                "count": it.get("count"),
            }
            if kind == "place":
                places.append(norm)
            elif kind in ("hashtag", "tag"):
                hashtags.append(norm)
            elif kind in ("user", "person"):
                people.append(norm)
            else:
                other.append(norm)

        result = {"places": places, "hashtags": hashtags, "people": people}
        if other:
            result["other"] = other
        return result

    async def search_posts(
        self,
        params: dict[str, Any],
        max_pages: int = 20,
        cursor: str | None = None,
    ) -> dict[str, Any]:
        seen_cursors: set[str] = set()
        current_cursor = cursor
        pages_fetched = 0
        posts: list[dict[str, Any]] = []
        meta: dict[str, Any] = {}

        while pages_fetched < max_pages:
            await self.search_limiter.acquire()
            body = dict(params)
            if current_cursor:
                body["cursor"] = current_cursor

            data = await self._request("POST", "/api/v1/search/posts", body, "Resp")
            _reject_placeholders(data.get("items") or [], "text")
            pages_fetched += 1

            meta = {
                "request_id": data.get("request_id"),
                "experiment": data.get("experiment"),
                "took_ms": data.get("took_ms"),
                "total": data.get("total"),
                "link": data.get("link"),
            }

            for p in data.get("items") or []:
                author = p.get("author") or {}
                place = p.get("place") or {}
                posts.append(
                    {
                        "id": p.get("id"),
                        "text": p.get("text"),
                        "created_at": p.get("created_at"),
                        "rank": p.get("rank"),
                        "ui": p.get("ui"),
                        "shard": p.get("shard"),
                        "ab": p.get("ab"),
                        "author": {"id": author.get("id"), "handle": author.get("handle")},
                        "place": {"id": place.get("id"), "name": place.get("name"), "lat": place.get("lat"), "lng": place.get("lng")}
                        if place
                        else None,
                        "hashtags": p.get("hashtags") or [],
                        "metrics": {
                            "likes": p.get("likes"),
                            "replies": p.get("replies"),
                            "reposts": p.get("reposts"),
                            "impressions": p.get("impressions"),
                        },
                    }
                )

            next_cursor = data.get("next_cursor")
            if not next_cursor or next_cursor in seen_cursors:
                current_cursor = None
                break
            seen_cursors.add(next_cursor)
            current_cursor = next_cursor

        return {
            "posts": posts,
            "next_cursor": current_cursor,
            "pages_fetched": pages_fetched,
            "meta": meta,
        }
