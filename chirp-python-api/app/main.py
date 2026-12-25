from typing import Any
import logging
import httpx
from fastapi import FastAPI
from pydantic import BaseModel, Field
from fastapi.responses import JSONResponse

from app.config import load_settings
from app.chirp_client import ChirpBridge, PlaceholderDataError

settings = load_settings()
bridge = ChirpBridge(settings)
app = FastAPI(title="Chirp API Wrapper", version="0.1.0")
logger = logging.getLogger("uvicorn.error")


def _masked_key(value: str) -> str:
    if len(value) <= 8:
        return "*" * len(value)
    return f"{value[:4]}...{value[-4:]}"


@app.on_event("startup")
async def log_configuration() -> None:
    logger.info(
        "Chirp configuration: DEBUG=%d tester_key=%s key_length=%d base_url=%s proxies=%d",
        int(settings.debug),
        _masked_key(settings.tester_key),
        len(settings.tester_key),
        settings.base_url,
        len(settings.proxies),
    )
    for index, proxy in enumerate(settings.proxies, start=1):
        logger.info("Configured proxy %d: %s:%d", index, proxy.host, proxy.port)


@app.exception_handler(httpx.HTTPStatusError)
async def upstream_status_error(_, exc: httpx.HTTPStatusError):
    upstream_status = exc.response.status_code
    status = 429 if upstream_status == 429 else 502
    return JSONResponse(
        status_code=status,
        content={
            "error": "upstream_http_error",
            "upstream_status": upstream_status,
            "message": "The remote Chirp service rejected or failed the request.",
        },
    )


@app.exception_handler(httpx.HTTPError)
async def upstream_transport_error(_, exc: httpx.HTTPError):
    return JSONResponse(
        status_code=502,
        content={"error": "upstream_transport_error", "message": str(exc)},
    )


@app.exception_handler(PlaceholderDataError)
async def upstream_placeholder_error(_, exc: PlaceholderDataError):
    return JSONResponse(
        status_code=502,
        content={"error": "upstream_placeholder_data", "message": str(exc)},
    )


class SearchRequest(BaseModel):
    place_id: int | None = None
    hashtag_id: int | None = None
    q: str | None = None
    filters: dict[str, Any] = Field(default_factory=dict)
    cursor: str | None = None
    max_pages: int = Field(default=10, ge=1, le=200)


@app.get("/v1/lookup")
async def lookup(q: str):
    results = await bridge.lookup(q)
    return {"query": q, "results": results}


@app.post("/v1/search")
async def search(req: SearchRequest):
    body: dict[str, Any] = {}
    if req.place_id is not None:
        body["place_id"] = req.place_id
    if req.hashtag_id is not None:
        body["hashtag_id"] = req.hashtag_id
    if req.q is not None:
        body["q"] = req.q
    body.update(req.filters)
    return await bridge.search_posts(body, max_pages=req.max_pages, cursor=req.cursor)
