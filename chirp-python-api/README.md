# Chirp Wrapper API

## Environment Variables
- `TESTER_KEY` (required): Tester token sent in `x-tester`.
- `CHIRP_PROXIES` (optional): Newline-separated `host:port:username:password` entries.
- `CHIRP_BASE_URL` (optional): Defaults to `https://chirp.clerix.io`.

## Run
```bash
pip install -r requirements.txt
export TESTER_KEY="..."
uvicorn app.main:app --host 127.0.0.1 --port 8000