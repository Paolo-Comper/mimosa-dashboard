# MIMOSA v1.6.0 — Sicurezza e selezione sensori rinnovata

Release del 4 dicembre 2026. Include **solo Linux e Windows**: la versione
macOS non è inclusa perché non è stato possibile testarla.

## Novità principali

- **Nuovo selettore del sensore** — campo con ricerca e autocompletamento sui
  sensori già presenti nel database. Si può selezionare un sensore esistente
  oppure scriverne uno nuovo; i suggerimenti mostrano solo il nome. Rimossa
  l'opzione "Tutti i sensori": per connettersi è necessario scegliere un
  sensore. Se lo si cancella durante la connessione, la connessione viene
  chiusa in modo coerente.
- **Selettore dell'osservatorio rinnovato** — lista personalizzata con lo
  stesso aspetto del campo Sensore, in tema chiaro e scuro.
- **Interfaccia senza emoji** — icone SVG e indicatori tipografici al posto
  delle emoji: più coerenti e leggibili su tutti i sistemi.
- **Menu Esporta sempre visibile** — su schermi bassi o con tabella vuota il
  menu si apre verso l'alto e resta dentro la finestra.
- **Spaziatura della tabella** — i pulsanti Esporta / Cancella esportati /
  Cancella dati non sono più appoggiati alla tabella.

## Correzioni di sicurezza

- **XSS memorizzato** — i valori provenienti dal topic e dal payload MQTT
  (osservatorio, sensore, misure, coordinate) vengono ora escapati prima di
  essere inseriti nell'HTML di tabella, mappa e messaggi di errore. Un sensore
  con un nome malevolo non può più eseguire script nella dashboard.
- **CSRF sulle API locali** — le richieste con body JSON (`/api/import`,
  `/api/mqtt/connect`) accettano solo `Content-Type: application/json`;
  le richieste "semplici" `text/plain` o `form-urlencoded` vengono rifiutate.

## Correzioni e miglioramenti

- Nuovo endpoint `GET /api/sensori?osservatorio=...` per i suggerimenti.
- Connessione bloccata con un messaggio chiaro se non è stato scelto un
  sensore; il campo viene evidenziato e riceve il focus.
- Popup della mappa riorganizzati con righe ed etichette leggibili.
- Test aggiunti per escaping HTML, filtro dei sensori e validazione del
  `Content-Type`.
- Corretti alcuni dettagli di stile del selettore e delle righe esportate.

## Note per l'aggiornamento

- La **1.6.0 sostituisce la 1.5.1**: scarica il nuovo binario.
- Il database `mimosa.db` delle versioni precedenti è compatibile: nessuna
  migrazione.
- Apri sempre l'URL `http://localhost:8080` stampato all'avvio; **non aprire
  `index.html` come file** (le API del server non sono raggiungibili da
  `file://`).
- Se il broker non risponde sulla porta `1883`, usa `ssl://host:8883` oppure un
  URL `ws://`/`wss://`.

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
eeb1dad29da5cf39823f349d2e837f2d0d69ed5b70c3f7ef773730fbfb9df7ed  mimosa-linux-amd64
61c2cb8bd1b137cd6580d66d07f4cbf8b7b1985be7763c19c9cfbb2c62b91b62  mimosa-windows-amd64.exe
```
