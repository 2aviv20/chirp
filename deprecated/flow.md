# Remote Chirp Request Flow

Base URL:

```text
https://chirp.clerix.io
```

The remote request sequence is:

```text
POST /api/v1/session
        ↓
GET /api/v1/boot
        ↓
GET /api/v1/challenge
        ↓
POST /api/v1/validate
        ↓
GET /api/v1/typeahead?q=amsterdam
        ↓
POST /api/v1/search/posts
```

## 1. Create a session

### Route

```http
POST /api/v1/session
```

The request includes the tester token:

```http
x-tester: <tester-token>
```

The server returns a session token:

```json
{
  "token": "<session-token>",
  "ttlMs": 1200000
}
```

The session token is sent with later requests:

```http
x-session: <session-token>
```

## 2. Download the current boot script

### Route

```http
GET /api/v1/boot
```

This returns JavaScript containing the current implementation of:

```text
decode()
sign()
pow()
proof()
device()
edge
```

The boot script also contains the current protobuf schema definitions. The
backend downloads this script for every new session and executes it through
`boot_runtime.js`.

## 3. Request a challenge

### Route

```http
GET /api/v1/challenge
```

Example response:

```json
{
  "nonce": "49bc85ae101cfe39a777e930",
  "bits": 16,
  "ttlMs": 20000
}
```

The current boot script solves the proof-of-work challenge:

```javascript
pow = script.pow(nonce, bits)
```

## 4. Validate the session

### Route

```http
POST /api/v1/validate
```

The request contains the challenge result:

```json
{
  "nonce": "<nonce>",
  "pow": 76978,
  "proof": "<proof>",
  "device": {}
}
```

This request is signed using the current boot script:

```javascript
signature = script.sign(method, path, timestamp, sequence, sessionToken)
```

The server returns a successful validation response:

```json
{
  "ok": true,
  "ttlMs": 150000
}
```

## 5. Request typeahead suggestions

### Route

```http
GET /api/v1/typeahead?q=amsterdam
```

This request includes the session and signature headers:

```http
x-session: <session-token>
x-tester: <tester-token>
x-ts: <timestamp>
x-seq: <sequence>
x-edge-key: <current-edge-key>
x-sig: <current-signature>
```

The response is protobuf. It is decoded using the current boot script:

```javascript
script.decode(responseBytes, "TA")
```

Example decoded result:

```json
{
  "items": [
    {
      "id": 120,
      "label": "Amsterdam",
      "count": 257,
      "type": "place"
    }
  ]
}
```

The place ID is required for the posts request:

```text
Amsterdam → place_id 120
```

## 6. Request posts for the selected place

### Route

```http
POST /api/v1/search/posts
```

Request body:

```json
{
  "place_id": 120
}
```

This request is signed with the current boot script and returns protobuf.
The response is decoded using:

```javascript
script.decode(responseBytes, "Resp")
```

The decoded response contains post data such as:

```text
post ID
post text
author
place
created_at
likes
replies
reposts
pagination information
```

## Complete example

For the input `amsterdam`:

```text
1. Create session
2. Download current boot script
3. Get challenge
4. Calculate pow and proof with the boot script
5. Validate the session
6. Request /api/v1/typeahead?q=amsterdam
7. Decode the TA response
8. Extract Amsterdam's place_id
9. Request /api/v1/search/posts with that place_id
10. Decode the Resp response
```

## Session and decoder reuse

The complete initialization flow is not required for every city search.
The client should keep the session token, boot script, validation expiry, and
sequence number in memory and reuse them while they remain valid.

Approximate lifetimes observed in the HAR are:

```text
Session lifetime:       1,200 seconds
Validation lifetime:      150 seconds
Challenge lifetime:        20 seconds
```

The efficient behavior is:

```text
First search:
  session → boot → challenge → validate → typeahead

Next searches while validation is valid:
  typeahead only

After validation expires:
  challenge → validate → typeahead

After the session expires or returns HTTP 401:
  session → boot → challenge → validate → typeahead
```

The current browser code uses this condition before reinitializing:

```javascript
if (st.token && st.script && Date.now() < st.validUntil - 20000) {
  return;
}
```

Therefore, a production FastAPI backend should use a shared client/session
manager instead of creating a new `ChirpClient` for every incoming request.
Every signed request must still increment `x-seq`, and the current session's
boot script should be reused until the session needs to be refreshed.
