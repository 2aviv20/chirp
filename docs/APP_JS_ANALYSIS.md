# Static Analysis of `app.js`

## 1. Overview

This document describes the original Chirp frontend JavaScript and the findings obtained through static analysis. It complements [Research Notes](../research.md), which describes the investigation, and [API Flow](API_FLOW.md), which describes the observed protocol.

The source is compact JavaScript: several statements and branches are frequently written on a single line. Selected excerpts below have been reformatted for readability. Where an excerpt is partial, this is explicitly stated. Line references refer to the original compact source, not the reformatted excerpts.

The main objective was to understand how the frontend transforms user interactions into search results, which responsibilities are implemented in the static source, and which depend on a dynamically loaded runtime.

## 2. Application architecture

The frontend is wrapped in an immediately invoked function expression (IIFE). Its state, helper functions and event handlers are contained within that scope.

```mermaid
graph TD
    Input[Search input] --> Suggestions[Typeahead handler]
    Input --> Search[search]
    More[Load more button] --> Search
    Suggestions --> Call[call]
    Suggestions --> Search
    Search --> Call
    Call --> Ensure[ensure]
    Call --> Raw[raw]
    Ensure --> Raw
    Call --> Decode[Response processing]
    Search --> Render[render]
```

The code separates user interaction, application state, HTTP transport, runtime initialization, response processing and rendering. The diagram represents static function relationships, not a trace of a standalone client.

### Function map

| Component | Original lines | Responsibility |
|---|---:|---|
| `$` and `st` | 2–3 | DOM helper and shared state |
| `raw()` | 5–17 | HTTP transport |
| `ensure()` | 19–39 | Initialization and validation lifecycle |
| `call()` | 41–48 | Request orchestration and response processing |
| `esc()` | 50 | HTML text escaping |
| `render()` | 51–56 | Post presentation |
| `search()` | 58–68 | Search state and pagination |
| Input handler | 70–87 | Debounced autocomplete and selection |
| Keydown handler | 88 | Free-text search |
| More handler | 89 | Requesting additional results |

## 3. Application state

**Source:** lines 2–3 (formatted excerpt).

```javascript
const $ = (id) => document.getElementById(id);

const st = {
    token: null,
    script: null,
    seq: 0,
    validUntil: 0,
    cursor: null,
    params: null,
    busy: null
};
```

| Field | Observed role |
|---|---|
| `token` | Session token |
| `script` | Dynamically loaded runtime object |
| `seq` | Request sequence state |
| `validUntil` | Validation expiry timestamp |
| `cursor` | Current pagination cursor |
| `params` | Most recent search parameters |
| `busy` | In-progress initialization promise |

**Analysis:** The application maintains both connection-related and presentation-related state in memory. In particular, `busy` is a promise rather than simply a Boolean flag, and `cursor` and `params` connect successive search interactions. The source does not establish the server's internal state representation.

## 4. HTTP transport — `raw()`

**Source:** lines 5–17 (partial excerpt showing the transport operation; authorization logic omitted).

```javascript
if (body) headers['content-type'] = 'application/json';

return fetch(path, {
    method,
    headers,
    body: body ? JSON.stringify(body) : undefined
});
```

**Analysis:** This helper centralizes browser HTTP communication. It constructs request metadata, handles JSON serialization and returns the native Fetch response. The caller, rather than this function, is responsible for interpreting response content.

The preceding portion of the function also manages tester credentials, session metadata and runtime-dependent request authorization. Those responsibilities are relevant to understanding the architecture, but this section does not reproduce the authorization procedure.

**Research finding:** The transport layer and response interpretation are distinct. Inspecting the HTTP helper alone is insufficient to explain the complete application behavior.

## 5. Initialization — `ensure()`

**Source:** lines 19–39 (selected excerpt).

```javascript
if (st.busy) return st.busy;
```

**Analysis:** The frontend uses a shared in-flight promise to coordinate initialization. Concurrent callers can wait for an existing initialization operation rather than starting an independent operation.

The remainder of the function manages session state, dynamically loaded JavaScript, client validation and expiry. It also clears the in-progress state when initialization finishes.

**Research finding:** Not all application logic is present in the static JavaScript. A separate runtime contributes to the application's behavior, so static inspection of `app.js` alone cannot establish all protocol details. The implementation of the server-side validation decision is not visible here.

## 6. Request orchestration — `call()`

**Source:** lines 41–48 (selected response-handling excerpt).

```javascript
if (r.status === 429) throw new Error('slow down');
```

**Analysis:** `call()` acts as an abstraction between application features and HTTP communication. It coordinates initialization, request submission, status handling and response interpretation. The source explicitly handles rate limiting and also contains session-related error handling.

The function examines the response content type to distinguish binary Protobuf responses from JSON. Binary response interpretation depends on the dynamically loaded runtime. This observation explains why treating every response as JSON was an unsuitable assumption during the investigation.

**Research limitation:** Successful parsing in the browser does not demonstrate successful standalone access. The live Python responses contained blank fields before decoding. Static analysis does not explain that difference.

## 7. Output escaping — `esc()`

**Source:** line 50 (formatted excerpt).

```javascript
const esc = (s) => String(s).replace(
    /[&<>]/g,
    (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[c]
);
```

**Analysis:** The function converts values to strings and escapes three HTML-sensitive characters before inserting text into generated markup. It is a presentation helper, not a general-purpose sanitizer for every HTML context.

## 8. Post rendering — `render()`

**Source:** lines 51–56 (partial excerpt).

```javascript
if (append) {
    $('list').insertAdjacentHTML('beforeend', html);
} else {
    $('list').innerHTML = html;
}
```

The earlier part of the function constructs markup from decoded post objects. The visible data includes author handle, post text, creation date, optional place name, likes, replies and optional repost count. The timestamp is interpreted as Unix seconds for display.

**Research finding:** Rendering code provides evidence about the semantic meaning of decoded fields even without an external schema. It does not reveal every field returned by the server. The `append` flag determines whether existing results are replaced or extended.

## 9. Search and pagination — `search()`

**Source:** lines 58–68 (formatted full function).

```javascript
async function search(params, append) {
    st.params = params;
    $('status').textContent = 'Searching…';

    try {
        const d = await call('POST', '/api/v1/search/posts', {
            ...params,
            cursor: append ? st.cursor : undefined
        });

        st.cursor = d.next_cursor;
        render(d.items, append);
        $('more').style.display = d.next_cursor ? '' : 'none';
        $('status').textContent = d.total !== undefined
            ? `${d.total} posts`
            : `${$('list').children.length} posts shown`;
    } catch (e) {
        $('status').textContent = e.message;
    }
}
```

**Analysis:** The frontend stores the current search parameters, obtains decoded results and updates the visible feed. Pagination uses a server-provided cursor rather than an explicit page number. A new search replaces the displayed results; an additional page appends to them. The presence of a cursor controls visibility of the More button.

**Research finding:** The UI reveals the pagination contract and expected result fields (`items`, `next_cursor`, and optional `total`). It does not establish maximum page depth, cursor internals, or the complete server-side filter set.

## 10. Input handling and autocomplete

**Source:** lines 70–87 (selected input-processing excerpt).

```javascript
let timer;
$('q').addEventListener('input', () => {
    clearTimeout(timer);
    const q = $('q').value.trim().replace(/^#/, '');
    if (!q) {
        $('sugg').style.display = 'none';
        return;
    }
    // Remaining autocomplete logic omitted.
});
```

**Analysis:** The frontend trims the query, removes a leading hashtag marker and hides suggestions for empty input. The original handler schedules its autocomplete work after a 220 ms debounce. Suggestions display their label, type and optional count.

The selection handler maps place and hashtag suggestions to identifier-based searches, but maps other suggestions to text search. This is an important distinction: the existence of an ID in autocomplete does not by itself prove support for searching posts by that ID.

**Research limitation:** The browser input debounce is a UI behavior, not evidence of the upstream service's maximum supported throughput.

## 11. Free-text search and Load More

**Source:** lines 88–89 (formatted excerpt).

```javascript
$('q').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
        $('sugg').style.display = 'none';
        search({ q: $('q').value.trim() });
    }
});

$('more').onclick = () => search(st.params, true);
```

**Analysis:** Pressing Enter initiates a text search using the trimmed input. The More button reuses the current search parameters and enables append mode. Together with `search()`, these handlers explain the difference between starting a new search and continuing an existing result set.

## 12. Findings and evidence boundaries

| Finding | Evidence | What remains unknown |
|---|---|---|
| Shared application state | Lines 2–3 | Server-side state |
| Central HTTP helper | Lines 5–17 | Server access decision |
| Runtime-dependent behavior | Lines 19–39 | Internal server verification |
| Binary and JSON processing | Lines 41–48 | All possible response schemas |
| Cursor-based pagination | Lines 58–68, 89 | Maximum pagination depth |
| Multiple search categories | Lines 70–89 | Complete filter coverage |
| Debounced autocomplete | Lines 70–87 | Live throughput limits |

## 13. Conclusion

Static analysis established the frontend's architecture, state model, response processing, search semantics and pagination behavior. The most consequential observation was that the static application delegates part of its behavior to a runtime-loaded component. This finding helped explain why a static interpretation of the captured binary messages was incomplete.

This document records source-derived findings rather than claiming live compatibility of the independent implementation. The browser behavior, offline test results and unresolved standalone access issue are distinguished in [research.md](../research.md).
