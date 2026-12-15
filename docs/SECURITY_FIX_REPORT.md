# MIMOSA Dashboard — Security Fix Report

**Target:** `mimosa-dashboard` v1.6.0  
**Scope:** fixes for findings F-01 … F-08 of `SECURITY_AUDIT.md`  
**Source changes:** `main.go`, `api.go`, `mqtt_server.go`, `export.go`, `src/sensore.js`, `src/export.js`, new `security.go`, new regression tests.  
**Database schema, MQTT payload format, API response formats and UI layout were left unchanged** except where explicitly noted below.

---

## Summary

| ID | Audit finding | Status | Main controls |
|---|---|---|---|
| F-01 | Unauthenticated API on all interfaces | **Fixed** | Bind loopback by default; authentication + Host/Origin validation when network mode is enabled |
| F-02 | Arbitrary broker connection / SSRF | **Fixed (with residual limitation)** | Reserved-address blocking, DNS pinning, optional broker allowlist |
| F-03 | MQTT data injection | **Mitigated** | Payload/topic validation, size/rate limits; broker-side authentication remains deployment responsibility |
| F-04 | Denial of service | **Mitigated** | Import/payload/SSE limits, API and MQTT rate limits, HTTP timeouts |
| F-05 | Self-XSS in sensor autocomplete | **Fixed** | Escaped the “new sensor” branch; safe DOM paths reviewed |
| F-06 | CSV formula injection | **Fixed** | Formula prefixes neutralised in exported string cells |
| F-07 | CSRF gaps | **Fixed** | JSON requirement for all state-changing POSTs; export marking moved from GET to POST; Origin checks |
| F-08 | HTTP hardening | **Fixed** | Dev mode restricted to loopback + static allowlist, security headers, timeouts, CSP |

All existing Go tests and frontend tests pass. New regression tests cover the security controls.

---

## F-01 — Unauthenticated API / network exposure

### Resolution
- The default listener is now **loopback only**: `--host` defaults to `localhost`, and the server binds both `127.0.0.1` and `::1` so `http://localhost:PORT` works on IPv4-first and IPv6-first systems.
- Network exposure requires an explicit `--host` (for example `--host 0.0.0.0`) and authentication:
  - `--token TOKEN` or `MIMOSA_TOKEN`;
  - if a non-loopback address is selected without a token, a random 64-character token is generated and printed at startup;
  - clients authenticate with HTTP Basic (username ignored, password/token) or `Authorization: Bearer TOKEN`.
- When authentication is enabled it protects the whole site, so the browser shows the Basic-auth prompt once and then reuses it for the dashboard, API, EventSource stream and export links.
- `Host` and `Origin` checks were added:
  - `Host` must be `localhost`, an IP literal, the configured listen host, or the machine hostname. This blocks DNS-rebinding attacks such as `evil.example` resolving to `127.0.0.1`.
  - State-changing requests with a foreign `Origin` are rejected with `403`.

### Files
- `main.go`: `--host`, `--token`, token generation, listener setup, middleware chain.
- `security.go`: `hostConsentito`, `origineConsentita`, `validaHostOrigin`, `tokenValido`, `autenticazione`, `indirizziAscolto`.

### Verification
```text
Default start:
  Ascolto su: 127.0.0.1:18081, [::1]:18081
  LAN request to 192.168.1.106:18081 -> connection refused
  http://localhost:18081/api/status -> 200

Network mode with --host 0.0.0.0 --token testtoken:
  unauthenticated LAN request -> 401
  Basic mimosa:testtoken -> 200
  Bearer testtoken -> 200

Host: evil.example -> 421
Origin: http://evil.example on POST -> 403
```

---

## F-02 — SSRF / arbitrary broker connections

### Resolution
- Broker hostnames are resolved before connecting; the resolved IP is validated and then **pinned into the broker URL**. MQTT/TLS/WebSocket connections therefore use the checked IP, preventing DNS rebinding between validation and connection.
- The following destinations are always rejected:
  - unspecified addresses (`0.0.0.0`, `::`);
  - link-local unicast and multicast (`169.254.0.0/16`, `fe80::/10`), including cloud metadata addresses;
  - multicast, interface-local multicast and broadcast addresses.
- Loopback and private addresses remain allowed because a local/private MQTT broker is a legitimate MIMOSA deployment. Remote abuse is removed by F-01 (loopback bind + authentication).
- An optional `--broker-allow host,IP,CIDR,...` allowlist adds an explicit restriction when required.
- SNI and WebSocket `Host` headers keep the original broker hostname even though the dialled address is the pinned IP.

### Files
- `security.go`: `ipBrokerVietato`, `hostInAllowlist`, `risolviBroker`, `pinBrokerURL`.
- `mqtt_server.go`: `connetti` validates/pins before creating the Paho client; TLS `ServerName` and WebSocket `Host` use the original host.

### Verification
```text
POST /api/mqtt/connect {"broker":"169.254.169.254:80",...}
-> {"error":"destinazione broker non consentita: 169.254.169.254"}

POST /api/mqtt/connect {"broker":"127.0.0.1:19001",...}
-> connection refused (legitimate local broker path preserved)
```

### Residual limitation
Private-range brokers are intentionally allowed unless `--broker-allow` is set. With the API bound to loopback and authenticated in network mode, this is an authorised local configuration choice rather than a remote SSRF primitive.

---

## F-03 — Untrusted MQTT data

### Resolution
- Every incoming MQTT message is validated before storage:
  - topic length ≤ 1024 bytes, no control characters, no `+`/`#` wildcards in a published message;
  - observatory and sensor names non-empty, ≤ 512 bytes, no control characters;
  - payload is a JSON object with a finite numeric `timestamp`;
  - known branches (`pms`, `dht22`, `bme280`, `virtual`, `gps`, `virtual_gps`, `gps_network`) must be objects or `null`;
  - payload size ≤ 256 KiB.
- MQTT ingestion is rate-limited to 1000 accepted messages/second; excess messages are dropped without blocking the server.
- Broker authentication remains possible through broker URL userinfo, e.g. `tcp://user:password@host:1883` or `ssl://user:password@host:8883`, without changing the configuration format.

### Files
- `security.go`: `testoSenzaControlli`, `validoNomeMQTT`, `validoPayloadGrezzo`, `validoMessaggioMQTT`.
- `mqtt_server.go`: `onMessage` uses the validator and rate limiter.

### Verification
Legitimate old/new payloads are still accepted. Invalid branch types, arrays, missing timestamps, wildcard topics, control characters and oversized payloads are rejected. Regression test: `TestOnMessageAccettaMessaggiLegittimi`.

### Residual limitation
MQTT-level authenticity is still the broker's responsibility. Using the documented default public broker (`broker.hivemq.com`) still allows anyone who knows the topic to publish data. For production, use a private broker with TLS, authentication, ACLs, and ideally application-level message signing.

---

## F-04 — Denial of service

### Resolution
- `/api/import`:
  - body limited to 16 MiB;
  - maximum 50 000 records per request;
  - each payload limited to 256 KiB;
  - invalid branch types are skipped.
- MQTT payloads limited to 256 KiB and rate-limited to 1000/s.
- SSE clients capped at 128 simultaneous connections; excess connections receive `503`.
- API requests limited to 300 per 10 seconds per source IP, returning `429`.
- HTTP server now has `ReadHeaderTimeout` 10 s, `ReadTimeout` 30 s and `IdleTimeout` 120 s. `WriteTimeout` is intentionally unset so SSE streams are not cut off.
- The existing 2000-record cap on `/api/samples` remains in place.

### Files
- `security.go`: limits, `limitatore`, `limitaRichiesteAPI`.
- `api.go`: import limits, SSE client cap.
- `mqtt_server.go`: MQTT rate limit.
- `main.go`: HTTP timeouts.

### Verification
```text
50 001 import records -> 400
2 MB / >256 KiB record -> skipped
SSE connection held >45 s -> still alive (ping events continue)
```

### Residual limitation
Repeated legitimate imports or continuous MQTT collection can still grow the database. Rate limits reduce abuse but no automatic retention/quota was added to avoid silently deleting user data. A deployment that needs a hard disk quota should enforce it at the filesystem/container level.

---

## F-05 — Self-XSS in sensor autocomplete

### Resolution
The “new sensor” entry now escapes the user-typed label exactly like the existing-sensor entries:

```js
'Aggiungi «' + sfuggiSensore(v.etichetta) + '»'
```

Other rendering paths were reviewed:
- table rendering already uses `sfuggiHTML`;
- map popups already escape all untrusted fields;
- observatory labels use `textContent`;
- warning messages use static markup or escaped error text.

### Files
- `src/sensore.js`.

### Verification
Browser test with:
```html
zzz<img src=x onerror="window.__selfXssFix=1">
```
produced escaped markup (`&lt;img …&gt;`) and the marker stayed `0`. New frontend regression test: `tests/sicurezza.test.js`.

---

## F-06 — CSV formula injection

### Resolution
String cells derived from MQTT/API data (`osservatorio`, `sensore`, `gps_source`) are neutralised when they start with `=`, `+`, `-`, `@`, tab or carriage return by prefixing a single apostrophe. Normal values are unchanged.

### Files
- `export.go`: `neutralizzaFormulaCSV`, used in `rigaCSV`.

### Verification
```csv
1700000000,14/11/2023 23:13:20,'=1+2+cmd|' /C calc'!A0,s1,1,...
```
Regression test: `TestNeutralizzaFormulaCSV`.

### Behaviour change
A legitimate string that begins with one of those characters (for example a sensor literally named `-test`) is exported with a leading apostrophe so spreadsheets treat it as text. The visible value remains the same.

---

## F-07 — CSRF

### Resolution
- `POST /api/mqtt/disconnect` now requires `Content-Type: application/json`, like connect/import.
- All state-changing requests with a foreign `Origin` are rejected.
- `GET /api/export` is now side-effect free: it only streams data.
- Export marking moved to a new `POST /api/export/mark` endpoint. The frontend calls it after starting the downloads, preserving the “Esportati” counter workflow.
- DELETE operations remain non-simple requests and are additionally protected by the Origin/Host checks.

### Files
- `api.go`: `handleDisconnect`, `handleExport`, new `handleExportMark`, route registration.
- `src/export.js`: calls `/api/export/mark`.
- `security.go`: Origin validation.

### Verification
```text
POST /api/mqtt/disconnect with form-urlencoded -> 415
POST /api/mqtt/disconnect with application/json -> 200

GET /api/export -> no change to exported counter
POST /api/export/mark -> records marked as exported
```

### Behaviour change
Legacy clients that relied on `GET /api/export` marking records must call `POST /api/export/mark` instead. The bundled dashboard was updated, so normal users see no difference.

---

## F-08 — HTTP hardening

### Resolution
- `--dev` is forced to loopback even if `--host` requests a network address.
- `--dev` serves only `index.html`, `styles.css`, `/src/*` and `/res/*`; database files, Go sources, `.git` metadata and arbitrary working-directory files return `404`.
- Security headers added to every response:
  - `Content-Security-Policy` (self-only scripts/styles/images plus map-tile HTTPS, `object-src 'none'`, `base-uri 'self'`, `frame-ancestors 'self'`);
  - `X-Content-Type-Options: nosniff`;
  - `X-Frame-Options: SAMEORIGIN`;
  - `Referrer-Policy: no-referrer`;
  - `Permissions-Policy` disabling geolocation/microphone/camera;
  - `X-Permitted-Cross-Domain-Policies: none`.
- HTTP timeouts added as described in F-04.

### Files
- `main.go`, `security.go`.

### Verification
```text
--dev --host 0.0.0.0 -> forced to 127.0.0.1
GET /main.go     -> 404
GET /mimosa.db   -> 404
GET /            -> 200
```

### Behaviour change
CSP keeps `'unsafe-inline'` for scripts/styles because the existing page uses an inline theme bootstrap and an inline `onclick`. Removing it would require HTML refactoring outside the scope of this fix. The remaining CSP directives still provide meaningful defence in depth.

---

## Tests performed

### Automated
```text
go test ./...        -> ok
go test -race ./...  -> ok
go vet ./...         -> clean
node tests/logica.test.js    -> OK
node tests/sicurezza.test.js -> OK
```

New regression tests include:
- `TestIndirizziAscolto`
- `TestHostConsentito`
- `TestValidaHostOrigin`
- `TestAutenticazione`
- `TestPinBrokerURL`
- `TestValidoMessaggioMQTT`
- `TestNeutralizzaFormulaCSV`
- `TestImportLimiti`
- `TestImportRifiutaRamiNonValidi`
- `TestDisconnectRichiedeJSON`
- `TestExportSenzaEffettiCollaterali`
- `TestSSELimiteClienti`
- `TestFileServerSviluppo`
- `TestOnMessageAccettaMessaggiLegittimi`
- `TestLimitatore`
- frontend sensor-escaping and export-mark tests

### Manual / live
- Default server listens on `127.0.0.1` and `::1`; LAN access refused.
- Dashboard loads from `http://localhost:PORT` with charts, map, spreadsheet and no console/page errors.
- Self-XSS payload rendered escaped; marker not executed.
- Legitimate import, stats, CSV/JSON export and “mark exported” work.
- CSV formula payload neutralised in output.
- Form-urlencoded disconnect rejected; JSON disconnect accepted.
- Metadata/link-local broker rejected; local broker connection attempt preserved.
- Network mode returns `401` without credentials and `200` with Basic/Bearer.
- Host/Origin abuse rejected with `421`/`403`.
- Oversized import rejected; SSE survived beyond 30 s.
- Dev mode source/database requests return `404`.

---

## Compatibility considerations

- **Normal local usage is unchanged:** the app still opens at `http://localhost:PORT`; no login is required for the default loopback deployment.
- **Default network exposure is removed.** Users who need LAN access must pass `--host`; authentication is then mandatory.
- **MQTT format is unchanged.** Legitimate sensor payloads and nested topics continue to work. Only structurally invalid messages are dropped.
- **API paths and response formats are unchanged**, with one addition: `POST /api/export/mark`.
- **Database schema unchanged.**
- **Export workflow unchanged from the user's perspective:** downloads and the exported counter still behave as before.
- **Old browser-storage import:** records with valid JSON objects, numeric timestamps and recognised branch types are still imported. Extremely large imports (>16 MiB or >50 000 records) or records with malformed branch types are skipped/rejected.

---

## Remaining risks and limitations

1. **Public MQTT broker trust:** the default `broker.hivemq.com` remains public. Topic knowledge is enough to publish data. Use a private broker with TLS/authentication/ACLs for production; message signing is not implemented.
2. **Plain HTTP on LAN:** in network mode the token and data travel over HTTP unless a TLS reverse proxy is placed in front. Use a trusted network or HTTPS termination.
3. **Private broker destinations:** loopback/RFC1918 brokers are allowed by design. Set `--broker-allow` if the deployment must restrict them.
4. **CSP allows inline code:** retained for compatibility with the existing page; XSS sinks are escaped, but removing inline allowances would require moving the inline theme script/onclick handler to external files.
5. **Database growth:** rate limits and size caps reduce abuse, but no automatic quota/retention was introduced to avoid deleting user data.
6. **MQTT value ranges:** structure and type are validated, but physical plausibility of measurement values is not enforced, to avoid rejecting legitimate firmware variations.
7. **Authentication brute force:** tokens are compared in constant time; a weak user-supplied token can still be guessed. The generated default token is 256-bit random.
