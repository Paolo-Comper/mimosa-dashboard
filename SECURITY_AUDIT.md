# MIMOSA Dashboard — Security Audit Report

**Target:** `mimosa-dashboard` v1.6.0 (Go backend + vanilla JS frontend)  
**Test setup:** Local instance on `127.0.0.1:18080` and host LAN IP `192.168.1.106:18080`, temporary SQLite DB, Playwright browser, direct API probes.  
**Constraints honored:** Source was not modified; only the local test instance and a local TCP listener were used.

---

## Findings Summary

| ID | Severity | Finding |
|---|---|---|
| F-01 | **High** | API has no authentication and listens on all interfaces |
| F-02 | **Medium** | Arbitrary broker connection / SSRF + port scanning |
| F-03 | **Medium** | MQTT data is fully untrusted; default public broker allows injection |
| F-04 | **Medium** | Unbounded payload/import/SSE handling enables DoS |
| F-05 | **Low** | DOM self-XSS in sensor autocomplete "new sensor" entry |
| F-06 | **Low** | CSV formula injection via MQTT-derived strings |
| F-07 | **Low** | CSRF gaps: simple POST disconnect, state-changing GET export |
| F-08 | **Info** | `--dev` exposes working directory; missing hardening headers/timeouts |

---

## F-01 — Unauthenticated API exposed on all network interfaces

**Severity: High**

**Affected code**
- `main.go:491` — listener binds `":port"` instead of loopback.
- `api.go:123-133` — all API routes are registered without authentication or authorization.

**Observation**

The server prints and documents `http://localhost:8080`, but actually binds to all interfaces:

```text
LISTEN 0 4096 *:18080 *:* users:(("mimosa",pid=...))
```

The API can be read and modified from the LAN with no credentials:

```bash
curl http://192.168.1.106:18080/api/status
# {"connected":false,...,"versione":"1.6.0",...}

curl -X POST http://192.168.1.106:18080/api/import \
  -H 'Content-Type: application/json' \
  -d '{"records":[{"timestamp":1700000000,"osservatorio":"mimosa","sensore":"s1","pms":{"pm1":1}}]}'
# {"inseriti":1}

curl -X DELETE http://192.168.1.106:18080/api/samples
# {"ok":true}
```

After the unauthenticated `DELETE`, `/api/stats` returned `totale: 0`.

**Impact**

Any host that can reach the machine can:
- read all stored sensor data;
- inject arbitrary records;
- delete all data or exported data;
- change the MQTT broker/topic and persist the change;
- subscribe the server to attacker-chosen topics;
- combine this with F-02 to probe or reach internal systems.

Because there is no `Host`/`Origin` validation, a malicious website can also target the local service via DNS rebinding and defeat the JSON `Content-Type` CSRF protection.

**Recommended fix**

- Bind to `127.0.0.1` / `::1` by default; expose a separate explicit `--host` option only when needed.
- Require an authentication token, even for localhost, or use OS-level local-only access controls.
- Validate `Host` and `Origin`; reject unexpected values.
- Add explicit CORS behavior instead of relying on absence of CORS headers.

---

## F-02 — Arbitrary broker connection / SSRF and port scanning

**Severity: Medium**

**Affected code**
- `mqtt_server.go:78-119` — arbitrary broker URL normalization.
- `mqtt_server.go:123-198` — connects the server to the supplied broker.
- `api.go` — `POST /api/mqtt/connect` exposes this without authentication.

**Proof of concept**

A local HTTP listener was started, and MIMOSA was told to connect to it:

```bash
python3 -m http.server 19000

curl -X POST http://127.0.0.1:18080/api/mqtt/connect \
  -H 'Content-Type: application/json' \
  -d '{"broker":"127.0.0.1:19000","topic":"mimosa/s1/data"}'
# {"error":"timeout di connessione al broker"}
```

The listener received the MQTT `CONNECT` packet:

```text
Bad HTTP/0.9 request type ('\x10"...MQTT...mimosa-server-...')
```

The endpoint is also a reliable port-scan oracle:

```text
127.0.0.1:19001 -> "dial tcp 127.0.0.1:19001: connect: connection refused"
no-such-host.internal -> "dial tcp: lookup no-such-host.internal: no such host"
```

**Impact**

An attacker can make the MIMOSA host initiate TCP or WebSocket connections to arbitrary internal hosts and use error/timing differences for reconnaissance. If an internal MQTT broker is reachable, the attacker can subscribe to it and read the collected messages through `/api/samples`.

**Recommended fix**

- Allowlist broker hosts, or require explicit user confirmation.
- Resolve the host and reject loopback, private, link-local, and multicast addresses unless explicitly permitted.
- Avoid returning raw network errors to clients.
- Add connection rate limits.

---

## F-03 — MQTT data is fully untrusted; default public broker permits injection

**Severity: Medium (deployment-dependent)**

**Affected code**
- `main.go` — default broker is `broker.hivemq.com`.
- `mqtt_server.go:281-...` — `onMessage` accepts any message whose JSON contains a numeric `timestamp`.
- No authentication, signature, or sender verification exists.

**Impact**

When the documented default public broker is used, any Internet client that knows the topic can publish data that MIMOSA stores and displays. The default topic format and example sensor names are documented in the README, making topic guessing easy. This allows:
- fake environmental readings;
- poisoning of historical data;
- high-rate message flooding, causing DB/CPU/disk exhaustion.

The renderer now escapes displayed strings, so this does not directly become XSS, but data integrity is not protected.

**Recommended fix**

- Use a private broker with authentication, ACLs, and TLS by default.
- Restrict subscriptions to expected topics.
- Add application-level message signing or shared-secret validation.
- Rate-limit accepted messages and cap DB growth.

---

## F-04 — Unbounded payload/import/SSE handling enables denial of service

**Severity: Medium**

**Affected code**
- `api.go:269` — `/api/import` accepts up to 64 MiB per request, unlimited records, no rate limit.
- `mqtt_server.go:281` — MQTT messages have no application-level size cap.
- `api.go` — `/api/samples` returns up to 2000 records with full payloads.
- `api.go` — SSE hub has a 64-event buffer per client but no global client cap.
- `main.go:500` — only `ReadHeaderTimeout` is set; no `ReadTimeout`, `WriteTimeout`, or `IdleTimeout`.

**Proof of concept**

A 2 MB payload was accepted and returned verbatim:

```bash
# import record containing a 2,000,000-byte "blob"
curl -X POST http://127.0.0.1:18080/api/import \
  -H 'Content-Type: application/json' --data-binary @big.json
# {"inseriti":1}

curl -o /dev/null -w '%{size_download}\n' \
  'http://127.0.0.1:18080/api/samples?limit=200'
# 2001750
```

**Impact**

An unauthenticated network attacker can fill disk space, cause large memory allocations, force huge API/browser responses, hold slow request bodies open, and open many SSE connections.

**Recommended fix**

- Enforce a strict per-sample payload limit and a maximum number of records per import.
- Rate-limit imports, samples, and MQTT ingestion.
- Set `ReadTimeout`, `ReadHeaderTimeout`, `WriteTimeout`/`IdleTimeout` appropriate to SSE.
- Cap SSE clients and per-client buffered bytes.
- Add DB size quotas / retention.

---

## F-05 — DOM self-XSS in sensor autocomplete

**Severity: Low**

**Affected code**
- `src/sensore.js:77-95` — the "new sensor" branch concatenates `v.etichetta` into `innerHTML` without escaping.

```js
var nomeMostrato = v.tipo === 'nuovo'
  ? 'Aggiungi «' + v.etichetta + '»'
  : evidenziaSensore(v.etichetta, normalizzaSensore(query));
...
sensoreList.innerHTML = html;
```

**Proof of concept**

Entering the following into the sensor field:

```html
zzz<img src=x onerror="window.__selfXss2=1">
```

produced this DOM:

```html
<span class="sensor-name">Aggiungi «zzz<img src=x onerror="window.__selfXss2=1">»</span>
```

and the handler executed:

```text
window.__selfXss2 === 1
```

**Impact**

JavaScript execution in the dashboard origin if a user types or pastes HTML into the sensor field.

This is **self-XSS**, not a confirmed remotely-triggerable stored XSS. Sensor names already present in the archive/API are escaped through `sfuggiSensore()`, and attempts to inject `<img onerror>` through imported sensor names, `pms.pm1`, and map-popup fields did **not** execute. A remote chain could exist only under additional conditions such as failing `localStorage` writes, which was not demonstrated.

**Recommended fix**

- Escape the "new" entry as well:

```js
? 'Aggiungi «' + sfuggiSensore(v.etichetta) + '»'
```

- Or build the menu with DOM APIs and `textContent`.
- Add a restrictive CSP as defense in depth.

---

## F-06 — CSV formula injection through MQTT-derived strings

**Severity: Low**

**Affected code**
- `export.go:174-215` — `osservatorio`, `sensore`, and `gps_source` are written into CSV cells without formula neutralization.
- `api.go:326` — `/api/export` streams the CSV.

**Proof of concept**

Imported record:

```json
{"timestamp":1700000400,"osservatorio":"=1+2+cmd|' /C calc'!A0","sensore":"s3","pms":{"pm1":5}}
```

Export produced:

```csv
1700000400,14/11/2023 23:20:00,=1+2+cmd|' /C calc'!A0,s3,5,...
```

**Impact**

Opening the CSV in a spreadsheet application may evaluate formula/DDE payloads. In current Excel versions this usually requires user confirmation, but it is still an injection class worth fixing. The same applies to `virtual_gps.source` written to the `gps_source` column.

**Recommended fix**

Prefix any cell beginning with `=`, `+`, `-`, `@`, tab, or carriage return with a single quote (`'`), or sanitize topic/payload-derived strings before CSV export.

---

## F-07 — CSRF gaps despite the JSON Content-Type protection

**Severity: Low**

**Affected code**
- `api.go:247` — `POST /api/mqtt/disconnect` accepts a body without `Content-Type` validation.
- `api.go:326`, `369`, `404` — `GET /api/export` marks records as exported.

**Proof of concept**

A simple cross-site form-style request is accepted:

```bash
curl -X POST -H 'Content-Type: application/x-www-form-urlencoded' \
  --data 'x=1' http://127.0.0.1:18080/api/mqtt/disconnect
# 200 {"connected":false,...}
```

The GET export has a side effect:

```text
before: {"totale":1,"esportati":0}
GET /api/export?format=json&osservatorio=mimosa&sensore=s1
after:  {"totale":1,"esportati":1}
```

**Impact**

An attacker-controlled webpage can disconnect monitoring and mark records as exported via simple GET/POST requests. Combined with the "Cancella esportati" button, this could contribute to data loss through user action.

The previously added `Content-Type: application/json` protection **is effective** for `/api/import` and `/api/mqtt/connect`:

```text
POST /api/import with text/plain -> 400
OPTIONS /api/mqtt/connect from foreign Origin -> 404 (preflight fails)
```

But the CSRF protection is incomplete.

**Recommended fix**

- Require `application/json` for `/api/mqtt/disconnect` as well, or use a CSRF token.
- Make export a `POST` or ensure `GET` is side-effect free.
- Validate `Origin`/`Host` and add CSRF tokens for state-changing operations.

---

## F-08 — Hardening observations

**Severity: Informational**

- `main.go:467`: `./mimosa --dev` serves the entire working directory. That exposes `mimosa.db`, source files, and potentially `.git` if the server is reachable from the network.
- API responses do not include `Content-Security-Policy`, `X-Content-Type-Options` (for dynamic responses), or other defensive headers.
- `main.go:500`: missing read/write/idle timeouts beyond `ReadHeaderTimeout`.

**Recommendation:** Restrict `--dev` to loopback, exclude the database and repository metadata, add security headers, and add appropriate timeouts.

---

## Verified Previous Fixes and Unsuccessful Attacks

### Stored XSS in table and map popup — fixed

Imported records containing:

- sensor name: `<img src=x onerror="window.__sensorXss=1">`
- `pms.pm1`: `<img src=x onerror="window.__pm1Xss=1">`
- `virtual_gps.source`, `accuracy_m`, `sats` with `<img onerror=...>`

rendered in the table as escaped text:

```html
&lt;img src=x onerror="window.__sensorXss=1"&gt;
```

All execution markers remained `0`. The map-popup fields were also escaped, including `ora`, PM values, temperature, humidity, pressure, altitude, and source. The v1.6.0 fix in `src/dashboard.js` and `src/mappa.js` is effective.

### Content-Type CSRF protection — effective for import/connect

`text/plain` requests to `/api/import` and `/api/mqtt/connect` returned `400`; a cross-origin preflight returned `404`. The check works for those two endpoints.

### SQL injection — not found

Parameterized probes such as:

```bash
curl -G 'http://127.0.0.1:18080/api/stats' \
  --data-urlencode "osservatorio=' OR 1=1--"
```

returned `totale: 0`, not all records. SQL queries use placeholders; the dynamic SQL fragments are constant strings.

### Path traversal / arbitrary file read — not found

Requests for:

```text
/../etc/passwd
/%2e%2e/%2e%2e/etc/passwd
/..%2f..%2fetc%2fpasswd
/mimosa.db
/main.go
```

all returned `404`. The production server serves only embedded assets.

### Malformed / malicious JSON — no crash or code execution

Records with `pms` as a string, `virtual_gps` with object/array coordinates, and various wrong types did not produce uncaught JavaScript errors. The dashboard displayed `NaN` or `—` for invalid values. The server drops messages without a numeric top-level `timestamp`.

### No RCE or host command injection found

No use of `eval`, `Function`, `document.write`, or attacker-controlled shell commands was found. The only `exec` calls use fixed arguments or integer port values. No path from MQTT/API data to host command execution was identified.

---

## Priority Recommendations

1. **Bind to loopback by default and add authentication** — this alone removes most of the practical attack surface.
2. **Restrict broker connections** to an allowlist and block private/loopback addresses to prevent SSRF.
3. **Do not trust MQTT data**: use a private authenticated broker, ACLs, TLS, and message validation.
4. **Add payload/import/SSE limits, rate limiting, and HTTP timeouts.**
5. **Escape the remaining sensor-menu branch** and add a CSP.
6. **Neutralize CSV formula injection.**
7. **Complete CSRF protection** for disconnect and export.

The application is not trivially exploitable for remote code execution, but the unauthenticated network-exposed API, SSRF capability, and unbounded data handling are significant security issues.
