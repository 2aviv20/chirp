# Chirp — Security Research Write-up

## 1. Executive summary

I built a FastAPI wrapper for Chirp's lookup and post-search functions. **Live retrieval remains incomplete.** In the clearest example, the browser returned New York with ID 140. The Python client received HTTP 200 for the same query, but the record already contained a zero ID and an empty label before decoding.

I investigated where the values disappeared by examining the received bytes, comparing two JavaScript engines and replaying browser responses through FastAPI. Protobuf field numbers varied between captures, so I paired each recorded response with its corresponding decoder. The wrapper preserved the populated records in those tests. The reason the live responses differed remains open.

The [offline demo](README.md#quick-start) lets reviewers reproduce saved examples without a tester key. The [test log](docs/TEST_RESULTS.md) distinguishes live observations from replay results.

| Research question | Observed result |
| --- | --- |
| Is the search query valid? | The normal browser returned New York, ID 140, count 187. |
| Does a known place ID resolve the search failure? | The live Python search still returned five blank post records. |
| Do the decoding engines agree? | QuickJS and Chromium produced identical JSON on the matched archived fixtures. |
| Does the wrapper preserve captured results? | The first Amsterdam and New York pages retained all 20 IDs, texts, ordering and continuation values. |
| Is pagination supported? | Three pages were recorded for New York and sunrise; maximum depth remains unknown. |
| Is the assignment fully satisfied? | No: live functional compatibility and throughput remain unverified. |

## 2. Scope and requirements

The tester guide required:

- Lookup of places, hashtags and people, including their IDs, at 20 lookups per second.
- Search using supported identifiers and filters, at 5 searches per second.
- Pagination as far as the platform permits.
- A consistent JSON response format.
- Source code, run instructions and research notes, including dead ends.

The guide permits normal HTTPS requests and the supplied proxy pool, prohibits attacks and scanning, and specifies a tester key valid for three hours from its first request. Credentials are not included in this document. The application reads its key from the environment.

## 3. Research methodology

```mermaid
flowchart TD
    A[Explore normal UI] --> B[Capture isolated scenarios]
    B --> C[Correlate traffic with source]
    C --> D[Investigate binary data]
    D --> E[Evaluate hypotheses]
    E --> F[Implement and test locally]
    F --> G[Compare observed outcomes]
    G --> H[Document verified findings and limitations]
```

For each significant experiment, I distinguish the hypothesis, method, actual result, conclusion and remaining uncertainty. A successful response status is not treated as proof of functional correctness. Likewise, a local replay is not treated as a successful live integration.

Principal tools: Chrome DevTools (Network and Sources), HAR exports, Python, `blackboxprotobuf`, QuickJS, Playwright Chromium, FastAPI and offline integration tests.

## 4. Initial application exploration

Before writing a client, I opened the feed using the supplied tester key and explored the normal interface. I wanted to identify available search categories, the shape of the displayed information and how users loaded more results.

The scenarios included Amsterdam, Berlin, Athens and New York, hashtags such as sunrise, people and usernames, free-text queries, and repeated Load More actions. This established a functional reference against which later observations could be compared.

## 5. Network evidence collection

I cleared the Chrome DevTools Network log before individual scenarios and exported each recording separately as a HAR file. This made it possible to revisit captured responses without repeating every experiment within the limited live testing window.

| Scenario | Research purpose |
| --- | --- |
| Amsterdam, Berlin, Athens | Place lookup and search behavior |
| Sunrise | Hashtag lookup and search |
| Username | People lookup and search semantics |
| Free text | Text matching behavior |
| New York with Load More twice | Pagination |
| Multiple initialization captures | Comparison of dynamically supplied runtime versions |

The initial captures showed successful browser requests, binary lookup and search responses, and JavaScript returned from an API endpoint. HAR initiator stacks provided an additional link between observed requests and the functions in `app.js`.

Raw HAR files include sensitive session and authentication material and should remain private. Sanitized evidence and test fixtures should be used in the submitted repository.

## 6. Static frontend analysis

I examined `app.js` and `index.html` to understand the division of responsibilities within the client. The source is compact, with several operations sharing individual lines; formatting excerpts for readability helped separate the logical components.

| Component | Observed responsibility |
| --- | --- |
| `raw()` | HTTP communication and request metadata |
| `ensure()` | Initialization and validity tracking |
| `call()` | Request orchestration and response processing |
| `search()` | Search parameters and pagination state |
| `render()` | Presentation of returned posts |
| Input handlers | Autocomplete, suggestion selection and free-text submission |

The frontend delegates some behavior to JavaScript supplied at runtime, rather than containing the entire protocol in its static source. This explained why the application could not be modeled as a conventional JSON-only REST service.

### 6.1 Search semantics

The source distinguishes between selecting an entity suggestion and submitting free text. Place and hashtag selections use numeric identifiers. Selecting a person in the inspected UI initiates a text search; the existence of a person ID in lookup results does not establish support for a person-ID search filter.

### 6.2 Pagination and UI behavior

The client retains current search parameters and a continuation value. The returned continuation determines whether the Load More control is visible. New York and sunrise recordings each contain three pages. This demonstrates pagination in the recorded examples, not exhaustive traversal of all available results.

See the [frontend analysis](docs/APP_JS_ANALYSIS.md) and [request flow](docs/API_FLOW.md).

## 7. Binary response investigation

### 7.1 Initial observation and hypothesis

Lookup and search responses were labeled `application/x-protobuf`. HAR stores binary response bodies using Base64, which must be distinguished from the underlying message encoding. My initial hypothesis was that field meanings could be inferred from captured messages and represented by a fixed schema.

### 7.2 Experiment: schema-less inspection

I used Python and `blackboxprotobuf` to inspect recorded messages without a predefined schema. This revealed recognizable labels, entity types and numeric values, but inferred mappings did not remain consistent across captures.

### 7.3 Result: hypothesis revision

I returned to the frontend source and investigated the relationship between the dynamically supplied runtime and response processing. Comparison of two recorded runtime versions revealed changes in internal identifiers, constants, transformation structures, timestamp representation and Protobuf field numbers.

The public interface appeared consistent across the compared versions, while the internal representation changed. This established that a fixed field mapping inferred from one response was not reliable across the tested captures.

The distinction between recognizable data and verified field semantics was central to this investigation. The schema-less inspection was useful for exploration, but its apparent success on one fixture did not establish general compatibility.

## 8. Observed client validation architecture

The browser source and captures show several layers beyond a conventional REST API. The existence of client-side code does not establish the corresponding server-side enforcement policy.

| Observed component | Evidence / limitation |
| --- | --- |
| Session management | Present in source and successful browser captures |
| Runtime-supplied JavaScript | Observed in multiple captures; internal changes documented |
| Client validation and proof of work | Present in source and captured validation responses |
| Device-related information | Observed; role in response restrictions unknown |
| Request signing and sequencing | Present in source; server-side verification policy unknown |
| Dynamic Protobuf schema | Changes observed between recorded runtime versions |
| Scoped rate-limit metadata | Headers observed; enforcement not measured |
| Client-scoring metadata | Header observed; scoring algorithm unknown |

The observed headers do not explain why some responses contained blank records. The browser and Python runs also differed in network configuration.

## 9. Python implementation and offline replay

The two FastAPI entry points share the lookup and search routes. The demo replaces the upstream request with a recording, which lets me check the output independently of live availability.

```mermaid
flowchart TD
    A["FastAPI · GET /v1/lookup or POST /v1/search"] --> B["Validate input and select the operation"]
    B --> C["Live · ChirpBridge"]
    B --> D["Demo · ReplayBridge"]
    C --> E["Upstream response"]
    D --> F["Saved response and matching decoder"]
    E --> G["Decode and validate records"]
    F --> G
    G --> H["Group suggestions or assemble post pages"]
    H --> I["JSON response"]
    G --> J["All records blank · HTTP 502"]
```

The [live routes](chirp-python-api/app/main.py) use the configured bridge. The [demo entry point](chirp-python-api/app/demo.py) selects [ReplayBridge](chirp-python-api/app/replay.py) and labels responses with `X-Chirp-Data: recorded`.

I used [client tests](chirp-python-api/tests/test_client.py) to check empty results, blank records and pagination. The [demo tests](chirp-python-api/tests/test_demo.py) exercise recorded examples through FastAPI.

## 10. Functional compatibility investigation

The Python client reported successful initialization and validation, followed by HTTP 200 binary responses. However, the decoded lookup records consistently contained zero IDs, empty labels and zero counts. Record counts and categories varied with the input. The discrepancy therefore required investigation at the application-data level, not merely at the HTTP transport layer.

### Experiment 1 — Is data lost during normalization?

- **Hypothesis:** Python normalization or response decoding removes populated values.
- **Method:** Inspect recorded binary responses and compare their contents with logged JSON and archived browser examples.
- **Expected:** If normalization removed values, populated information would remain present in the received bytes.
- **Actual:** Placeholder records contained explicit zeros and zero-length fields. Their entity categories remained populated. The browser examples contained populated records.
- **Conclusion:** The blank values were already present in the received data; normalization cannot restore absent values.
- **Remaining uncertainty:** The server's reason for returning those values was not established.

### Experiment 2 — Do QuickJS and Chromium disagree on captured responses?

- **Hypothesis:** JavaScript runtime differences cause loss of data during decoding.
- **Method:** Compare both engines offline with identical archived Amsterdam response fixtures and the corresponding response decoder, including empty controls. Authentication and live communication were outside the experiment.
- **Expected:** A decoder incompatibility would produce different JSON or an exception.
- **Actual:** All four tested fixtures produced equal parsed JSON. The 27-byte lookup contained one populated suggestion; the 4,564-byte search contained 20 posts. Both empty controls produced zero items.
- **Conclusion:** The tested decoder and fixtures were compatible with both engines.
- **Remaining uncertainty:** This does not establish compatibility across every runtime version or explain live server behavior.

### Experiment 3 — Local runtime characteristics and decoding cost

- **Hypothesis:** Browser APIs differ even when binary decoding is equivalent.
- **Method:** Compare stock QuickJS and Chromium locally and measure 500 in-engine decodes of the same archived search fixture.
- **Actual:** Both exposed the typed-array primitives needed by the tested decoder. Chromium exposed browser APIs unavailable in stock QuickJS. Both decoded 10,000 rows over 500 iterations.

| Metric | QuickJS | Chromium |
| --- | --- | --- |
| 500 decode iterations, two spot runs | 735–860 ms | Approximately 57–80 ms |
| Reported JavaScript memory | Approximately 82 KB | Approximately 1.43–1.62 MB |
| Decoded rows | 10,000 | 10,000 |

- **Conclusion:** The measured decoder was faster in Chromium on this fixture; API availability differed.
- **Remaining uncertainty:** The production client is not identical to stock QuickJS. Heap accounting differs, excludes browser process overhead and is not directly comparable. These timings do not measure startup cost, network latency or live throughput.

### Experiment 4 — Distinguish empty results from placeholder records

- **Hypothesis:** A valid no-match response is distinguishable from a nonempty list of blank records.
- **Method:** Add offline regression tests for placeholder records, empty lookup and search responses, and a populated item with zero count.
- **Actual:** The earlier wrapper passed through blank records. The revised wrapper reports all-placeholder results as HTTP 502 (`upstream_placeholder_data`), preserves genuine empty results and accepts populated items with zero count.
- **Conclusion:** HTTP success alone cannot establish valid data; zero count alone is not an error.
- **Remaining uncertainty:** The server-side explanation for placeholders remains unknown.

### Experiment 5 — Manual browser baseline

- **Hypothesis:** The ordinary browser still produces usable data with the tester key active during the investigation.
- **Method:** Manually use the normal UI and observe an Amsterdam suggestion and its posts.
- **Actual:** I saw the Amsterdam suggestion and clicked it. The UI displayed posts. An earlier Amsterdam recording also captured this workflow.
- **Conclusion:** Meaningful results were available through the normal browser.
- **Remaining uncertainty:** I observed the browser and Python runs at different times and under different network conditions.

### Experiment 6 — Unmodified automated browser

- **Hypothesis:** A standard automated browser can establish a functional session.
- **Method:** One headless browser experiment on December 25, 2026, with no attempt to disguise automation.
- **Actual:** Playwright received HTTP 403 during session creation. No lookup or search was sent. A normal browser recording a few minutes later returned meaningful lookup and search responses using the same key.
- **Conclusion:** The automated browser run did not establish live compatibility. Key expiry is not a sufficient explanation for the observed contrast.
- **Remaining uncertainty:** The cause of the refusal and its relationship to the Python placeholder responses remain unknown.

### Experiment 7 — Validate the complete search query

- **Hypothesis:** The placeholder response might reflect an invalid complete city name.
- **Method:** Inspect a normal-browser New York recording from December 25, 2026.
- **Expected:** If the full query is invalid, the browser should also fail to return a usable place.
- **Actual:** Selecting the browser suggestion returned 20 posts from a reported total of 187. I compared the lookup responses below using the field mapping for each capture.

| Source for `new york` | Bytes | Type | ID | Label | Count |
| --- | ---: | --- | ---: | --- | ---: |
| Browser capture 4 | 27 | place | 140 | New York | 187 |
| Python run A | 18 | place | 0 | `""` | 0 |
| Python run B | 19 | place | 0 | `""` | 0 |

#### Response examples for `new york`

The HTTP details describe the upstream Protobuf response. Each JSON block shows the first suggestion after decoding, with the surrounding `items` array omitted.

**Browser response (capture 4)**

```text
HTTP 200
Content-Type: application/x-protobuf
Size: 27 bytes
```

```json
{
  "id": 140,
  "label": "New York",
  "type": "place",
  "count": 187
}
```

**Python response (run A)**

```text
HTTP 200
Content-Type: application/x-protobuf
Size: 18 bytes
```

```json
{
  "id": 0,
  "label": "",
  "type": "place",
  "count": 0
}
```

**Python response (run B)**

```text
HTTP 200
Content-Type: application/x-protobuf
Size: 19 bytes
```

```json
{
  "id": 0,
  "label": "",
  "type": "place",
  "count": 0
}
```

The [raw Python responses](README.md#known-limitation-live-data) contain the string `place`, two zero integers and an empty string. This explains why decoding produced blank records. Size alone would not establish that.

- **Conclusion:** The query itself has a valid answer in the normal browser.
- **Remaining uncertainty:** Client and network configurations differed; the cause was not isolated.

### Experiment 8 — Compare advertised limits with assignment targets

I compared the advertised limits with the required sustained rates. The browser capture showed a lookup limit of 90 with scope `ip` and a search limit of 10 with scope `ip-device`. Both reported a reset value of 60. A single reset value does not establish the length of the quota window.

The targets are 1,200 lookups and 300 searches per minute. Assuming 60-second windows, ten independent quotas per operation and one upstream request per operation, the corresponding estimates are 900 lookups and 100 searches per minute. Paginated searches may require multiple requests.

No live load test was performed. Enforcement behavior, quota independence, sustainable successful throughput and the impact of pagination remain unverified. Local rate scheduling is not a measurement of server capacity.

### Experiment 9 — Free-text matching

- **Method:** Inspect the recorded `smooth early moment` search.
- **Actual:** Autocomplete returned no suggestions. The search returned 20 posts from a reported total of 61, with a continuation value. All 20 contained the three words; only one contained the exact phrase.
- **Conclusion:** The observed page is consistent with matching all words without requiring their exact order. A genuine no-match lookup differs from a nonempty placeholder response.
- **Remaining uncertainty:** Only one query and one page were examined.

### Experiment 10 — Device-environment hypothesis

- **Hypothesis:** Differences in device-related information account for the blank responses.
- **Method:** I reviewed a logged Python lookup for `new york` that used device values from a browser recording.
- **Actual:** Validation was reported as successful, but the lookup again contained a blank place record.
- **Conclusion:** The tested device-environment change was not sufficient to produce meaningful results.
- **Remaining uncertainty:** This single observation leaves the contribution of device information to server decisions unresolved.

### Experiment 11 — New York replay and independent runtime comparison

- **Hypothesis:** Data is lost while converting recorded responses to the wrapper's JSON format.
- **Method:** Replay six recorded New York lookups and the first search through FastAPI. Separately compare both JavaScript engines offline using a second New York fixture set.
- **Actual:** All six lookups included ID 140. The first page preserved all 20 post IDs, texts, order and continuation value. Both engines produced identical JSON for the 27-byte lookup and 4,757-byte search fixture.
- **Conclusion:** The wrapper preserved the tested archived data. Live Python responses differed before local processing.
- **Remaining uncertainty:** Offline replay cannot explain live response restrictions.

### Experiment 12 — Isolate lookup from search

- **Hypothesis:** Search failure is solely a consequence of invalid lookup IDs.
- **Method:** I supplied Amsterdam's known place ID directly to search. In a separate [offline transport test](chirp-python-api/tests/test_search_transport.py), I captured the outgoing request generated by FastAPI.
- **Actual:** The live response contained five blank posts with a reported total of zero. The offline test verified that the first page forwarded only `{"place_id":120}`. The wrapper kept `max_pages` local and omitted the first-page cursor.
- **Conclusion:** A valid identifier alone did not resolve the observed live search problem.
- **Remaining uncertainty:** No server-side cause was established.

### Experiment 13 — Compare recorded and live hashtag lookup

- **Hypothesis:** The blank records might be specific to place lookups.
- **Method:** I compared the recorded demo and the live wrapper for `sunri`, checking the upstream response and the wrapper's HTTP status separately.
- **Expected:** A usable hashtag suggestion should include a label and an ID that can be passed to search.
- **Recorded result:** The demo returned `#sunrise`, ID 42798, count 1,910. Three recorded search pages contained 60 distinct posts, all tagged with sunrise. A continuation cursor remained.
- **Live result:** The upstream response contained one blank hashtag. FastAPI rejected it and returned HTTP 502.

**Python response for `sunri` (upstream HTTP details and decoded item)**

```text
HTTP 200
Content-Type: application/x-protobuf
Size: 21 bytes
```

```json
{
  "id": 0,
  "label": "",
  "type": "hashtag",
  "count": 0
}
```

**FastAPI response to the caller**

```text
HTTP 502 Bad Gateway
```

```json
{
  "error": "upstream_placeholder_data",
  "message": "All 1 upstream records were blank"
}
```

- **Conclusion:** The problem also affected a hashtag. The wrapper correctly distinguished a blank record from an empty result set.
- **Remaining uncertainty:** The lookup provided no usable ID for a live follow-up search. The recorded pages establish neither full pagination nor live availability.

### Experiment 14 — Proxy connectivity verification

- **Hypothesis:** The selected proxy might be unreachable or unable to reach Chirp's public homepage.
- **Method:** On December 25, 2026, I used curl in PowerShell to compare my public IP address with and without one supplied proxy. I then requested the public Chirp homepage through the same proxy.
- **Expected:** The proxied IP should match the selected proxy and differ from the direct IP. The homepage should return HTTP 200.

I replaced the proxy address and username with placeholders below. curl prompted for the password interactively.

```powershell
curl.exe -sS https://api.ipify.org
curl.exe -sS -x "http://<PROXY_HOST>:<PORT>" -U "<USERNAME>" https://api.ipify.org
curl.exe -sS -o NUL -w "%{http_code}" -x "http://<PROXY_HOST>:<PORT>" -U "<USERNAME>" https://chirp.clerix.io/
```

**Observed results (addresses redacted)**

| Check | Result |
| --- | --- |
| Direct public IP | Address A |
| Public IP through the proxy | Address B, different from A and matching the selected proxy |
| Chirp homepage through the proxy | HTTP 200 |

- **Conclusion:** curl used the expected exit address for the IP check and reached the public homepage through the selected proxy.
- **Remaining uncertainty:** This check covered one proxy. It did not verify the Python wrapper's network path or test lookup and search. The cause of the blank records remains unresolved.

## 11. Testing and reproducibility

The recorded mode is an offline demonstration, explicitly marked with `x-chirp-data: recorded`. It must not be confused with the live provider.

| Check | Reported result |
| --- | --- |
| Amsterdam archived lookup and first search page | Passed |
| New York archived lookups and first search page | Passed |
| Post IDs, texts, order and continuation preservation | Passed for tested pages |
| QuickJS/Chromium decoder equivalence | Passed for matched Amsterdam and New York fixtures |
| Empty-result controls | Passed |
| Placeholder response handling | Passed offline |
| Proxy connectivity | Passed for one proxy using curl and the public homepage |
| Live meaningful lookup | Not established |
| Live meaningful search | Not established |
| Live load testing | Not performed |

The [test log](docs/TEST_RESULTS.md) records two offline runs using the same installed dependencies and the [unittest command](README.md#tests).

| Environment | Passed | Skipped | Failed |
| --- | ---: | ---: | ---: |
| Local project with both HAR captures | 23 | 0 | 0 |
| Temporary copy of the app and tests without HAR files or `.env` | 21 | 2 | 0 |

Only the Amsterdam and New York HAR replays were skipped in the temporary copy. All five demo tests passed in both runs. A fresh installation from a Git clone remains unverified.

## 12. Requirement coverage

The table distinguishes manual testing in Google Chrome and analysis of captured HAR responses from offline FastAPI replay and live Python integration. Browser evidence does not establish that the Python API satisfies the corresponding requirement.

| Requirement | Evidence and status |
| --- | --- |
| Place lookup and IDs | Verified through manual Google Chrome testing and HAR response analysis; selected captures also replayed offline through FastAPI |
| Hashtag lookup and IDs | Recorded `sunri` returned `#sunrise`. Live lookup returned a blank hashtag and the wrapper raised HTTP 502. |
| People lookup and IDs | Observed through manual Google Chrome testing and HAR response analysis; live Python retrieval not verified |
| Search by place ID | Verified through manual Google Chrome testing and HAR response analysis; selected archived first pages replayed offline through FastAPI |
| Search by hashtag ID | 60 distinct tagged posts across three recorded pages. Live Python search remains unverified. |
| Search by person ID | Not verified; the inspected frontend uses free-text search for user selections |
| Free-text search | Verified through manual Google Chrome testing and HAR response analysis; live Python search not verified |
| All supported filters | Exhaustive coverage not verified |
| Pagination | Three pages each recorded during manual Google Chrome testing for New York and sunrise; maximum pagination depth unverified |
| Consistent JSON | Offline FastAPI validation and selected recorded-response replay reported |
| 20 successful lookups/sec | Sustained live throughput not verified |
| 5 successful searches/sec | Sustained live throughput not verified |
| Live Python integration | Session setup and validation succeeded in the logged Python runs. Lookup and search returned unusable records. |

## 13. Remaining limitations

- The cause of the different live responses is unknown. Application-level restrictions, client classification and other differences remain hypotheses, not confirmed explanations.
- Runtime comparison covered selected archived fixtures, not every possible runtime version or malformed payload.
- The browser and live Python experiments were not fully controlled simultaneous comparisons.
- The recorded demo demonstrates the wrapper's behavior on saved data, not current upstream availability.
- Complete filter coverage, exhaustive pagination and sustained successful throughput remain unmeasured.

## 14. Conclusion

The investigation established the main client architecture, search semantics, binary response format, changing field mappings and the distinction between transport-level success and functional data retrieval.

The central methodological result was obtained by combining independent evidence: normal UI behavior, isolated HAR captures, static source analysis, binary inspection and offline differential testing. When the fixed-schema hypothesis failed, I revised it using the frontend evidence. When the Python client returned blank records, I isolated response processing from upstream data retrieval and tested both decoding engines with recorded fixtures.

The current implementation demonstrates meaningful offline replay and response handling. It does not yet satisfy the full live requirements. The remaining research question is why the Python wrapper receives different data from the ordinary browser, and whether a supported backend integration can deliver the required functionality and performance.
