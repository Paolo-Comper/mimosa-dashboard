package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// ── Limiti generali ────────────────────────────────────────────────────────

const (
	maxPayloadMQTT    = 256 << 10 // 256 KiB per singolo messaggio/campione
	maxImportBody     = 16 << 20  // 16 MiB per richiesta /api/import
	maxImportRecords  = 50000     // record massimi per richiesta /api/import
	maxTopicMQTT      = 1024
	maxNomeMQTT       = 512
	maxClientiSSE     = 128
	maxRichiesteAPI   = 300 // per finestra, per IP
	finestraRichieste = 10 * time.Second
)

// ── Host / rete ────────────────────────────────────────────────────────────

func hostLoopback(host string) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	if h == "localhost" {
		return true
	}
	if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func indirizzoAscolto(host string, port int) string {
	if strings.EqualFold(strings.TrimSpace(host), "localhost") {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// indirizziAscolto restituisce uno o più indirizzi da aprire. Con il default
// "localhost" si ascolta sia su IPv4 sia su IPv6: alcuni sistemi risolvono
// localhost prima su ::1, altri su 127.0.0.1. In questo modo l'URL stampato
// funziona sempre e il servizio resta comunque raggiungibile solo in locale.
func indirizziAscolto(host string, port int) []string {
	if strings.EqualFold(strings.TrimSpace(host), "localhost") {
		return []string{
			net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
			net.JoinHostPort("::1", strconv.Itoa(port)),
		}
	}
	return []string{indirizzoAscolto(host, port)}
}

func hostPerURL(host string) string {
	h := strings.TrimSpace(host)
	if h == "" || h == "0.0.0.0" || h == "::" || h == "[::]" {
		return "localhost"
	}
	if strings.EqualFold(h, "localhost") {
		return "localhost"
	}
	return strings.Trim(h, "[]")
}

// hostSenzaPorta accetta sia "host" sia "host:porta" sia "[ipv6]:porta".
func hostSenzaPorta(hostport string) string {
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(hostport, "[]")
}

// hostConsentito blocca gli attacchi di DNS rebinding: il browser manda
// nell'header Host il dominio dell'attaccante, che non è un IP locale e non
// coincide né con l'indirizzo di ascolto né con il nome della macchina.
func hostConsentito(hostHeader, hostAscolto string) bool {
	nome := strings.ToLower(hostSenzaPorta(hostHeader))
	if nome == "" {
		return false
	}
	if nome == "localhost" {
		return true
	}
	// Gli IP letterali non possono essere usati per DNS rebinding.
	if net.ParseIP(nome) != nil {
		return true
	}
	ascolto := strings.ToLower(hostSenzaPorta(hostAscolto))
	if ascolto != "" && ascolto != "0.0.0.0" && ascolto != "::" && nome == ascolto {
		return true
	}
	if nomeMacchina, err := os.Hostname(); err == nil && nome == strings.ToLower(nomeMacchina) {
		return true
	}
	return false
}

func origineConsentita(r *http.Request) bool {
	origine := strings.TrimSpace(r.Header.Get("Origin"))
	if origine == "" {
		return true // curl e client non-browser
	}
	u, err := url.Parse(origine)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// validaHostOrigin controlla Host sempre e Origin per le richieste che possono
// cambiare stato. Insieme al Content-Type JSON impedisce il CSRF.
func validaHostOrigin(hostAscolto string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostConsentito(r.Host, hostAscolto) {
			http.Error(w, "Host non consentito", http.StatusMisdirectedRequest)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if !origineConsentita(r) {
				http.Error(w, "Origin non consentita", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ── Autenticazione per la modalità rete ────────────────────────────────────

func generaToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "mimosa-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}

func tokenValido(r *http.Request, token string) bool {
	auth := r.Header.Get("Authorization")
	if auth == "" {
		return false
	}
	if strings.HasPrefix(auth, "Bearer ") {
		offerto := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		return subtle.ConstantTimeCompare([]byte(offerto), []byte(token)) == 1
	}
	if strings.HasPrefix(auth, "Basic ") {
		decodificato, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(auth, "Basic ")))
		if err != nil {
			return false
		}
		// username ignorato, password = token
		_, password, ok := strings.Cut(string(decodificato), ":")
		if !ok {
			return false
		}
		return subtle.ConstantTimeCompare([]byte(password), []byte(token)) == 1
	}
	return false
}

func autenticazione(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tokenValido(r, token) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="MIMOSA", charset="UTF-8"`)
		http.Error(w, "autenticazione richiesta", http.StatusUnauthorized)
	})
}

// ── Header di sicurezza ────────────────────────────────────────────────────

const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' 'unsafe-inline'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob: https:; " +
	"font-src 'self' data:; " +
	"connect-src 'self' https:; " +
	"worker-src 'self' blob:; " +
	"child-src 'self' blob:; " +
	"object-src 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'; " +
	"frame-ancestors 'self'"

func sicurezzaHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Permitted-Cross-Domain-Policies", "none")
		next.ServeHTTP(w, r)
	})
}

// ── Limitatore a finestra fissa ────────────────────────────────────────────

type voceLimitatore struct {
	inizio    time.Time
	conteggio int
}

type limitatore struct {
	mu       sync.Mutex
	max      int
	finestra time.Duration
	voci     map[string]voceLimitatore
}

func nuovoLimitatore(max int, finestra time.Duration) *limitatore {
	return &limitatore{max: max, finestra: finestra, voci: make(map[string]voceLimitatore)}
}

func (l *limitatore) consenti(chiave string) bool {
	if l == nil || l.max <= 0 || l.finestra <= 0 {
		return true
	}
	ora := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.voci) > 1000 {
		for k, v := range l.voci {
			if ora.Sub(v.inizio) > 2*l.finestra {
				delete(l.voci, k)
			}
		}
	}

	v := l.voci[chiave]
	if v.inizio.IsZero() || ora.Sub(v.inizio) >= l.finestra {
		v = voceLimitatore{inizio: ora}
	}
	if v.conteggio >= l.max {
		l.voci[chiave] = v
		return false
	}
	v.conteggio++
	l.voci[chiave] = v
	return true
}

func limitaRichiesteAPI(next http.Handler) http.Handler {
	limite := nuovoLimitatore(maxRichiesteAPI, finestraRichieste)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil || ip == "" {
				ip = r.RemoteAddr
			}
			if !limite.consenti(ip) {
				http.Error(w, "troppe richieste, riprova tra poco", http.StatusTooManyRequests)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ── Broker MQTT: risoluzione, allowlist e pinning ──────────────────────────

// brokerAllowlist è vuota per default: l'utente locale autenticato può
// configurare qualunque broker. Se impostata (--broker-allow) diventa un
// vincolo aggiuntivo per host, IP o CIDR.
var brokerAllowlist []string

func impostaAllowlistBroker(raw string) {
	brokerAllowlist = nil
	for _, voce := range strings.Split(raw, ",") {
		voce = strings.TrimSpace(voce)
		if voce != "" {
			brokerAllowlist = append(brokerAllowlist, voce)
		}
	}
}

func ipBrokerVietato(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsUnspecified() || ip.IsMulticast() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil && ip4.Equal(net.IPv4bcast) {
		return true
	}
	return false
}

func hostInAllowlist(nome string, ips []net.IP) bool {
	if len(brokerAllowlist) == 0 {
		return true
	}
	for _, voce := range brokerAllowlist {
		if strings.EqualFold(voce, nome) {
			return true
		}
		if _, rete, err := net.ParseCIDR(voce); err == nil {
			for _, ip := range ips {
				if rete.Contains(ip) {
					return true
				}
			}
			continue
		}
		if ip := net.ParseIP(voce); ip != nil {
			for _, risolto := range ips {
				if ip.Equal(risolto) {
					return true
				}
			}
		}
	}
	return false
}

func risolviBroker(host string) ([]net.IP, error) {
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return []net.IP{ip}, nil
	}
	ctx, annulla := context.WithTimeout(context.Background(), 5*time.Second)
	defer annulla()
	indirizzi, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("risoluzione broker fallita: %w", err)
	}
	ips := make([]net.IP, 0, len(indirizzi))
	for _, indirizzo := range indirizzi {
		ips = append(ips, indirizzo.IP)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("il broker %q non ha indirizzi", host)
	}
	return ips, nil
}

func portaPredefinitaBroker(schema string) string {
	switch schema {
	case "ssl", "tls", "mqtts", "mqtt+ssl", "tcps":
		return "8883"
	case "ws", "http":
		return "80"
	case "wss", "https":
		return "443"
	default:
		return "1883"
	}
}

// pinBrokerURL valida gli indirizzi risolti e sostituisce l'host con l'IP
// verificato: il client MQTT non rifà la risoluzione DNS e quindi un attacco
// di DNS rebinding non può far cambiare destinazione tra il controllo e il
// collegamento. Restituisce l'URL "pinnato" e quello originale (per SNI e Host).
func pinBrokerURL(brokerURL string) (string, *url.URL, error) {
	originale, err := url.Parse(brokerURL)
	if err != nil {
		return "", nil, fmt.Errorf("broker non valido: %w", err)
	}
	host := originale.Hostname()
	if host == "" {
		return "", nil, fmt.Errorf("broker senza host")
	}
	porta := originale.Port()
	if porta == "" {
		porta = portaPredefinitaBroker(originale.Scheme)
	}
	if n, err := strconv.Atoi(porta); err != nil || n < 1 || n > 65535 {
		return "", nil, fmt.Errorf("porta broker non valida: %s", porta)
	}
	ips, err := risolviBroker(host)
	if err != nil {
		return "", nil, err
	}
	for _, ip := range ips {
		if ipBrokerVietato(ip) {
			return "", nil, fmt.Errorf("destinazione broker non consentita: %s", ip)
		}
	}
	if !hostInAllowlist(host, ips) {
		return "", nil, fmt.Errorf("broker non autorizzato: %s", host)
	}

	scelto := ips[0]
	for _, ip := range ips {
		if ip.To4() != nil {
			scelto = ip
			break
		}
	}
	pinnato := *originale
	pinnato.Host = net.JoinHostPort(scelto.String(), porta)
	return pinnato.String(), originale, nil
}

// ── Modalità sviluppo ──────────────────────────────────────────────────────

// fileServerSviluppo limita --dev ai soli file statici della dashboard.
// Evita di esporre mimosa.db, sorgenti Go e metadati del repository.
func fileServerSviluppo(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
		consentito := p == "/" || p == "/index.html" || p == "/styles.css" ||
			strings.HasPrefix(p, "/src/") || strings.HasPrefix(p, "/res/")
		if !consentito {
			http.NotFound(w, r)
			return
		}
		fs.ServeHTTP(w, r)
	})
}

func richiediJSONContentType(r *http.Request) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return fmt.Errorf("Content-Type richiesto: application/json")
	}
	return nil
}

// ── Validazione dei dati MQTT/import ───────────────────────────────────────

func testoSenzaControlli(s string) bool {
	for _, r := range s {
		if r == 0 || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validoNomeMQTT(nome string) bool {
	return nome != "" && len(nome) <= maxNomeMQTT && testoSenzaControlli(nome)
}

// validoPayloadGrezzo controlla che il payload sia un oggetto JSON con un
// timestamp numerico e che i rami noti non abbiano tipi inattesi. Non impone
// intervalli di misura: i firmware possono inviare valori fuori scala.
func validoPayloadGrezzo(raw []byte) (float64, bool) {
	if len(raw) == 0 || len(raw) > maxPayloadMQTT {
		return 0, false
	}
	var meta struct {
		Timestamp *float64 `json:"timestamp"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil || meta.Timestamp == nil {
		return 0, false
	}
	if math.IsNaN(*meta.Timestamp) || math.IsInf(*meta.Timestamp, 0) {
		return 0, false
	}
	var oggetto map[string]json.RawMessage
	if err := json.Unmarshal(raw, &oggetto); err != nil || oggetto == nil {
		return 0, false
	}
	for _, chiave := range []string{"pms", "dht22", "bme280", "virtual", "gps", "virtual_gps", "gps_network"} {
		valore, presente := oggetto[chiave]
		if !presente {
			continue
		}
		trim := strings.TrimSpace(string(valore))
		if trim == "" || trim == "null" {
			continue
		}
		if trim[0] != '{' {
			return 0, false
		}
	}
	return *meta.Timestamp, true
}

// validoMessaggioMQTT valida topic e payload di un messaggio ricevuto dal
// broker. I topic con wildcard non sono validi per un messaggio pubblicato.
func validoMessaggioMQTT(raw []byte, topic string) (float64, string, string, bool) {
	if topic == "" || len(topic) > maxTopicMQTT || !testoSenzaControlli(topic) ||
		strings.ContainsAny(topic, "+#") {
		return 0, "", "", false
	}
	osservatorio, sensore, ok := parseTopicMQTT(topic)
	if !ok || !validoNomeMQTT(osservatorio) || !validoNomeMQTT(sensore) {
		return 0, "", "", false
	}
	ts, ok := validoPayloadGrezzo(raw)
	if !ok {
		return 0, "", "", false
	}
	return ts, osservatorio, sensore, true
}
