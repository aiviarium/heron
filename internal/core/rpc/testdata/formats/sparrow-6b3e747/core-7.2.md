### 7.2 Call messages

| Kind | Message | Sent by | Layout |
| --- | --- | --- | --- |
| 16 | `Request` | caller | `[16, call_id, facet_id, method_id, metadata, input]` |
| 17 | `Response` | callee | `[17, call_id, output]` (unary result) |
| 18 | `Item` | either | `[18, call_id, value]` (one stream element) |
| 19 | `End` | either | `[19, call_id, trailers]` (finishes the sender's half) |
| 20 | `Error` | callee | `[20, call_id, status: sigil, message: tstr, details: any / null]` |
| 21 | `Progress` | callee | `[21, call_id, done: uint, total: uint / null, note: tstr / null]` |
| 22 | `Headers` | callee | `[22, call_id, metadata]` (optional, before the first `Item` or `Bytes`) |
| 23 | `Cancel` | caller | `[23, call_id, status: sigil]` |
| 24 | `Credit` | either | `[24, call_id, amount: uint]` (bytes) |
| 25 | `Bytes` | either | `[25, call_id, token: uint, data: bstr, fin: bool]` |

`metadata` and `trailers` are `{ * symbol => any }`. Core keys use reserved sigils; applications use their own sigils or text keys. Unknown keys MUST be ignored.

| Sigil | Key | Type | Meaning |
| --- | --- | --- | --- |
| 32 | `deadline` | uint | Milliseconds the caller will wait. The callee answers `Error(deadline_exceeded)` when it passes. |
| 33 | `trace` | bytes | W3C `traceparent` packed into 26 bytes: version (1), trace ID (16), parent ID (8), flags (1). |
| 34 | `(reserved)` | — | Reserved. (Rule 1 of section 6.6 already prevents a peer from using IDs its partner has not acknowledged.) |
| 35 | `credit` | uint | Initial credit in bytes the caller grants for the callee's half, replacing the default. Any value is allowed; 0 makes the callee wait for a `Credit`. |
| 36 | `context` | bytes | Hub Profile: opaque call context issued by a hub (section 10.6). |
| 37 | `principal` | string | Hub Profile: the principal a forwarded call acts for (section 10.6). |
| 38 | `groups` | array of strings | Hub Profile: the groups the hub holds for that principal (section 10.6). |

