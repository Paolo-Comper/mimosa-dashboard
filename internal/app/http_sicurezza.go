package app

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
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
)

// ── Limiti HTTP ────────────────────────────────────────────────────────────

const (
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

// indirizziAscolto restituisce uno o più indirizzi da aprire. Con il default
// "localhost" si ascolta sia su IPv4 sia su IPv6: alcuni sistemi risolvono
// localhost prima su ::1, altri su 127.0.0.1. In questo modo l'URL stampato
// funziona sempre e il servizio resta comunque raggiungibile solo in locale.
func indirizziAscolto(host string, port int) []string {
	h := strings.TrimSpace(host)
	p := strconv.Itoa(port)
	if strings.EqualFold(h, "localhost") {
		return []string{
			net.JoinHostPort("127.0.0.1", p),
			net.JoinHostPort("::1", p),
		}
	}
	return []string{net.JoinHostPort(h, p)}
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
