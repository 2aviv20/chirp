# Chirp — Security Research Write-up

## 1. Executive summary

The objective of this exercise was to investigate an undocumented web application and build an API that exposes its lookup and post-search functionality in a consistent JSON format.

I approached the task by first exploring the application manually, collecting network evidence for individual search scenarios, and correlating that evidence with the frontend JavaScript. I then investigated the binary response format and evaluated different implementation approaches.

The main research finding was that the application uses a dynamically supplied JavaScript runtime associated with its communication protocol and response decoding. My initial assumption that a fixed Protobuf schema would be sufficient did not hold across the captured responses.

The browser research established successful lookup and search behavior, including pagination. Standalone Go and Node.js clients encountered HTTP 403 during session initialization. Local implementation tests were reported as passing, but standalone live connectivity and the required live throughput remain unverified. The Python implementation described in the earlier notes also requires a live acceptance test.

## 2. Scope and requirements

The supplied tester guide defines the following requirements:

- Return matching places, hashtags and people, including their IDs.
- Support 20 lookups per second.
- Search posts using supported identifiers and filters.
- Support 5 searches per second and pagination as far as the platform permits.
- Return a clean and consistent JSON representation.
- Submit source code, run instructions and research notes, including unsuccessful approaches.

The exercise permits normal HTTPS requests and the provided proxy pool. The tester key is time-limited to three hours from its first request. Credentials are excluded from this document and must not be committed to the repository.

## 3. Research methodology

The investigation followed an iterative process:

```text
Application exploration
        ↓
Isolated network captures
        ↓
Network and static source analysis
        ↓
Binary response investigation
        ↓
Hypothesis testing and revision
        ↓
Implementation and validation
```

I used the observed application behavior to establish hypotheses, then compared them against captured traffic and source code. Where a hypothesis failed, I revised it rather than treating a partially successful experiment as a general solution.

The principal tools were Chrome DevTools (Network and Sources), HAR exports, Python, and `blackboxprotobuf`. I also explored Go, Node.js and Python implementation approaches. Local tests were used to separate software behavior from remote-service availability.

## 4. Initial application exploration

Before implementing a client, I opened the feed with the provided tester key and explored the available search functionality manually.

My goal was to understand what the application exposed to a normal user, which entities could be looked up, what information appeared in results, and how additional results were loaded.

The visible search scenarios included:

- Geographic places, including Amsterdam, Berlin, Athens and New York.
- Hashtags, including `#sunrise`.
- People and usernames.
- Free-text search.
- Loading additional pages of results.

This established a functional baseline against which the later source-code and network observations could be compared.

## 5. Network traffic collection

For each search scenario, I cleared the Network log in Chrome DevTools, performed the relevant interaction, and exported the traffic into a separate HAR file.

This kept the experiments isolated and allowed me to revisit the request and response evidence without repeating every interaction during the limited testing window.

The following captures are representative of the investigation:

| Capture scenario | Purpose |
| --- | --- |
| Amsterdam and Berlin | Observe place lookup and search behavior |
| Athens | Compare additional place-search captures |
| `#sunrise` | Observe hashtag search |
| Username search | Investigate people lookup and search behavior |
| Free-text search | Observe text-based search |
| New York, Load More twice | Examine pagination behavior |

The retained Amsterdam and Berlin HAR files contain successful HTTP 201 and HTTP 200 API responses. The New York capture contains three successful binary POST responses, consistent with the initial search and two additional pages.

The captures contain sensitive session and authentication material and are retained privately rather than included as raw files in the public submission.

## 6. Network and frontend analysis

After establishing the browser baseline, I examined the network request flow and the frontend files `app.js` and `index.html`.

I focused on the responsibilities of the client code: tester-key handling, session state, application initialization, validation, communication, response processing, rendering and pagination.

The frontend was particularly useful for distinguishing what the browser actually does from what could only be inferred from the visible interface.

### 6.1 Application architecture

The investigation identified distinct responsibilities in the client:

| Component | Observed responsibility |
| --- | --- |
| Request layer | HTTP communication and application headers |
| Session management | Initialization and validity tracking |
| Runtime initialization | Loading dynamically supplied JavaScript |
| Validation | Client-side challenge processing |
| Response processing | JSON and binary response handling |
| Search interface | Query selection, rendering and pagination |

This architecture explained why a conventional JSON REST wrapper alone was not an adequate model of the application.

### 6.2 Search semantics

The frontend distinguishes place and hashtag selections from free-text searches. People can be returned by the lookup functionality, but the inspected user-selection code uses a text search rather than establishing an independently verified author-ID search.

This is an important distinction: the presence of a person ID in a lookup response does not by itself prove that the search endpoint supports filtering by that ID.

### 6.3 Pagination

The browser retains pagination state and uses the continuation value returned by the application when loading more results.

The New York capture includes an initial search and two additional successful binary POST responses. This demonstrates observed browser pagination, not exhaustive traversal of all possible result sets.

## 7. Binary response investigation

### Initial observation

The network captures showed that lookup and search responses were returned with the content type `application/x-protobuf`, rather than ordinary JSON. The HAR representation of these responses required Base64 decoding before binary inspection.

### Initial hypothesis

I initially investigated whether the responses could be interpreted using a fixed Protobuf schema inferred from captured messages.

### Experiment

I used Python and `blackboxprotobuf` to inspect the binary payloads without an existing schema. This provided partial visibility into the message contents and inferred field types.

I compared the resulting structures across different captures instead of assuming that the first successful interpretation would generalize.

### Result and revised hypothesis

The initial approach revealed recognizable application data, but field mappings were not consistent across the samples examined. A mapping inferred from one capture was therefore not sufficient evidence of a stable schema.

I rejected the fixed-schema assumption and returned to the frontend analysis to investigate how the browser interpreted those same responses.

### Main finding

The frontend associates response decoding with dynamically loaded JavaScript. The earlier research notes also record differences in field mappings between captured runtime versions.

This explained why the initial schema-inference approach was limited and why the response format could not be treated as a conventional static Protobuf contract.

The finding is based on offline analysis of captured material and frontend source. It should not be interpreted as proof of successful standalone live protocol compatibility.

## 8. Standalone client experiments and dead ends

The following experiments were useful for distinguishing confirmed behavior from unresolved hypotheses. The standalone-client results are based on the recorded development-session outputs; the browser baseline is supported by retained HAR evidence.

| Experiment | Result | Conclusion |
| --- | --- | --- |
| Schema-less Protobuf decoding | Partial interpretation | Useful for exploration, insufficient to establish stable field semantics |
| Fixed Protobuf field mappings | Inconsistent across captures | Rejected the fixed-schema assumption |
| Go HTTP client | HTTP 403 | Standalone live session initialization not established |
| Go with modified User-Agent | HTTP 403 | The tested User-Agent change alone did not resolve the refusal |
| Node.js HTTP client | HTTP 403 | Changing the client runtime alone did not resolve the refusal |
| Node.js through one supplied proxy | HTTP 403 | The tested proxy did not resolve the refusal |
| Mock-server development | Local test infrastructure | Useful for isolated testing, but not evidence of remote compatibility |

The proxy experiment was limited to one supplied proxy; it does not establish the behavior of the entire pool.

The contrast between the successful browser captures and the standalone-client refusals establishes a difference in observed behavior. It does not establish which server-side mechanism caused that difference. No specific TLS, HTTP or browser fingerprinting mechanism has been confirmed as the cause.

### Time management

I initially developed a mock server to support isolated integration testing. Given the three-hour testing window, I deprioritized additional mock development in favor of investigating the actual application and the unresolved live-access issue.

In hindsight, establishing standalone live connectivity earlier would have reduced the risk of investing implementation time before resolving the principal integration dependency.

## 9. Implementation and testing

The implementation work was organized around separating the public API, input validation, lookup and search handling, pagination, response normalization, transport and tests.

The earlier Python notes describe an asynchronous HTTP client, shared session state, rate-limiting components and normalized JSON output. Earlier Go and Node.js iterations also explored the API architecture and local integration testing. These are implementation descriptions, not a claim that every version is complete or that the final repository has been independently verified.

Local tests are valuable for checking input handling, pagination, response organization and failure handling without requiring a live service. They do not prove remote protocol compatibility.

The target request rates of 20 lookups and 5 searches per second are requirements, not measured live results. Request scheduling and successful local tests alone do not establish sustained successful throughput against the actual service.

## 10. Requirement coverage

| Requirement | Evidence / current status |
| --- | --- |
| Place lookup and IDs | Observed in browser research and documented in captured-response analysis |
| Hashtag lookup and IDs | Observed in browser research |
| People lookup and IDs | Observed in browser research |
| Search by place ID | Observed in browser research |
| Search by hashtag ID | Observed in browser research |
| Search by person ID | Not independently verified |
| Free-text search | Observed in browser research |
| All supported filters | Exhaustive coverage not verified |
| Pagination | Initial page and two additional pages observed in browser |
| Consistent JSON | Local implementation and offline validation reported |
| 20 successful lookups/sec | Live throughput not verified |
| 5 successful searches/sec | Live throughput not verified |
| Standalone live integration | Go and Node.js session initialization refused with HTTP 403; Python live acceptance pending |

## 11. Live validation status

A renewed tester key is required for the next live validation session. Until that validation is performed, the current status remains partial.

The final submission should record the actual tested implementation version, the date of the test, whether live lookup and search succeeded, the verified filter and pagination coverage, and measured successful throughput. Any failures or limitations should remain visible in the report.

No unperformed live validation is represented as a successful result in this document.

## 12. Conclusion

The investigation established the application's main client-side architecture, the relationship between browser interactions and network traffic, the binary response format, and the limitations of a fixed-schema interpretation.

The most significant methodological lesson was the value of combining independent evidence sources: UI behavior, isolated network captures, static source analysis and binary inspection. Revisiting the source after the initial Protobuf hypothesis failed was central to understanding the application.

The main unresolved issue is standalone live compatibility. The research findings and local implementation work provide a foundation, but the exercise cannot be considered fully completed until live functionality and performance have been verified.
