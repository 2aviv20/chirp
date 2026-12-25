# Chirp Wrapper API

## Environment Variables
- `TESTER_KEY` (required): Tester token sent in `x-tester`.
- `CHIRP_PROXIES` (optional): Newline-separated `host:port:username:password` entries.
- `CHIRP_BASE_URL` (optional): Defaults to `https://chirp.clerix.io`.
- `CHIRP_DEBUG` (optional): Set to `1` for safe request and decoder diagnostics.
- `CHIRP_PROXY_STATE_FILE` (optional): File storing only the next proxy index.

## Run
```bash
pip install -r requirements.txt
export TESTER_KEY="..."
export CHIRP_DEBUG="1"  # optional: safe request/decoder diagnostics
uvicorn app.main:app --host 127.0.0.1 --port 8000
```

Debug logs mask the tester key and never print session tokens or signatures.
The application also loads a local `.env` file through `python-dotenv`.
