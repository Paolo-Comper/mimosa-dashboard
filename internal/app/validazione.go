package app

import (
	"encoding/json"
	"math"
	"strings"
	"unicode"
)

// ── Limiti e validazione dei dati MQTT/import ──────────────────────────────

const (
	maxPayloadMQTT   = 256 << 10 // 256 KiB per singolo messaggio/campione
	maxImportBody    = 16 << 20  // 16 MiB per richiesta /api/import
	maxImportRecords = 50000     // record massimi per richiesta /api/import
	maxTopicMQTT     = 1024
	maxNomeMQTT      = 512
)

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

// metaRecord contiene i campi comuni di un campione ricevuto dal broker o
// importato: il payload completo resta grezzo in json.RawMessage.
type metaRecord struct {
	Timestamp    *float64 `json:"timestamp"`
	Topic        string   `json:"topic"`
	Osservatorio string   `json:"osservatorio"`
	Sensore      string   `json:"sensore"`
	ClientID     string   `json:"client_id"`
}

// decodificaMetaRecord decodifica il record una volta sola e controlla che il
// payload sia un oggetto JSON con un timestamp numerico e che i rami noti non
// abbiano tipi inattesi. Non impone intervalli di misura: i firmware possono
// inviare valori fuori scala.
func decodificaMetaRecord(raw []byte) (metaRecord, bool) {
	var meta metaRecord
	if len(raw) == 0 || len(raw) > maxPayloadMQTT {
		return meta, false
	}
	if err := json.Unmarshal(raw, &meta); err != nil || meta.Timestamp == nil {
		return meta, false
	}
	if math.IsNaN(*meta.Timestamp) || math.IsInf(*meta.Timestamp, 0) {
		return meta, false
	}
	var oggetto map[string]json.RawMessage
	if err := json.Unmarshal(raw, &oggetto); err != nil || oggetto == nil {
		return meta, false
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
			return meta, false
		}
	}
	return meta, true
}
