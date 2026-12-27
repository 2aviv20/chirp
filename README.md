# Chirp API

**[Read the main research report](research.md)** for the experiments, findings and reasons I changed my approach.

My first version used Python, FastAPI and QuickJS. Live requests returned HTTP 200, but the records contained empty labels and zero IDs for searches that worked in Chrome.

In the Node.js version, I moved browser-dependent JavaScript into Chromium using Playwright and kept Protobuf decoding in Node.js. **I haven’t tested the Node.js version against live Chirp yet.**

## Other documentation

- [Python API](chirp-python-api/README.md) — Run the recorded demo, configure `TESTER_KEY` and try example searches.
- [Node.js API](chirp-node-api/README.md) — Set up Fastify, run the offline tests and review the current limitations.
- [API flow](docs/API_FLOW.md) — Follow the request sequence observed in the browser.
- [Frontend analysis](docs/APP_JS_ANALYSIS.md) — See how `app.js` handles suggestions, search and pagination.
