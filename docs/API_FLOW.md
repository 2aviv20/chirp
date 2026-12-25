# Chirp API Flow

This document summarizes the application protocol observed during browser-based research. It complements [research.md](../research.md), which describes the methodology, experiments, and limitations.

## 1. Protocol overview

Chirp uses a stateful client-server protocol rather than a conventional stateless JSON API. The frontend manages session initialization, runtime configuration, validation, search requests, and binary response decoding.

```mermaid
flowchart TD
    A[Browser application] --> B[Session initialization and validation]
    B --> C[Search interface]
    C --> D[Lookup or post search]
    D --> E[Binary response]
    E --> F[Client-side decoding]
    F --> G[Render results]
    G --> H{More results available?}
    H -->|Yes| D
    H -->|No| I[End of results]
```

The diagram describes observed browser behavior, not a verified standalone client implementation.

## 2. API endpoint reference

The following routes were identified in `app.js` and observed in browser traffic. This reference describes their roles in the application, rather than a standalone authentication or replay procedure.

| Method | Endpoint | Purpose | Response format |
|---|---|---|---|
| POST | `/api/v1/session` | Establishes application session state. | JSON |
| GET | `/api/v1/boot` | Provides dynamic client-side JavaScript. | JavaScript |
| GET | `/api/v1/challenge` | Supplies a client verification challenge. | JSON |
| POST | `/api/v1/validate` | Reports the outcome of session validation. | JSON |
| GET | `/api/v1/typeahead` | Returns matching places, hashtags and people. | Protobuf |
| POST | `/api/v1/search/posts` | Returns matching posts and pagination metadata. | Protobuf |

### Session and runtime endpoints

- **`/api/v1/session`**: establishes the application session. The captured response includes a session identifier and lifetime metadata.
- **`/api/v1/boot`**: returns JavaScript used by the frontend at runtime. Comparison of captures showed that binary field mappings can change.
- **`/api/v1/challenge`**: supplies data associated with client verification. Its lifetime is distinct from the session lifetime.
- **`/api/v1/validate`**: returns the validation outcome and associated lifetime metadata.

These roles are supported by frontend source analysis and browser captures. Python logs show successful initialization and validation followed by blank records.

### Application data endpoints

- **`/api/v1/typeahead`**: supplies suggestions for the search interface. Decoded items include identifiers, labels, categories and counts.
- **`/api/v1/search/posts`**: supplies posts matching search criteria, including author information, text, timestamps and engagement metrics. The response may include a continuation cursor.

Both data endpoints were observed returning binary Protobuf responses. Their decoded data should be distinguished from the raw HTTP payloads.

## 3. Session lifecycle

The frontend maintains session state and distinguishes session lifetime from validation lifetime. It also loads runtime JavaScript from the server. The captured frontend indicates that this runtime participates in validation, request processing, and response decoding.

The following lifetimes were observed in the captured responses:

| State | Observed lifetime |
|---|---:|
| Session | 1,200 seconds |
| Validation | 150 seconds |
| Challenge | 20 seconds |

These are observations from the available captures, not documented service guarantees. The frontend contains logic for reusing valid state and refreshing it when necessary. The complete refresh behavior has not been independently verified.

## 4. Lookup and search

The application exposes two main user-facing operations: lookup suggestions and post search.

| Operation | Observed behavior |
|---|---|
| Place lookup | Returns matching locations and their identifiers. |
| Hashtag lookup | Returns matching hashtags and their identifiers. |
| People lookup | Returns matching users and their identifiers. |
| Place search | Uses the selected place identifier. |
| Hashtag search | Uses the selected hashtag identifier. |
| People search | The frontend converts the selected user label into a text query. |
| Free-text search | Searches posts using a text query. |

Search by person identifier is not confirmed by the observed frontend behavior. The complete set of server-supported filters has not been established.

### Example lookup result

The Amsterdam capture is used as a representative example of the normalized result shape:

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

This is decoded application data, not the raw HTTP response body.

## 5. Response formats

Lookup and post-search responses were observed with the content type `application/x-protobuf`. The frontend decodes these binary responses before rendering the results.

The research identified changing field mappings across captured runtime scripts. Consequently, the field mapping recovered from one capture should not be described as a stable protocol schema.

Decoded post results can contain identifiers, text, author information, location information, timestamps, engagement metrics, and pagination metadata. Optional fields may be absent.

## 6. Pagination

The frontend uses an opaque continuation cursor returned with the search results. Its presence determines whether the interface offers additional results.

The available observations establish cursor-based pagination, but do not establish the maximum retrievable result count or cursor validity across sessions.

## 7. Evidence and verification status

| Finding | Evidence | Status |
|---|---|---|
| Endpoint roles and response formats | Frontend source and browser HAR captures | Observed |
| Stateful application protocol | Frontend source and HAR captures | Observed |
| Lookup and search response format | Captured HTTP response metadata | Observed |
| Changing binary field mappings | Comparison of captured runtime scripts | Observed |
| Cursor-based pagination | Frontend source and browser observations | Observed |
| Search by person ID | Not established by frontend analysis | Unverified |
| Live Python data retrieval | Validation succeeded, but the tested lookups and search returned blank records | Failed in the logged runs |
| Required live throughput | No successful live benchmark available | Unverified |

The evidence sources are the captured browser traffic and the application's `app.js` and `index.html` files. Credentials, session tokens, and challenge values are intentionally omitted.

## 8. Relationship to the implementation

The local API separates lookup, search, pagination, response normalization, and error handling. Local tests can validate those components independently of the remote service, but do not demonstrate remote compatibility or sustained live throughput.

See [research.md](../research.md) for the research chronology, failed experiments, and current validation status.
