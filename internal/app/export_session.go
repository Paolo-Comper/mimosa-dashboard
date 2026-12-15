package app

import (
	"fmt"
	"sync"
	"time"
)

const durataSessioneExport = 30 * time.Minute

// sessioneExport fissa lo snapshot (osservatorio, sensore, maxID) al momento
// dell'apertura: tutte le richieste di download e la marcatura usano questo
// token invece di ricalcolare o indovinare il confine dei record.
type sessioneExport struct {
	Token        string
	Osservatorio string
	Sensore      string
	MaxID        int64
	Scadenza     time.Time
}

// GestoreExport possiede il ciclo di vita delle sessioni di esportazione:
// creazione dello snapshot, lookup per il download e marcatura finale.
type GestoreExport struct {
	mu       sync.Mutex
	store    *Store
	sessioni map[string]sessioneExport
}

func nuovoGestoreExport(store *Store) *GestoreExport {
	return &GestoreExport{
		store:    store,
		sessioni: make(map[string]sessioneExport),
	}
}

func (g *GestoreExport) pulisciScadute(ora time.Time) {
	for token, s := range g.sessioni {
		if ora.After(s.Scadenza) {
			delete(g.sessioni, token)
		}
	}
}

// NuovaSessione cattura il massimo ID corrente e restituisce un token per
// scaricare esattamente i record presenti in questo istante.
func (g *GestoreExport) NuovaSessione(osservatorio, sensore string) (sessioneExport, error) {
	maxID, err := g.store.massimoID()
	if err != nil {
		return sessioneExport{}, err
	}
	ora := time.Now()
	s := sessioneExport{
		Token:        generaToken(),
		Osservatorio: osservatorio,
		Sensore:      sensore,
		MaxID:        maxID,
		Scadenza:     ora.Add(durataSessioneExport),
	}
	g.mu.Lock()
	g.pulisciScadute(ora)
	g.sessioni[s.Token] = s
	g.mu.Unlock()
	return s, nil
}

// Sessione restituisce una sessione ancora valida.
func (g *GestoreExport) Sessione(token string) (sessioneExport, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessioni[token]
	if !ok {
		return sessioneExport{}, false
	}
	if time.Now().After(s.Scadenza) {
		delete(g.sessioni, token)
		return sessioneExport{}, false
	}
	return s, true
}

// Concludi marca come esportati i record dello snapshot. La sessione resta
// valida fino alla scadenza così i download già avviati possono completarsi.
func (g *GestoreExport) Concludi(token string) (sessioneExport, bool, error) {
	s, ok := g.Sessione(token)
	if !ok {
		return sessioneExport{}, false, nil
	}
	if s.MaxID <= 0 {
		return s, true, nil
	}
	corrente, err := g.store.massimoID()
	if err != nil {
		return s, true, err
	}
	maxID := s.MaxID
	if maxID > corrente {
		maxID = corrente
	}
	if err := g.store.segnaEsportati(s.Osservatorio, s.Sensore, maxID); err != nil {
		return s, true, err
	}
	return s, true, nil
}

func erroreSessioneExport(token string) error {
	if token == "" {
		return fmt.Errorf("token di export mancante")
	}
	return fmt.Errorf("sessione di export non valida o scaduta")
}
