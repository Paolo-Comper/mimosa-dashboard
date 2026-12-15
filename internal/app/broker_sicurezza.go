package app

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ── Broker MQTT: risoluzione, allowlist e pinning ──────────────────────────

// allowlistBroker è vuota per default: l'utente locale autenticato può
// configurare qualunque broker. Se impostata (--broker-allow) diventa un
// vincolo aggiuntivo per host, IP o CIDR.
type allowlistBroker []string

func nuovaAllowlistBroker(raw string) allowlistBroker {
	var voci allowlistBroker
	for _, voce := range strings.Split(raw, ",") {
		voce = strings.TrimSpace(voce)
		if voce != "" {
			voci = append(voci, voce)
		}
	}
	return voci
}

func (a allowlistBroker) consente(nome string, ips []net.IP) bool {
	if len(a) == 0 {
		return true
	}
	for _, voce := range a {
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
func pinBrokerURL(brokerURL string, allow allowlistBroker) (string, *url.URL, error) {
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
	if !allow.consente(host, ips) {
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
