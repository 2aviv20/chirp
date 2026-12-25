"""Offline demo: the normal API routes, answered from recorded browser traffic.

Run with:  uvicorn app.demo:app --port 8006
No tester key, proxies or network access are used.
"""
import os

# Set before importing app.main, so a local .env cannot supply real credentials.
os.environ.update({"TESTER_KEY": "offline-demo", "CHIRP_PROXIES": "", "CHIRP_DEBUG": "0",
                   "CHIRP_DEVICE_FILE": ""})

from fastapi.responses import JSONResponse  # noqa: E402

from app import main  # noqa: E402
from app.replay import NotRecordedError, ReplayBridge  # noqa: E402

main.bridge = ReplayBridge()
app = main.app
app.title = "Chirp API Wrapper (OFFLINE DEMO: recorded data)"


@app.middleware("http")
async def mark_as_recorded(request, call_next):
    response = await call_next(request)
    response.headers["X-Chirp-Data"] = "recorded"
    return response


@app.exception_handler(NotRecordedError)
async def not_recorded(_, exc: NotRecordedError):
    return JSONResponse(
        status_code=404,
        content={"error": "not_recorded", "message": str(exc), "see": "/demo"},
    )


@app.get("/demo")
async def demo():
    return {"data": "recorded", "available": main.bridge.available()}
