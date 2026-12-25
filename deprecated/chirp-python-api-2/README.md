# Chirp Python API

FastAPI wrapper for the Chirp typeahead endpoint.

## Run

```powershell
python -m venv .venv
.\.venv\Scripts\Activate.ps1
python -m pip install -r requirements.txt
$env:CHIRP_TESTER_TOKEN = "your-current-tester-token"
uvicorn main:app --reload
```

Test it:

```powershell
Invoke-RestMethod http://127.0.0.1:8000/health
Invoke-RestMethod -Method Post http://127.0.0.1:8000/typeahead `
  -ContentType 'application/json' `
  -Body '{"query":"new york"}'

Invoke-RestMethod -Method Post http://127.0.0.1:8000/search `
  -ContentType 'application/json' `
  -Body '{"query":"amsterdam"}'
```

Node.js must also be installed and available as `node` on `PATH`. The backend
downloads `/api/v1/boot` on every new request and executes that current script
through `boot_runtime.js`. Therefore the schema, decoder, signing function,
edge key, proof-of-work, and proof function are not copied or hardcoded in
Python.

The backend follows the captured flow: session, boot, challenge, validation,
signed typeahead, and signed post search. It uses the tester token from the
`CHIRP_TESTER_TOKEN` environment variable and does not store credentials in
the source code.
