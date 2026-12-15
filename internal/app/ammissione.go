package app

import (
	"encoding/json"
	"strings"
)

// Ammissione è il punto unico in cui un record MQTT o importato viene
// validato, trasformato in Campione, salvato e notificato alla dashboard.
type Ammissione struct {
	store *Store
	hub   *Hub
}

func nuovaAmmissione(store *Store, hub *Hub) *Ammissione {
	return &Ammissione{store: store, hub: hub}
}

func validoTopicMQTT(topic string) bool {
	return topic != "" && len(topic) <= maxTopicMQTT && testoSenzaControlli(topic) &&
		!strings.ContainsAny(topic, "+#")
}

// CampioneDaMQTT valida topic e payload di un messaggio pubblicato dal broker.
func (a *Ammissione) CampioneDaMQTT(raw []byte, topic string) (Campione, bool) {
	var vuoto Campione
	if !validoTopicMQTT(topic) {
		return vuoto, false
	}
	osservatorio, sensore, ok := parseTopicMQTT(topic)
	if !ok || !validoNomeMQTT(osservatorio) || !validoNomeMQTT(sensore) {
		return vuoto, false
	}
	meta, ok := decodificaMetaRecord(raw)
	if !ok {
		return vuoto, false
	}
	return Campione{
		Timestamp:    *meta.Timestamp,
		Topic:        topic,
		Osservatorio: osservatorio,
		Sensore:      sensore,
		ClientID:     meta.ClientID,
		Payload:      json.RawMessage(append([]byte(nil), raw...)),
	}, true
}

// CampioneDaImport valida un record importato dal vecchio storage locale.
// Osservatorio e sensore vengono presi dai campi espliciti o, in mancanza,
// dal topic; il topic vuoto viene ricostruito con il formato standard.
func (a *Ammissione) CampioneDaImport(raw []byte) (Campione, bool) {
	var vuoto Campione
	meta, ok := decodificaMetaRecord(raw)
	if !ok {
		return vuoto, false
	}
	osservatorio, sensore := meta.Osservatorio, meta.Sensore
	topic := meta.Topic
	if osservatorio == "" || sensore == "" {
		if o, s, ok := parseTopicMQTT(topic); ok {
			if osservatorio == "" {
				osservatorio = o
			}
			if sensore == "" {
				sensore = s
			}
		}
	}
	if !validoNomeMQTT(osservatorio) || !validoNomeMQTT(sensore) {
		return vuoto, false
	}
	if topic == "" {
		topic = osservatorio + "/" + sensore + "/data"
	} else if !validoTopicMQTT(topic) {
		return vuoto, false
	}
	return Campione{
		Timestamp:    *meta.Timestamp,
		Topic:        topic,
		Osservatorio: osservatorio,
		Sensore:      sensore,
		ClientID:     meta.ClientID,
		Payload:      json.RawMessage(append([]byte(nil), raw...)),
	}, true
}

// Salva inserisce un singolo campione e lo notifica via SSE.
func (a *Ammissione) Salva(c Campione) (int64, error) {
	id, err := a.store.inserisciCampione(c)
	if err != nil {
		return 0, err
	}
	if a.hub != nil {
		a.hub.Broadcast("sample", map[string]any{
			"type": "sample",
			"sample": campioneEvento{
				ID:           id,
				Topic:        c.Topic,
				Osservatorio: c.Osservatorio,
				Sensore:      c.Sensore,
				Payload:      c.Payload,
			},
		})
	}
	return id, nil
}

// SalvaLotto inserisce in blocco i campioni importati.
func (a *Ammissione) SalvaLotto(campioni []Campione) (int, error) {
	return a.store.importaCampioni(campioni)
}

type campioneEvento struct {
	ID           int64           `json:"id"`
	Topic        string          `json:"topic"`
	Osservatorio string          `json:"osservatorio"`
	Sensore      string          `json:"sensore"`
	Payload      json.RawMessage `json:"payload"`
}
