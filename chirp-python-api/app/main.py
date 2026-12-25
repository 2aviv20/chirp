from typing import Any
import httpx
from fastapi import FastAPI
from pydantic import BaseModel, Field
from fastapi.responses import JSONResponse

from app.config import load_settings
from app.chirp_client import ChirpBridge

settings = load_settings()
bridge = ChirpBridge(settings)
app = FastAPI(title="Chirp API Wrapper", version="0.1.0")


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
