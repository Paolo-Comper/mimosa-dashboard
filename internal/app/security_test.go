package app

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIndirizziAscolto(t *testing.T) {
	if got := indirizziAscolto("localhost", 8080); len(got) != 2 {
		t.Fatalf("localhost deve ascoltare su IPv4 e IPv6: %v", got)
	}
	if got := indirizziAscolto("127.0.0.1", 8080); len(got) != 1 || got[0] != "127.0.0.1:8080" {
		t.Fatalf("127.0.0.1 inatteso: %v", got)
	}
	if got := indirizziAscolto("0.0.0.0", 8080); len(got) != 1 || got[0] != "0.0.0.0:8080" {
		t.Fatalf("0.0.0.0 inatteso: %v", got)
	}
}

func TestHostConsentito(t *testing.T) {
	casi := []struct {
		host, ascolto string
		atteso        bool
	}{
		{"localhost:8080", "127.0.0.1", true},
		{"127.0.0.1:8080", "127.0.0.1", true},
		{"[::1]:8080", "127.0.0.1", true},
		{"192.168.1.106:8080", "0.0.0.0", true},
		{"mimosa.local:8080", "mimosa.local", true},
		{"evil.example.com:8080", "127.0.0.1", false},
		{"", "127.0.0.1", false},
	}
	for _, c := range casi {
		if got := hostConsentito(c.host, c.ascolto); got != c.atteso {
			t.Errorf("hostConsentito(%q, %q) = %v, atteso %v", c.host, c.ascolto, got, c.atteso)
		}
	}
}

func TestValidaHostOrigin(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := validaHostOrigin("127.0.0.1", ok)
	casi := []struct {
		nome    string
		metodo  string
		host    string
		origine string
		codice  int
	}{
		{"host valido", http.MethodGet, "127.0.0.1:8080", "", http.StatusOK},
		{"host estraneo", http.MethodGet, "evil.example:8080", "", http.StatusMisdirectedRequest},
		{"post cross-origin", http.MethodPost, "127.0.0.1:8080", "http://evil.example", http.StatusForbidden},
		{"post same-origin", http.MethodPost, "127.0.0.1:8080", "http://127.0.0.1:8080", http.StatusOK},
		{"post senza origin", http.MethodPost, "127.0.0.1:8080", "", http.StatusOK},
		{"get cross-origin innocua", http.MethodGet, "127.0.0.1:8080", "http://evil.example", http.StatusOK},
	}
	for _, c := range casi {
		req := httptest.NewRequest(c.metodo, "http://127.0.0.1:8080/", nil)
		req.Host = c.host
		if c.origine != "" {
			req.Header.Set("Origin", c.origine)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.codice {
			t.Errorf("%s: codice %d, atteso %d (%s)", c.nome, rec.Code, c.codice, rec.Body.String())
		}
	}
}

func TestAutenticazione(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := autenticazione("s3cret", ok)

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("senza credenziali: %d, atteso 401", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Header.Set("Authorization", "Bearer s3cret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Bearer valido: %d, atteso 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("utente:s3cret")))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Basic valido: %d, atteso 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Header.Set("Authorization", "Bearer sbagliato")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("Bearer errato: %d, atteso 401", rec.Code)
	}

	// Senza token configurato l'autenticazione è trasparente (uso locale).
	rec = httptest.NewRecorder()
	autenticazione("", ok).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("token vuoto: %d, atteso 200", rec.Code)
	}
}

func TestPinBrokerURL(t *testing.T) {
	casi := []struct {
		in       string
		ok       bool
		contiene string
	}{
		{"tcp://127.0.0.1:1883", true, "127.0.0.1:1883"},
		{"tcp://127.0.0.1", true, "127.0.0.1:1883"},
		{"tcp://169.254.169.254:80", false, ""},
		{"tcp://0.0.0.0:1883", false, ""},
		{"tcp://224.0.0.1:1883", false, ""},
		{"tcp://[fe80::1]:1883", false, ""},
	}
	for _, c := range casi {
		pinnato, _, err := pinBrokerURL(c.in, nil)
		if (err == nil) != c.ok {
			t.Errorf("pinBrokerURL(%q) err=%v, atteso ok=%v", c.in, err, c.ok)
			continue
		}
		if c.ok && !strings.Contains(pinnato, c.contiene) {
			t.Errorf("pinBrokerURL(%q) = %q, atteso contenere %q", c.in, pinnato, c.contiene)
		}
	}

	// Allowlist esplicita: un host fuori elenco viene rifiutato.
	allow := nuovaAllowlistBroker("10.0.0.0/8,example.org")
	if _, _, err := pinBrokerURL("tcp://127.0.0.1:1883", allow); err == nil {
		t.Fatal("broker fuori allowlist deve essere rifiutato")
	}
	if _, _, err := pinBrokerURL("tcp://10.1.2.3:1883", allow); err != nil {
		t.Fatalf("broker in allowlist rifiutato: %v", err)
	}
}

func TestValidoMessaggioMQTT(t *testing.T) {
	casi := []struct {
		nome  string
		raw   string
		topic string
		ok    bool
	}{
		{"valido", `{"timestamp":1794094757,"pms":{"pm1":4}}`, "mimosa/s1/data", true},
		{"timestamp intero", `{"timestamp":1}`, "mimosa/rpi-zero-1/data", true},
		{"topic annidato", `{"timestamp":1}`, "/uniurb/test/marconi0/esp32/data", true},
		{"senza timestamp", `{"pms":{"pm1":4}}`, "mimosa/s1/data", false},
		{"non oggetto", `[1,2,3]`, "mimosa/s1/data", false},
		{"ramo errato", `{"timestamp":1,"pms":"oops"}`, "mimosa/s1/data", false},
		{"ramo null", `{"timestamp":1,"pms":null}`, "mimosa/s1/data", true},
		{"topic wildcard", `{"timestamp":1}`, "mimosa/+/data", false},
		{"topic con cancelletto", `{"timestamp":1}`, "mimosa/#", false},
		{"topic con controllo", `{"timestamp":1}`, "mimosa/s\x01/data", false},
		{"topic senza livelli", `{"timestamp":1}`, "mimosa", false},
		{"payload gigante", `{"timestamp":1,"x":"` + strings.Repeat("A", maxPayloadMQTT) + `"}`, "mimosa/s1/data", false},
	}
	ammissione := nuovaAmmissione(nil, nil)
	for _, c := range casi {
		_, ok := ammissione.CampioneDaMQTT([]byte(c.raw), c.topic)
		if ok != c.ok {
			t.Errorf("%s: ok=%v, atteso %v", c.nome, ok, c.ok)
		}
	}
}

func TestNeutralizzaFormulaCSV(t *testing.T) {
	casi := map[string]string{
		"normale":   "normale",
		"=1+2":      "'=1+2",
		"+cmd":      "'+cmd",
		"-2":        "'-2",
		"@DDE":      "'@DDE",
		"\tformula": "'\tformula",
		"":          "",
	}
	for in, atteso := range casi {
		if got := neutralizzaFormulaCSV(in); got != atteso {
			t.Errorf("neutralizzaFormulaCSV(%q) = %q, atteso %q", in, got, atteso)
		}
	}

	c := Campione{
		Timestamp:    1,
		Osservatorio: "=1+2+cmd|' /C calc'!A0",
		Sensore:      "-maligno",
		Payload:      json.RawMessage(`{"timestamp":1,"virtual_gps":{"lat":1,"lon":2,"valid":true,"source":"@DDE"}}`),
	}
	riga, err := rigaCSV(c)
	if err != nil {
		t.Fatal(err)
	}
	if riga[2] != "'=1+2+cmd|' /C calc'!A0" {
		t.Errorf("osservatorio non neutralizzato: %q", riga[2])
	}
	if riga[3] != "'-maligno" {
		t.Errorf("sensore non neutralizzato: %q", riga[3])
	}
	if riga[22] != "'@DDE" {
		t.Errorf("gps_source non neutralizzato: %q", riga[22])
	}
}

func nuovaAPIProva(t *testing.T) (*API, *Store) {
	t.Helper()
	store, err := apriStore(filepath.Join(t.TempDir(), "prova.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.chiudi() })
	hub := nuovoHub(nil)
	gestore := nuovoGestoreMQTT(store, hub, nil)
	return nuovaAPI(store, gestore, hub), store
}

func TestImportLimiti(t *testing.T) {
	api, store := nuovaAPIProva(t)

	// Troppi record: rifiuto prima di scrivere.
	var b strings.Builder
	b.WriteString(`{"records":[`)
	for i := 0; i <= maxImportRecords; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"timestamp":1}`)
	}
	b.WriteString(`]}`)
	req := httptest.NewRequest(http.MethodPost, "/api/import", strings.NewReader(b.String()))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	api.handleImport(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("troppi record: %d, atteso 400 (%s)", rec.Code, rec.Body.String())
	}

	// Payload singolo oltre il limite: viene scartato, non blocca gli altri.
	grande := `{"timestamp":2,"osservatorio":"mimosa","sensore":"grande","blob":"` +
		strings.Repeat("A", maxPayloadMQTT) + `"}`
	valido := `{"timestamp":3,"osservatorio":"mimosa","sensore":"s1","pms":{"pm1":1}}`
	corpo := `{"records":[` + grande + `,` + valido + `]}`
	req = httptest.NewRequest(http.MethodPost, "/api/import", strings.NewReader(corpo))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	api.handleImport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d (%s)", rec.Code, rec.Body.String())
	}
	var risposta map[string]int
	if err := json.Unmarshal(rec.Body.Bytes(), &risposta); err != nil {
		t.Fatal(err)
	}
	if risposta["inseriti"] != 1 {
		t.Fatalf("inseriti = %d, atteso 1", risposta["inseriti"])
	}
	stats, _ := store.statistiche("", "")
	if stats.Totale != 1 {
		t.Fatalf("campioni in archivio = %d, atteso 1", stats.Totale)
	}
}

func TestImportRifiutaRamiNonValidi(t *testing.T) {
	api, store := nuovaAPIProva(t)
	corpo := `{"records":[
		{"timestamp":1,"osservatorio":"mimosa","sensore":"s1","pms":"oops"},
		{"timestamp":2,"osservatorio":"mimosa","sensore":"s1","pms":{"pm1":1}}
	]}`
	req := httptest.NewRequest(http.MethodPost, "/api/import", strings.NewReader(corpo))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	api.handleImport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d (%s)", rec.Code, rec.Body.String())
	}
	stats, _ := store.statistiche("", "")
	if stats.Totale != 1 {
		t.Fatalf("campioni = %d, atteso 1 (solo il record valido)", stats.Totale)
	}
}

func TestDisconnectRichiedeJSON(t *testing.T) {
	api, _ := nuovaAPIProva(t)

	req := httptest.NewRequest(http.MethodPost, "/api/mqtt/disconnect", strings.NewReader("x=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	api.handleDisconnect(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("form-urlencoded: %d, atteso 415", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/mqtt/disconnect", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	api.handleDisconnect(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("application/json: %d, atteso 200 (%s)", rec.Code, rec.Body.String())
	}
}

func TestExportSenzaEffettiCollaterali(t *testing.T) {
	api, store := nuovaAPIProva(t)
	if _, err := store.inserisciCampione(Campione{
		Timestamp:    1,
		Topic:        "mimosa/s1/data",
		Osservatorio: "mimosa",
		Sensore:      "s1",
		Payload:      json.RawMessage(`{"timestamp":1,"pms":{"pm1":1}}`),
	}); err != nil {
		t.Fatal(err)
	}

	// La sessione cattura lo snapshot dei record presenti in questo momento.
	req := httptest.NewRequest(http.MethodPost, "/api/export/session",
		strings.NewReader(`{"osservatorio":"mimosa","sensore":"s1"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	api.handleExportSession(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("session: %d (%s)", rec.Code, rec.Body.String())
	}
	var sessione map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &sessione); err != nil {
		t.Fatal(err)
	}
	token, _ := sessione["token"].(string)
	if token == "" {
		t.Fatalf("token mancante: %s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/export?format=json&token="+token, nil)
	rec = httptest.NewRecorder()
	api.handleExport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export: %d (%s)", rec.Code, rec.Body.String())
	}
	stats, _ := store.statistiche("mimosa", "s1")
	if stats.Esportati != 0 {
		t.Fatalf("GET export ha modificato lo stato: esportati=%d", stats.Esportati)
	}

	// Un campione arrivato dopo l'apertura della sessione non deve risultare
	// esportato anche se la sessione viene conclusa dopo.
	if _, err := store.inserisciCampione(Campione{
		Timestamp:    2,
		Topic:        "mimosa/s1/data",
		Osservatorio: "mimosa",
		Sensore:      "s1",
		Payload:      json.RawMessage(`{"timestamp":2,"pms":{"pm1":2}}`),
	}); err != nil {
		t.Fatal(err)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/export/commit",
		strings.NewReader(`{"token":"`+token+`"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	api.handleExportCommit(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("commit: %d (%s)", rec.Code, rec.Body.String())
	}
	stats, _ = store.statistiche("mimosa", "s1")
	if stats.Esportati != 1 {
		t.Fatalf("dopo commit esportati=%d, atteso 1", stats.Esportati)
	}

	// Il token resta valido dopo il commit per completare download gia avviati.
	req = httptest.NewRequest(http.MethodGet, "/api/export?format=json&token="+token, nil)
	rec = httptest.NewRecorder()
	api.handleExport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export dopo commit: %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestSSELimiteClienti(t *testing.T) {
	hub := nuovoHub(nil)
	for i := 0; i < maxClientiSSE; i++ {
		hub.clienti[make(chan eventoSSE)] = struct{}{}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/stream", nil)
	rec := httptest.NewRecorder()
	hub.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("SSE oltre il limite: %d, atteso 503", rec.Code)
	}
}

func TestFileServerSviluppo(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("segreto"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "app.js"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := fileServerSviluppo(dir)
	casi := map[string]int{
		"/":               http.StatusOK,
		"/index.html":     http.StatusMovedPermanently, // FileServer reindirizza a "/"
		"/src/app.js":     http.StatusOK,
		"/main.go":        http.StatusNotFound,
		"/mimosa.db":      http.StatusNotFound,
		"/src/../main.go": http.StatusNotFound,
	}
	for percorso, atteso := range casi {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, percorso, nil))
		if rec.Code != atteso {
			t.Errorf("%s: %d, atteso %d", percorso, rec.Code, atteso)
		}
	}
}

type messaggioFinto struct {
	topic   string
	payload []byte
}

func (m messaggioFinto) Duplicate() bool   { return false }
func (m messaggioFinto) Qos() byte         { return 1 }
func (m messaggioFinto) Retained() bool    { return false }
func (m messaggioFinto) Topic() string     { return m.topic }
func (m messaggioFinto) MessageID() uint16 { return 1 }
func (m messaggioFinto) Payload() []byte   { return m.payload }
func (m messaggioFinto) Ack()              {}

func TestOnMessageAccettaMessaggiLegittimi(t *testing.T) {
	api, store := nuovaAPIProva(t)
	_ = api

	api.mqtt.onMessage(nil, messaggioFinto{
		topic:   "mimosa/s1/data",
		payload: []byte(`{"timestamp":1794094757,"pms":{"pm1":4},"client_id":"esp32"}`),
	})
	api.mqtt.onMessage(nil, messaggioFinto{
		topic:   "mimosa/s1/data",
		payload: []byte(`{"timestamp":1794094758,"pms":"invalido"}`),
	})
	api.mqtt.onMessage(nil, messaggioFinto{
		topic:   "mimosa/+/data",
		payload: []byte(`{"timestamp":1794094759}`),
	})

	stats, err := store.statistiche("", "")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Totale != 1 {
		t.Fatalf("campioni = %d, atteso 1 (solo il messaggio valido)", stats.Totale)
	}
	ultimi, err := store.ultimiCampioni("mimosa", "s1", 10)
	if err != nil || len(ultimi) != 1 {
		t.Fatalf("ultimi campioni: %d, err=%v", len(ultimi), err)
	}
	if ultimi[0].ClientID != "esp32" {
		t.Fatalf("client_id = %q, atteso esp32", ultimi[0].ClientID)
	}
}

func TestLimitatore(t *testing.T) {
	l := nuovoLimitatore(2, time.Minute)
	if !l.consenti("a") || !l.consenti("a") {
		t.Fatal("le prime due richieste devono passare")
	}
	if l.consenti("a") {
		t.Fatal("la terza richiesta deve essere bloccata")
	}
	if !l.consenti("b") {
		t.Fatal("chiavi diverse non devono interferire")
	}
}
