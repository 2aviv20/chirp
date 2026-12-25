"""Compatibility entry point.

The application implementation lives in app.main. Keeping this thin wrapper
prevents `uvicorn main:app` from accidentally running an older duplicate
client implementation.
"""

from app.main import app


if __name__ == "__main__":
    import uvicorn

    uvicorn.run("app.main:app", host="127.0.0.1", port=8000, reload=True)
