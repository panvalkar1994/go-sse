# Bare-bones Server-Sent Events (SSE)

Minimal Go + static HTML to **read again when prepping for system design**—one place that shows *what* SSE is at the wire, not a framework abstractions.

## What is SSE (interview one-liner)

**Server-Sent Events** = the browser opens a **normal HTTP request**; the **server never finishes the response** and instead **pushes** lines of text in a defined format. The response stays **unidirectional: server → client** (no frames back over the same connection). For a server clock or live feed, the client is already “there”; it does not need to poll.

## The wire format (this is the core)

HTTP stays open. The body is a stream of **UTF-8 text** events. A minimal event that carries a payload is:

```http
data: <your string>

```

(Blank line ends the event. Multiple `data:` lines are joined with newlines. Optional fields: `id:`, `event:`, `retry:`.)

This repo’s server only sends a **default** message (no `event:` name), so the browser’s `EventSource` fires `message` and puts the text in `event.data`.

## What the browser does

- `new EventSource('/sse')` = **one long-lived GET** to `/sse`.
- Default behavior: the browser may **reconnect** after errors (separate from your app’s fetch logic). Check `onerror` and `readyState` for edge cases; **staleness of last `data`** is often a clearer “is this stream dead?” signal than the raw error events alone.

## What the server does (this repo)

| Piece | Role |
|--------|------|
| `Content-Type: text/event-stream` | Tells the client this is an event stream, not a single page body. |
| `Cache-Control: no-cache` | Stops middle boxes from treating the body as a cacheable document. |
| `Connection: keep-alive` (often implicit) | Keeps the TCP/HTTP path open. |
| **Flush** after each chunk | Buffers (proxies, `ResponseWriter`) may otherwise batch until the buffer fills; for live data you need incremental flush (here: `http.Flusher` after each write). |
| `GET /health` with **200, empty body** | A separate, short request to know “is the *process* up?” if the stream goes quiet. |

`main.go` is intentionally tiny: a loop that sleeps one second, writes one `data:` line, and flushes.

## Run it

```bash
go run .
```

Open [http://localhost:8080](http://localhost:8080). The page shows a clock driven by server time over `/sse`. If the stream is silent for several seconds, the page probes `/health` to distinguish “process down” from “stream stuck but process OK.”

## System design talking points (quick)

| Topic | What to say |
|--------|-------------|
| **Direction** | One-way: server → browser. If the user must send a lot of traffic back, use a **second** channel (normal REST, or WebSocket). |
| **Transport** | **HTTP/1.1** long response or **HTTP/2** stream of DATA frames. Same *idea*; H2 is multiplexed so SSE doesn’t “block the tab” the same way as a naive H1 “one open response” mental model, but the API in the browser is still the same `EventSource`. |
| **vs WebSockets** | **SSE**: HTTP, simple, auto-reconnect story in the browser, text only in the default API. **WebSocket**: full-duplex binary+text, different upgrade handshake, you own reconnection/heartbeats more explicitly. |
| **Proxies / load balancers** | Timeouts, buffering, and `Content-Length: chunked` or streaming behavior can break or delay events—design timeouts and heartbeats, test behind your real path. |
| **Backpressure** | If the server produces faster than the client reads, the server must handle slow clients (queue bounds, drop policy, or disconnect). |
| **Retry** | The stream can include `retry:` (ms). **Exponential backoff + jitter** is the usual pattern for *custom* retry loops and for *server* publishers—see **Theory §4**. |

## Theory (interview prep)

Use this section as a **checklist** before interviews. It is self-contained (no dependency on the code in this repo beyond anchoring ideas).

### 1. Mental model

- The client issues **one HTTP request** (usually **GET**). The server returns **200** and **keeps the response body open**, sending more bytes over time. That is **not** a request/response “one body then close” pattern.
- The stream is a **sequence of events**. Each event is a small **text** document made of **lines**; a **blank line** separates events.
- **Direction:** server → client only on that connection. There is no built-in “send JSON back on the same socket” in the EventSource API. If you need that, you add **normal HTTP calls**, **WebSocket**, or **WebTransport**, etc.

### 2. Event format (lines you should be able to sketch)

Each field is a line. UTF-8. Endings are `\n` (the spec is line-based).

| Field | Meaning (interview) |
|--------|----------------------|
| `data: …` | Payload. If you repeat `data:` on multiple lines, the browser **joins** them with `\n` in `event.data`. |
| `id: …` | If present, the browser can remember it for **reconnection** (`Last-Event-ID` on the next request). **Ordering / resume** discussion starts here. |
| `event: name` | Switch **event type**. Without it, the default is `message` (what `onmessage` listens to in the simple API). |
| `retry: n` | Suggested **minimum** reconnection delay in **milliseconds** (see **Theory §4** for `retry:` vs **exponential backoff + jitter** you implement yourself). |
| `:` (colon with nothing else special) | **Comment / heartbeat line** (sometimes used to keep intermediate proxies from timing out; line starts with `:` in the spec’s comment form). Many tutorials use a minimal line like `: ping` to force some traffic. |

**Event boundary:** blank line (`\n\n`) delimits the end of one event.

**Example to explain verbally:** *“A comment line, then data lines, then blank line—that’s one event. Next chunk does the same.”* You do not need to quote RFC numbers in the room; *lines + blank line* is the bar.

### 3. `EventSource` in the browser (API facts)

- **One URL** per `EventSource`. Constructed with that URL; no custom headers in the **standard** API (that matters for auth—often cookies, query tokens, or a separate subprotocol choice).
- **`withCredentials`:** cookies / CORS can be set; know that **SSE + auth** is a design topic (not always “Authorization header on the stream” because the stock API is limited).
- **Automatic reconnection** after network glitches: the user agent reconnects. On reconnect, it can send **`Last-Event-ID`** if the server had previously sent **`id:`** on events. That is how you support **at-least-once delivery of new events** after a drop, if your server can replay or seek from that id.
- **States:** `CONNECTING`, `OPEN`, `CLOSED`. **`error` does not always mean “give up”**; often the client is between retries. Relying only on `error` to mean “permanent failure” is brittle—interviewers like hearing **staleness / application heartbeats** as a second layer.
- **Text only** in the sense of the DOM API: binary payloads are not first-class; people **base64** in `data` if they must, or they pick **WebSocket**.

### 4. Retry, exponential backoff, and jitter (relevant and common in interviews)

**Why this shows up here:** any long-lived connection drops. The **SSE spec** has a first-class **hint** for wait time; **system design** interviews almost always want **exponential backoff + jitter** for *retries* in general, so you should connect the two.

**Two different layers (say this clearly):**

1. **Browser `EventSource` (stock API)**  
   - On failure, the user agent **reconnects** automatically. The server can send a line **`retry: <milliseconds>`** in any event; that **suggests** a **minimum reconnection time** to wait before trying again. It is a **single suggested delay** (not, by itself, a full “exponential” series in the spec).  
   - The exact **reconnection** algorithm is **browser-dependent**; do not assert fine-grained behavior in an interview—do assert that **`retry:` is optional guidance** and that **reconnect + `Last-Event-ID`** is the resume story when you use `id:`.

2. **Your own loop (non-`EventSource`, or you tear down and reopen manually)**  
   - If you implement “open stream → on error, wait → open again” in **code**, that is the same class of problem as **retries** everywhere: you almost always want **exponential backoff** and **jitter** so you do not **synchronize** with every other client.

**Exponential backoff (concept):** after a failed attempt, increase the wait time by a **multiplicative** factor (e.g. double) up to a **cap**: `wait ≈ min(maxDelay, base × 2^attempt)` (wording in the room is enough; you rarely need a formula on the whiteboard). **Purpose:** give a recovering service **breathing room** and reduce request rate when things are still broken.

**Jitter (concept):** add **randomness** to the wait. **Full jitter** (common pattern to cite): e.g. pick a random delay in `[0, computedWait]` (or a bounded range around the backoff). **Purpose:** if **many** clients fail at the same time (deploy, regional outage, load balancer reset), a **fixed** retry schedule makes them all wake up together—a **thundering herd** that can **re-overwhelm** the system. Jitter **spreads** reconnects in time. **Related name:** *decorrelated jitter* (variations that randomize relative to the *previous* delay) — good to mention as “I’d use jitter, full jitter or decorrelated, depending on what we’re optimizing.”

**What to say about SSE + backoff in one breath:** *“`retry:` in the event stream nudges the browser to wait at least that long. For a **custom** client or a **reconnect** loop we own, I’d use **exponential backoff with jitter** to avoid herding, cap the max delay, and combine with `Last-Event-ID` for replay on the new connection.”*  

**Producers and APIs (interview extra):** the *same* backoff + jitter story applies when **your server** retries publishing to a bus or calling a flaky dependency—not only the browser. Naming that shows **pattern transfer**.

### 5. HTTP layer details worth naming

- **`Content-Type: text/event-stream`:** identifies the **SSE** body format.
- **Caching:** **no-cache / no-store** in practice so intermediaries do not store the infinite body.
- **Framing on the wire:** typically **chunked** transfer; each write becomes a chunk when flushed. **You must flush** in app servers and be aware of **buffering in reverse proxies** (Nginx, ELB, Cloudflare) that can delay *visible* events until a buffer fills unless tuned or disabled for that route.
- **HTTP/2 / HTTP/3:** still “one long stream of data,” but **multiplexed** with other requests in the same connection (H2/H3). The **abstraction** in JS is the same; the “six connections per host” story is mostly **HTTP/1.1**-era.

### 6. Polling, long-poll, SSE, WebSocket (contrast for interviews)

| Pattern | How it works | When it shines | Tradeoff |
|--------|---------------|----------------|----------|
| **Short polling** | `setInterval` GET, full response each time. | Trivial, cacheable. | Wasteful; high latency; lots of requests. |
| **Long polling** | Server **holds** the request open until it has *something* or a timeout, then **closes**; client opens again. | Better than short poll; still HTTP. | Many round trips; re-open overhead; not as clean as a stream for high-frequency **push**. |
| **SSE** | One long response; many **events** in the body. | **One-way** push, simple HTTP semantics, easy in browsers, **reconnect + Last-Event-ID** story. | **Not full-duplex**; one tab can hold a long **GET**; proxies need configuration. |
| **WebSocket** | Upgrade handshake, then **bidirectional** frames, binary and text. | **Chat, games,** low-latency **both** ways. | More to operate (sticker sessions, subprotocol, heartbeats); you often **own** reconnect logic. |

*Interview soundbite:* **SSE = server push over HTTP, one-way, text-first; WebSocket = bidirectional, binary-friendly channel after upgrade.**

### 7. Scalability and system design (what to say under pressure)

- **Open connections = resources:** memory for buffers, file descriptors, goroutines/threads, and kernel TCP state. At scale, you use **event-driven** servers, **backpressure**, and **limits** (max stream duration, max rate, max concurrent subscribers per process).
- **Many subscribers:** the **source of truth** for events is usually a **message bus** or **log** (Kafka, Pulsar, NATS, Redis pub/sub, etc.); app servers **subscribe** and **fan out** to their connected SSE clients. The SSE connection is the **last mile**, not the system of record.
- **Horizontal scale:** a given user’s SSE is tied to **one** process unless you have **sticky sessions** or a layer that can route **stream** connections (often sticky is simpler; shared pub/sub avoids needing every box to know every user’s socket).
- **Load balancer timeouts:** set **read/send timeouts** and **keepalive** to align with your **application heartbeat** (e.g. comment or tiny event every N seconds) so the path is not closed as “idle.”
- **Ordering:** a single **TCP** stream is ordered, but if you **reconnect** and replay from `id`, you must be explicit about **what ordering means** (per partition, per user, per aggregate).
- **Fan-out duplication:** if multiple layers emit the same business event, define **idempotency** and **de-duplication** on the client or via stable **event ids**.

### 8. Reliability (talking points + mini examples)

- **Heartbeats / keep-alive events:** e.g. a comment line or a tiny `data` event on a schedule so the path is demonstrably **alive** even if no business event happened (helps with LBs, NATs, and user perception).
- **Detecting “stuck” vs “down”:** the stream can go quiet while the **process** is up (stuck writer, backpressure) or the **box** is dead. That is why many designs use a **separate liveness** channel (`GET /health` or a tiny HEAD/GET) when the product needs to distinguish *process* up vs *stream* healthy. Be ready to state the **tradeoff** (extra request vs simpler mental model on client).
- **Last-Event-ID and replay:** *example:* *“We assign monotonic `id` per outbox event; on reconnect, the client sends `Last-Event-ID`, the server re-queries from the journal after that id, and may repeat the last id—clients dedupe by id.”*
- **Backpressure:** *example:* *“If we can’t write to a slow client, we cap the queue, drop, or close the connection so we don’t OOM one bad subscriber.”*

### 9. Security and abuse

- **GET stream:** anything that can **open a URL** might trigger a stream; combine with **cookie** auth and **CSRF** story for same-site policy (depends on your auth model; know that **EventSource** does not get arbitrary headers in the default API, so the interview often drifts to **cookie + same-site** or **token in query** with short TTL and care).
- **Exposed URLs:** if the stream URL is leaked, you may leak a **long-lived** read. Prefer **short-lived, scoped** tokens in production stories.
- **Data exposure:** the event payload is to **that** tab origin policy; for multi-tenant feeds, don’t **mix** user visibility on one URL without **authorization** at the edge.

### 10. When you might *not* choose SSE in an interview

- You need **binary** frames at high rate (e.g. video) → **WebRTC**, not SSE.
- You need **tight two-way** gaming or **RPC over one socket** → **WebSocket** or gRPC over **HTTP/2**.
- The environment is **not** a browser (many mobile or IoT paths won’t have `EventSource` on the “device” side of your story unless you add a client library) → you might still stream HTTP body from a server, but the **naming** might shift to “chunked response” or “gRPC stream.”
- Harsh **proxy** environments you cannot configure → validate early.

### 11. Quick self-check (answer out loud in one sentence each)

1. What delimits an SSE *event* in the wire format?  
2. How can a client *resume* after a disconnect?  
3. What is the main *directional* difference between SSE and WebSocket?  
4. Name two things that can **buffer** and delay an SSE stream.  
5. Why might you send **no business data** for several seconds and still need **something** on the wire?  
6. What problem does **jitter** fix when combined with **exponential backoff**?  
7. What does the **`retry:`** line *suggest* in SSE, and how is that different from a custom **backoff** loop you code yourself?

*(Plain-English keys: event boundary; `id` + `Last-Event-ID` / resume; unidirectional vs WebSocket; proxy and app buffering; keepalives; **thundering herd** + **jitter**; **`retry:`** as a hint vs **custom** backoff loop.)*

## Files

- `main.go` — `/sse` event stream, `/health`, static files on `/`.
- `index.html` — `EventSource`, clock UI, and optional `fetch('/health')` when the last event is stale.

## Limitations of this sample

- No `id:` field for *Last-Event-ID* reconnection semantics.
- No `event:` types (only the default `message` channel).
- The SSE loop ignores client disconnect (no `r.Context` cancellation in the handler loop)—fine for a demo; a production handler should stop when the request is canceled.


