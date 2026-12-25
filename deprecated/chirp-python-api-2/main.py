from __future__ import annotations

import os
from typing import Any

import httpx
from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from chirp_client import ChirpClient


REMOTE_BASE_URL = os.getenv("CHIRP_REMOTE_BASE_URL", "https://chirp.clerix.io")

app = FastAPI(title="Chirp Python API", version="0.1.0")


class TypeaheadRequest(BaseModel):
    query: str = Field(min_length=1, max_length=200)


@app.get("/health")
async def health() -> dict[str, str]:
    return {"status": "ok"}


@app.post("/typeahead")
async def typeahead(request: TypeaheadRequest) -> dict[str, Any]:
    tester_token = os.getenv("CHIRP_TESTER_TOKEN")
    if not tester_token:
        raise HTTPException(status_code=500, detail="Set CHIRP_TESTER_TOKEN before calling this API")
    try:
        async with httpx.AsyncClient(timeout=15.0) as client:
            chirp = ChirpClient(tester_token, client)
            await chirp.ensure()
            suggestions = await chirp.typeahead(request.query)
    except httpx.HTTPError as exc:
        raise HTTPException(status_code=502, detail=f"Remote request failed: {exc}") from exc
    except (KeyError, ValueError, RuntimeError) as exc:
        raise HTTPException(status_code=502, detail=f"Could not decode remote response: {exc}") from exc
    return suggestions


@app.post("/search")
async def search(request: TypeaheadRequest) -> dict[str, Any]:
    tester_token = os.getenv("CHIRP_TESTER_TOKEN")
    if not tester_token:
        raise HTTPException(status_code=500, detail="Set CHIRP_TESTER_TOKEN before calling this API")
    try:
        async with httpx.AsyncClient(timeout=30.0) as client:
            chirp = ChirpClient(tester_token, client)
            await chirp.ensure()
            suggestions = await chirp.typeahead(request.query)
            places = [item for item in suggestions.get("items", []) if item.get("type") == "place"]
            if not places:
                return {"query": request.query, "suggestions": suggestions, "posts": None}
            selected = next(
                (item for item in places if item.get("label", "").casefold() == request.query.casefold()),
                places[0],
            )
            posts = await chirp.search_posts(int(selected["id"]))
            return {"query": request.query, "selected_place": selected, "posts": posts}
    except httpx.HTTPError as exc:
        raise HTTPException(status_code=502, detail=f"Remote request failed: {exc}") from exc
    except (KeyError, ValueError, RuntimeError) as exc:
        raise HTTPException(status_code=502, detail=f"Could not decode remote response: {exc}") from exc


if __name__ == "__main__":
    import uvicorn

    uvicorn.run("main:app", host="127.0.0.1", port=8000, reload=True)

