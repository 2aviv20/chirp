from __future__ import annotations

import asyncio
import base64
import json
import os
import platform
import subprocess
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Any
from urllib.parse import quote

import httpx


BASE_URL = os.getenv("CHIRP_REMOTE_BASE_URL", "https://chirp.clerix.io")
BOOT_RUNTIME = Path(__file__).with_name("boot_runtime.js")


def device_info() -> dict[str, Any]:
    return {
        "platform": platform.system(), "hw": os.cpu_count() or 1, "mem": 0,
        "sw": 0, "sh": 0, "dpr": 1, "tz": 0, "lang": "en",
        "canvas": "", "webgl": "", "fonts": "", "touch": 0,
    }


def run_boot(script: str, operation: str, **values: Any) -> Any:
    payload = {"script": script, "operation": operation, **values}
    completed = subprocess.run(
        ["node", str(BOOT_RUNTIME)], input=json.dumps(payload),
        capture_output=True, text=True, check=False, timeout=30,
    )
    if completed.returncode != 0:
        raise RuntimeError(completed.stderr.strip() or "boot runtime failed")
    return json.loads(completed.stdout)


@dataclass
class ChirpClient:
    tester_token: str
    client: httpx.AsyncClient
    session_token: str | None = None
    boot_script: str | None = None
    edge_key: str | None = None
    sequence: int = 0

    def headers(self) -> dict[str, str]:
        headers = {"x-tester": self.tester_token, "User-Agent": "chirp-python-api/1.0"}
        if self.session_token:
            headers["x-session"] = self.session_token
        return headers

    async def boot_call(self, operation: str, **values: Any) -> Any:
        if not self.boot_script:
            raise RuntimeError("The remote boot script has not been loaded")
        return await asyncio.to_thread(run_boot, self.boot_script, operation, **values)

    async def request(self, method: str, path: str, *, json_body: Any = None, signed: bool = False) -> httpx.Response:
        headers = self.headers()
        if signed:
            self.sequence += 1
            timestamp = str(int(time.time() * 1000))
            signature = await self.boot_call(
                "sign", method=method, path=path, timestamp=timestamp,
                sequence=str(self.sequence), token=self.session_token or "",
            )
            headers.update({
                "x-ts": timestamp, "x-seq": str(self.sequence),
                "x-edge-key": self.edge_key or "", "x-sig": signature,
            })
        return await self.client.request(method, f"{BASE_URL}{path}", headers=headers, json=json_body)

    async def ensure(self) -> None:
        session = await self.request("POST", "/api/v1/session")
        session.raise_for_status()
        self.session_token = session.json()["token"]

        boot = await self.request("GET", "/api/v1/boot")
        boot.raise_for_status()
        self.boot_script = boot.text
        self.edge_key = await self.boot_call("edge")

        challenge = await self.request("GET", "/api/v1/challenge")
        challenge.raise_for_status()
        challenge_data = challenge.json()
        device = device_info()
        pow_value = await self.boot_call("pow", nonce=challenge_data["nonce"], bits=challenge_data["bits"])
        proof_value = await self.boot_call(
            "proof", nonce=challenge_data["nonce"], pow=pow_value, device=device
        )
        validated = await self.request(
            "POST", "/api/v1/validate",
            json_body={"nonce": challenge_data["nonce"], "pow": pow_value,
                       "proof": proof_value, "device": device},
            signed=True,
        )
        validated.raise_for_status()

    async def typeahead(self, query: str) -> dict[str, Any]:
        path = f"/api/v1/typeahead?q={quote(query, safe='')}"
        response = await self.request("GET", path, signed=True)
        response.raise_for_status()
        encoded = base64.b64encode(response.content).decode("ascii")
        return await self.boot_call("decode", data=encoded, messageType="TA")

    async def search_posts(self, place_id: int) -> dict[str, Any]:
        response = await self.request(
            "POST", "/api/v1/search/posts", json_body={"place_id": place_id}, signed=True
        )
        response.raise_for_status()
        encoded = base64.b64encode(response.content).decode("ascii")
        return await self.boot_call("decode", data=encoded, messageType="Resp")
