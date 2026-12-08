package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

//go:embed index.html styles.css
//go:embed src/*.js
//go:embed src/vendor/*
//go:embed res/LogoMarconi.png res/LogoOsservatorioUrbino.png res/LogoUniversitaDiUrbino.png res/LogoMimosa.png
var assets embed.FS

// versione può essere sovrascritta in build con:
//
//	-ldflags "-X main.versione=1.6.1"
var versione = "1.6.1"

const logo = `
  ╔══════════════════════════════════════════╗
  ║         MIMOSA - Air Quality             ║
  ║      Misuriamo Insieme l'atMOSferA       ║
  ╚══════════════════════════════════════════╝
`

type PMS struct {
	PM1         int     `json:"pm1"`
	PM25        int     `json:"pm25"`
	PM10        int     `json:"pm10"`
	Temperature float64 `json:"temperature"`
	Humidity    float64 `json:"humidity"`
}

type DHT22 struct {
	Temperature float64 `json:"temperature"`
	Humidity    float64 `json:"humidity"`
}

type BME280 struct {
	Temperature float64 `json:"temperature"`
	Humidity    float64 `json:"humidity"`
	Pressure    float64 `json:"pressure"`
}

// Virtual e' il valore calcolato/fuso: ha la massima precedenza nella dashboard
type Virtual struct {
	Temperature float64 `json:"temperature"`
	Humidity    float64 `json:"humidity"`
	Pressure    float64 `json:"pressure"`
}

type GPS struct {
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	Alt   float64 `json:"alt"`
	Sats  int     `json:"sats"`
	Valid bool    `json:"valid"`
}

type Payload struct {
	Timestamp float64 `json:"timestamp"`
	PMS       PMS     `json:"pms"`
	DHT22     DHT22   `json:"dht22"`
	BME280    BME280  `json:"bme280"`
	Virtual   Virtual `json:"virtual"`
	GPS       GPS     `json:"gps"`
}

const helpText = `MIMOSA - Misuriamo Insieme l'atMOSferA
======================================================

COSA FA
  Avvia una dashboard web locale. Il server si collega al broker MQTT, salva
  i campioni in un database SQLite e serve la dashboard al browser.
  Apre anche il browser su http://localhost:8080.

USO BASE
  ./mimosa                     Avvia la dashboard
  ./mimosa --dev               Dashboard leggendo HTML/CSS/JS dal disco (sviluppo)
  ./mimosa --help              Mostra questo aiuto

DATI DI TEST (--test)
  ./mimosa --test --sensore rpi-zero-1
  ./mimosa --test --sensore rpi-zero-2 --count 50
  ./mimosa --test --sensore s1 --osservatorio mimosa --broker broker.hivemq.com --count 10

  --sensore        Sensore (2o livello del topic)          OBBLIGATORIO con --test
  --osservatorio   Osservatorio (1o livello del topic)     default "mimosa"
  --broker         Host del broker MQTT                    default "broker.hivemq.com"
  --count          Numero di messaggi da pubblicare        default: infinito

  Topic pubblicato: {osservatorio}/{sensore}/data
  Senza --count i messaggi vengono inviati ogni 2 secondi finche' non premi Ctrl+C.

ALTRE OPZIONI
  --db FILE        Database SQLite dello storico            default "mimosa.db"
  --host ADDR      Indirizzo di ascolto                     default "localhost"
  --token TOKEN    Password per l'accesso di rete           (o MIMOSA_TOKEN)
  --broker-allow   Allowlist broker (host/IP/CIDR, virgole)  default: nessun vincolo
  --version        Mostra la versione ed esce
  PORT=9090 ./mimosa                     Cambia la porta del server (default 8080)
  ./mimosa --test <sensore> <count>      Vecchia sintassi (ancora supportata)

NOTE
  Grafici e mappa sono inclusi nel binario: serve internet solo per le tile
  della mappa. La dashboard va aperta dall'URL http://localhost:PORT (quello
  stampato all'avvio), non come file index.html.
  Il broker viene contattato dal server locale: "host" usa MQTT TCP (porta
  1883); sono supportati anche ssl://host:8883, ws://host:porta/percorso e
  wss://host:porta/percorso.
  I dati restano nel file SQLite indicato da --db.
`

func echo(msg string) {
	fmt.Println(" ", msg)
}

// apriBrowser prova più comandi: su alcune distro Linux xdg-open non è
// configurato e il browser non si apre (l'utente finirebbe per aprire il file
// index.html, con conseguenti errori "NetworkError" sulle API).
func apriBrowser(url string) {
	var candidati [][]string
	switch runtime.GOOS {
	case "darwin":
		candidati = [][]string{{"open", url}}
	case "windows":
		candidati = [][]string{{"rundll32", "url.dll,FileProtocolHandler", url}}
	default:
		candidati = [][]string{
			{"xdg-open", url},
			{"gio", "open", url},
			{"sensible-browser", url},
			{"x-www-browser", url},
			{"firefox", url},
			{"chromium", url},
			{"google-chrome", url},
		}
	}
	for _, candidato := range candidati {
		if _, err := exec.LookPath(candidato[0]); err != nil {
			continue
		}
		cmd := exec.Command(candidato[0], candidato[1:]...)
		if err := cmd.Start(); err == nil {
			return
		}
	}
	fmt.Println("  Apri manualmente il browser su: " + url)
}

// mimosaSuPorta verifica se sulla porta risponde l'API di una vecchia istanza
// di MIMOSA. Serve per NON terminare processi di altri programmi sulla 8080.
func mimosaSuPorta(port int) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/status", port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	corpo, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return false
	}
	var stato struct {
		Versione  string `json:"versione"`
		Connected *bool  `json:"connected"`
		Topic     string `json:"topic"`
	}
	if err := json.Unmarshal(corpo, &stato); err != nil {
		return false
	}
	return stato.Versione != "" || stato.Connected != nil || stato.Topic != ""
}

func killPort(port int) {
	switch runtime.GOOS {
	case "windows":
		exec.Command("cmd", "/c",
			fmt.Sprintf(`for /f "tokens=5" %%p in ('netstat -ano ^| findstr ":%d"') do taskkill /f /pid %%p`, port),
		).Run()
	default:
		exec.Command("sh", "-c",
			fmt.Sprintf("fuser -k %d/tcp 2>/dev/null", port),
		).Run()
	}
}

func randMQTTClientID() string {
	const charset = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 8)
	for i := range b {
		b[i] = charset[rand.Intn(len(charset))]
	}
	return "mimosa-" + string(b)
}

// ── Messaggi di test ────────────────────────────────────────

var basePayload = Payload{
	PMS:    PMS{PM1: 4, PM25: 10, PM10: 15, Temperature: 9.1, Humidity: 63.3},
	DHT22:  DHT22{Temperature: 4.9, Humidity: 81.1},
	BME280: BME280{Temperature: 4.32, Humidity: 74.23, Pressure: 999.57},
	GPS:    GPS{Lat: 43.72386, Lon: 12.63765, Alt: 472.0, Sats: 7, Valid: true},
}

func generaMessaggio(idx int) Payload {
	p := basePayload
	t := float64(time.Now().UnixMilli()) / 1000.0
	pms := PMS{
		PM1:         max(0, p.PMS.PM1+rand.Intn(18)-3),
		PM25:        max(0, p.PMS.PM25+rand.Intn(25)-5),
		PM10:        max(0, p.PMS.PM10+rand.Intn(30)-5),
		Temperature: arrotonda(p.PMS.Temperature+rand.Float64()-0.5, 1),
		Humidity:    arrotonda(p.PMS.Humidity+rand.Float64()*4-2, 1),
	}
	dht := DHT22{
		Temperature: arrotonda(p.DHT22.Temperature+rand.Float64()-0.5, 1),
		Humidity:    arrotonda(p.DHT22.Humidity+rand.Float64()*4-2, 1),
	}
	bme := BME280{
		Temperature: arrotonda(p.BME280.Temperature+rand.Float64()*0.6-0.3, 2),
		Humidity:    arrotonda(p.BME280.Humidity+rand.Float64()*2-1, 2),
		Pressure:    arrotonda(p.BME280.Pressure+rand.Float64()*4-2, 2),
	}
	return Payload{
		Timestamp: t,
		PMS:       pms,
		DHT22:     dht,
		BME280:    bme,
		Virtual: Virtual{
			Temperature: arrotonda((pms.Temperature+dht.Temperature+bme.Temperature)/3, 1),
			Humidity:    arrotonda((pms.Humidity+dht.Humidity+bme.Humidity)/3, 1),
			Pressure:    bme.Pressure,
		},
		GPS: GPS{
			Lat:   arrotonda(p.GPS.Lat+float64(idx)*0.00001, 6),
			Lon:   arrotonda(p.GPS.Lon+float64(idx)*0.00001, 6),
			Alt:   arrotonda(p.GPS.Alt+rand.Float64()*2-1, 1),
			Sats:  7,
			Valid: true,
		},
	}
}

func arrotonda(v float64, dec int) float64 {
	pow := 1.0
	for i := 0; i < dec; i++ {
		pow *= 10
	}
	return float64(int(v*pow+0.5)) / pow
}

func pubblicaTest(osservatorio, sensore, broker string, count int) {
	topic := fmt.Sprintf("%s/%s/data", osservatorio, sensore)
	brokerURL := "tcp://" + broker + ":1883"

	fmt.Println("")
	fmt.Println("  ============================================")
	fmt.Println("   MIMOSA - Test MQTT")
	fmt.Printf("   Broker:       %s\n", brokerURL)
	fmt.Printf("   Osservatorio: %s\n", osservatorio)
	fmt.Printf("   Sensore:      %s\n", sensore)
	if count > 0 {
		fmt.Printf("   Messaggi:     %d\n", count)
	} else {
		fmt.Printf("   Messaggi:     infinito\n")
	}
	fmt.Printf("   Intervallo:   2s\n")
	fmt.Printf("   Topic:        %s\n", topic)
	fmt.Println("  ============================================")
	fmt.Println("")

	for i := 1; count <= 0 || i <= count; i++ {
		label := fmt.Sprintf("%d", i)
		if count > 0 {
			label = fmt.Sprintf("%d/%d", i, count)
		}

		msgData := generaMessaggio(i)
		payload, _ := json.Marshal(msgData)

		opts := mqtt.NewClientOptions()
		opts.AddBroker(brokerURL)
		opts.SetClientID(randMQTTClientID())
		opts.SetConnectTimeout(10 * time.Second)
		opts.SetKeepAlive(30 * time.Second)
		opts.SetPingTimeout(5 * time.Second)

		client := mqtt.NewClient(opts)
		token := client.Connect()
		if !token.WaitTimeout(10 * time.Second) {
			fmt.Printf("  [%s] Connessione fallita, riprovo tra 2s...\n", label)
			time.Sleep(2 * time.Second)
			continue
		}
		if token.Error() != nil {
			fmt.Printf("  [%s] Connessione fallita (%s), riprovo tra 2s...\n", label, token.Error())
			time.Sleep(2 * time.Second)
			continue
		}

		t := client.Publish(topic, 0, false, payload)
		t.WaitTimeout(5 * time.Second)

		fmt.Printf("  [%s] Pubblicato su %s\n", label, topic)

		client.Disconnect(250)

		time.Sleep(2 * time.Second)
	}

	fmt.Println("")
	fmt.Println("  ============================================")
	fmt.Println("   Test completato!")
	fmt.Println("  ============================================")
}

// La dashboard viene servita da un binario che cambia nel tempo: senza questi
// header il browser puo' continuare a usare JS/CSS in cache dopo un aggiornamento.
func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
		next.ServeHTTP(w, r)
	})
}

// ── MAIN ────────────────────────────────────────────────────

func main() {
	testFlag := flag.Bool("test", false, "Pubblica dati di test MQTT")
	devFlag := flag.Bool("dev", false, "Modalita sviluppo (legge i file da disco)")
	helpFlag := flag.Bool("help", false, "Mostra aiuto")
	osservatorioFlag := flag.String("osservatorio", "mimosa", "Osservatorio: primo livello del topic MQTT")
	sensoreFlag := flag.String("sensore", "", "Sensore: secondo livello del topic MQTT (obbligatorio con --test)")
	brokerFlag := flag.String("broker", "broker.hivemq.com", "Host del broker MQTT")
	countFlag := flag.Int("count", 0, "Numero di messaggi di test (0 o assente = infinito)")
	dbFlag := flag.String("db", "mimosa.db", "Percorso del database SQLite")
	hostFlag := flag.String("host", "localhost", "Indirizzo di ascolto (default solo locale)")
	tokenFlag := flag.String("token", "", "Password/token per l'accesso di rete (o variabile MIMOSA_TOKEN)")
	brokerAllowFlag := flag.String("broker-allow", "", "Allowlist broker MQTT: host, IP o CIDR separati da virgola")
	versionFlag := flag.Bool("version", false, "Mostra la versione ed esce")
	flag.Usage = func() { fmt.Print(helpText) }
	flag.Parse()

	if *helpFlag {
		fmt.Print(helpText)
		return
	}
	if *versionFlag {
		fmt.Println("MIMOSA " + versione)
		return
	}

	impostaAllowlistBroker(*brokerAllowFlag)

	// La modalità sviluppo non deve mai essere raggiungibile dalla rete.
	if *devFlag && !hostLoopback(*hostFlag) {
		echo("Modalità sviluppo: ascolto limitato a 127.0.0.1")
		*hostFlag = "127.0.0.1"
	}

	token := strings.TrimSpace(*tokenFlag)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("MIMOSA_TOKEN"))
	}
	tokenGenerato := false
	if token == "" && !hostLoopback(*hostFlag) {
		token = generaToken()
		tokenGenerato = true
	}

	// Quali opzioni ha impostato l'utente (per distinguerle dai default)
	sensoreImpostato, countImpostato := false, false
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "sensore":
			sensoreImpostato = true
		case "count":
			countImpostato = true
		}
	})

	// Compatibilita' con la vecchia sintassi: --test <sensore> <count>
	args := flag.Args()
	if len(args) > 0 && !sensoreImpostato {
		*sensoreFlag = args[0]
	}
	if len(args) > 1 && !countImpostato {
		if c, err := strconv.Atoi(args[1]); err == nil {
			*countFlag = c
		}
	}

	// ── Validazione ─────────────────────────────────────────────
	if *osservatorioFlag == "" {
		*osservatorioFlag = "mimosa"
	}
	if *testFlag && *sensoreFlag == "" {
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "  Errore: --sensore e' obbligatorio con --test.")
		fmt.Fprintln(os.Stderr, "  Esempio: ./mimosa --test --sensore rpi-zero-1 [--osservatorio mimosa] [--broker host] [--count N]")
		fmt.Fprintln(os.Stderr, "")
		os.Exit(1)
	}
	if strings.Contains(*osservatorioFlag, "/") || strings.Contains(*sensoreFlag, "/") {
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "  Errore: osservatorio e sensore non possono contenere '/'.")
		fmt.Fprintln(os.Stderr, "")
		os.Exit(1)
	}
	if *countFlag < 0 {
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "  Errore: --count deve essere un numero maggiore o uguale a 0.")
		fmt.Fprintln(os.Stderr, "")
		os.Exit(1)
	}

	portStr := os.Getenv("PORT")
	port := 8080
	if portStr != "" {
		if p, err := strconv.Atoi(portStr); err == nil {
			port = p
		}
	}

	// Trova una porta libera. Se una porta è occupata da una vecchia istanza di
	// MIMOSA (riconosciuta dall'API /api/status) la chiude; se invece è occupata
	// da un altro programma non lo tocca e passa alla porta successiva.
	lc := net.ListenConfig{
		Control: func(network, address string, c syscall.RawConn) error {
			return c.Control(reuseAddrControl)
		},
	}
	ascolta := func(porta int) ([]net.Listener, error) {
		var aperti []net.Listener
		for _, indirizzo := range indirizziAscolto(*hostFlag, porta) {
			ln, err := lc.Listen(context.Background(), "tcp", indirizzo)
			if err != nil {
				// Su sistemi senza IPv6 ::1 non è disponibile: si prosegue
				// con IPv4, che è comunque sufficiente per localhost.
				if strings.HasPrefix(indirizzo, "[::1]:") &&
					(errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.EAFNOSUPPORT)) {
					continue
				}
				for _, aperto := range aperti {
					aperto.Close()
				}
				return nil, err
			}
			aperti = append(aperti, ln)
		}
		if len(aperti) == 0 {
			return nil, fmt.Errorf("nessun indirizzo di ascolto disponibile")
		}
		return aperti, nil
	}

	portaIniziale := port
	libera := false
	var listeners []net.Listener
	var err error
	for tentativo := 0; tentativo < 10; tentativo++ {
		listeners, err = ascolta(port)
		if err == nil {
			libera = true
			break
		}
		if mimosaSuPorta(port) {
			killPort(port)
			for i := 0; i < 5; i++ {
				time.Sleep(1 * time.Second)
				listeners, err = ascolta(port)
				if err == nil {
					echo(fmt.Sprintf("Chiusa la vecchia istanza MIMOSA sulla porta %d", port))
					libera = true
					break
				}
			}
			if libera {
				break
			}
		}
		port++
	}
	if !libera {
		log.Fatalf("Nessuna porta libera tra %d e %d: %v", portaIniziale, port, err)
	}
	if port != portaIniziale {
		echo(fmt.Sprintf("Porta %d occupata: MIMOSA usa %d", portaIniziale, port))
	}

	// Handler HTTP
	var fileServer http.Handler
	if *devFlag {
		echo("Modalita sviluppo: leggo i file da disco")
		fileServer = fileServerSviluppo(".")
	} else {
		subFS, _ := fs.Sub(assets, ".")
		fileServer = http.FileServer(http.FS(subFS))
	}

	// ── Database SQLite + API ───────────────────────────────────
	store, err := apriStore(*dbFlag)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer store.chiudi()

	var gestore *GestoreMQTT
	hub := nuovoHub(func() any { return eventoStato(gestore.Stato()) })
	gestore = nuovoGestoreMQTT(store, hub)
	api := &API{store: store, mqtt: gestore, hub: hub}

	mux := http.NewServeMux()
	registraAPI(mux, api)
	mux.Handle("/", noCache(fileServer))

	var handler http.Handler = mux
	handler = autenticazione(token, handler)
	handler = validaHostOrigin(*hostFlag, handler)
	handler = limitaRichiesteAPI(handler)
	handler = sicurezzaHeaders(handler)

	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          log.Default(),
	}

	// Stampa info
	fmt.Print(logo)
	fmt.Println()
	url := "http://" + net.JoinHostPort(hostPerURL(*hostFlag), strconv.Itoa(port))
	echo("MIMOSA " + versione)
	echo("Apri il browser: " + url)
	echo("Ascolto su: " + strings.Join(indirizziAscolto(*hostFlag, port), ", "))
	if token != "" {
		echo("Autenticazione: utente qualsiasi, password/token")
	}
	if tokenGenerato {
		echo("Token generato per questa sessione: " + token)
	}
	if !hostLoopback(*hostFlag) {
		echo("ATTENZIONE: accesso di rete abilitato; usa --token/MIMOSA_TOKEN per un token stabile.")
	}
	echo("Database: " + *dbFlag)
	if stats, err := store.statistiche("", ""); err == nil {
		echo(fmt.Sprintf("Campioni in archivio: %d", stats.Totale))
	}
	echo("Clicca 'Connetti': il server si collega al broker e salva i dati.")
	echo("Ctrl+C per fermare.")
	fmt.Println("")

	// Canale per attendere l'arresto
	done := make(chan struct{}, 1)

	// Signal handler
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		fmt.Println("\n  Arresto... Ciao!")
		server.Close()
		close(done)
	}()

	// Avvia server HTTP in goroutine (NON blocca)
	for _, listener := range listeners {
		listener := listener
		go func() {
			err := server.Serve(listener)
			if err != nil && err != http.ErrServerClosed {
				log.Printf("server error: %v", err)
			}
		}()
	}

	// Riprende l'ultima sottoscrizione salvata (se l'utente non l'ha disattivata)
	go gestore.Autoconnetti()

	// Test MQTT (se richiesto) — parte DOPO che il server e' su
	if *testFlag {
		if *countFlag > 0 {
			echo(fmt.Sprintf("Pubblico %d messaggi per %s/%s...", *countFlag, *osservatorioFlag, *sensoreFlag))
		} else {
			echo(fmt.Sprintf("Pubblico messaggi in continuo per %s/%s...", *osservatorioFlag, *sensoreFlag))
		}
		echo("Ctrl+C per interrompere.")
		fmt.Println("")

		// Test in goroutine — non blocca il server HTTP
		go pubblicaTest(*osservatorioFlag, *sensoreFlag, *brokerFlag, *countFlag)
	}

	// Apri browser
	go func() {
		time.Sleep(500 * time.Millisecond)
		apriBrowser(url)
	}()

	// Blocca fino a Ctrl+C
	<-done
}
