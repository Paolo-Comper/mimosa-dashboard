# MIMOSA v1.6.1 — Correzioni di sicurezza

Release dell'8 dicembre 2026. Include **solo Linux e Windows**: la versione
macOS non è inclusa perché non è stato possibile testarla.

Questa release chiude i problemi emersi dal security audit interno
(`SECURITY_AUDIT.md`) e dal relativo rapporto di correzione
(`SECURITY_FIX_REPORT.md`). **L'aggiornamento è consigliato a tutti.**

## Correzioni di sicurezza

- **Accesso di rete protetto** — il server ora ascolta solo su `localhost` per
  impostazione predefinita. Per esporlo in rete bisogna indicare `--host` e
  viene richiesta l'autenticazione tramite `--token` o la variabile
  `MIMOSA_TOKEN` (se manca, viene generato un token casuale e stampato a
  schermo). Il browser usa l'autenticazione HTTP Basic e la riutilizza per API,
  stream SSE ed esportazioni.
- **Protezione da DNS rebinding e CSRF** — vengono validati gli header `Host` e
  `Origin`; le richieste cross-site che cambiano stato vengono rifiutate.
  `/api/mqtt/disconnect` richiede `Content-Type: application/json`.
- **Broker MQTT validato** — gli indirizzi risolti vengono controllati (niente
  indirizzi link-local, multicast o metadata cloud) e l'IP verificato viene
  usato direttamente per la connessione, evitando cambi di destinazione via
  DNS. Con `--broker-allow` è possibile limitare i broker consentiti.
- **Dati MQTT e importazioni validati** — topic, nomi e payload anomali vengono
  scartati; dimensione e numero di record sono limitati per evitare abusi.
- **Protezione da esaurimento risorse** — limite ai client SSE simultanei, rate
  limit sulle API e sui messaggi MQTT, timeout HTTP.
- **Export CSV sicuro** — i valori testuali provenienti dal broker che iniziano
  con `=`, `+`, `-`, `@`, tab o ritorno carrello vengono neutralizzati, evitando
  l'esecuzione di formule nei fogli di calcolo.
- **Self-XSS nell'autocompletamento** — la voce "Aggiungi sensore" escapa
  correttamente il testo digitato.
- **Modalità sviluppo** — `--dev` ascolta solo in locale e serve unicamente i
  file statici della dashboard, senza esporre database o sorgenti.
- **Header di sicurezza** — CSP, `X-Content-Type-Options`, `X-Frame-Options`,
  `Referrer-Policy` e `Permissions-Policy` su tutte le risposte.

## Cambiamenti di comportamento

- L'accesso dalla rete non è più attivo per impostazione predefinita: usare
  `--host 0.0.0.0` (o l'indirizzo desiderato) e un token.
- La marcatura dei record come "esportati" non avviene più durante la `GET`
  `/api/export`: la dashboard usa il nuovo endpoint `POST /api/export/mark`.
  I client che si affidavano al vecchio comportamento devono aggiornarsi.
- I valori testuali esportati in CSV che iniziano con i caratteri indicati
  sopra ricevono un apostrofo iniziale, così i fogli di calcolo li trattano
  come testo.

## Note per l'aggiornamento

- La **1.6.1 sostituisce la 1.6.0**: scarica il nuovo binario.
- Il database `mimosa.db` delle versioni precedenti è compatibile: nessuna
  migrazione.
- Apri sempre l'URL `http://localhost:8080` stampato all'avvio; **non aprire
  `index.html` come file** (le API del server non sono raggiungibili da
  `file://`).
- Per l'uso in rete, scegli un token lungo e casuale e, se possibile, metti
  MIMOSA dietro un reverse proxy HTTPS.
- Se usi il broker pubblico predefinito, chiunque conosca il topic può
  pubblicare dati: per installazioni reali usa un broker privato con TLS,
  autenticazione e ACL.

## Download

| Sistema | File |
| ------- | ---- |
| Windows 64 bit | `mimosa-windows-amd64.exe` |
| Linux 64 bit | `mimosa-linux-amd64` |

## Avvio rapido

**Linux**

```bash
chmod +x mimosa-linux-amd64
./mimosa-linux-amd64
```

**Windows**

Doppio click su `mimosa-windows-amd64.exe`; se compare SmartScreen:
*Ulteriori informazioni* → *Esegui comunque*.

Il browser si apre su `http://localhost:8080`. Se non si apre, copia l'URL
stampato nel terminale e aprilo a mano (non aprire il file `index.html`).

## Checksums SHA-256

```text
91998c8349cba9dc4728fcf24eb81171cc16df6d6ced61694784080264a45d4e  mimosa-linux-amd64
261661655bd1b97ce223ed49b10f600a5d6cf52c213e6c81985c44ae572249ab  mimosa-windows-amd64.exe
```
