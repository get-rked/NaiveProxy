package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type certificateSummary struct {
	Subject            string   `json:"subject"`
	Issuer             string   `json:"issuer"`
	SerialNumber       string   `json:"serial_number"`
	NotBefore          string   `json:"not_before"`
	NotAfter           string   `json:"not_after"`
	DNSNames           []string `json:"dns_names"`
	SignatureAlgorithm string   `json:"signature_algorithm"`
	PublicKeyAlgorithm string   `json:"public_key_algorithm"`
}

type connectionDiagnostics struct {
	Status             string               `json:"status"`
	Domain             string               `json:"domain"`
	Port               int                  `json:"port"`
	ResolvedIPs        []string             `json:"resolved_ips"`
	TLSValid           bool                 `json:"tls_valid"`
	TLSVersion         string               `json:"tls_version,omitempty"`
	CipherSuite        string               `json:"cipher_suite,omitempty"`
	Subject            string               `json:"subject,omitempty"`
	Issuer             string               `json:"issuer,omitempty"`
	SerialNumber       string               `json:"serial_number,omitempty"`
	DNSNames           []string             `json:"dns_names"`
	IPAddresses        []string             `json:"ip_addresses"`
	EmailAddresses     []string             `json:"email_addresses"`
	SignatureAlgorithm string               `json:"signature_algorithm,omitempty"`
	PublicKeyAlgorithm string               `json:"public_key_algorithm,omitempty"`
	Version            int                  `json:"certificate_version,omitempty"`
	Chain              []certificateSummary `json:"chain"`
	NotBefore          string               `json:"not_before,omitempty"`
	NotAfter           string               `json:"not_after,omitempty"`
	DaysRemaining      int                  `json:"days_remaining"`
	Error              string               `json:"error,omitempty"`
	CheckedAt          string               `json:"checked_at"`
}

func validDNSName(domain string) bool {
	if len(domain) == 0 || len(domain) > 253 || net.ParseIP(domain) != nil {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(domain, "."), ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}

func (s *server) connectionDiagnostics(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile(s.statusFile)
	if err != nil {
		http.Error(w, "connection settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	var cfg settings
	if err := json.Unmarshal(data, &cfg); err != nil {
		http.Error(w, "connection settings are invalid", http.StatusInternalServerError)
		return
	}
	if !validDNSName(cfg.Server.Domain) || cfg.Server.ListenPort < 1 || cfg.Server.ListenPort > 65535 {
		http.Error(w, "connection domain or port is invalid", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 7*time.Second)
	defer cancel()
	probe := strings.TrimSpace(cfg.Privacy.ProbeSecret)
	if configured, listErr := (panelServices{manager: s.manager}).ListConnections(r.Context()); listErr == nil && len(configured) > 0 && strings.TrimSpace(configured[0].ProbeDomain) != "" {
		probe = strings.TrimSpace(configured[0].ProbeDomain)
	}
	if !validDNSName(probe) || strings.EqualFold(probe, cfg.Server.Domain) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "probe domain is unavailable"})
		return
	}
	primary, secondary := inspectPair(ctx, cfg.Server.Domain, probe, cfg.Server.ListenPort)
	writeJSON(w, http.StatusOK, map[string]any{"connection": primary, "probe": secondary})
}

func inspectPair(ctx context.Context, domain, probe string, port int) (connectionDiagnostics, connectionDiagnostics) {
	primary := make(chan connectionDiagnostics, 1)
	go func() { primary <- inspectConnectionTLS(ctx, domain, port) }()
	secondary := inspectConnectionTLS(ctx, probe, port)
	return <-primary, secondary
}

func inspectConnectionTLS(ctx context.Context, domain string, port int) connectionDiagnostics {
	return inspectEndpoint(ctx, domain, port, false)
}
func inspectEndpoint(ctx context.Context, domain string, port int, local bool) connectionDiagnostics {
	result := connectionDiagnostics{
		Status:      "checking",
		Domain:      domain,
		Port:        port,
		ResolvedIPs: []string{},
		CheckedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	if !validDNSName(domain) || port < 1 || port > 65535 {
		result.Status = "invalid_target"
		result.Error = "Домен или порт подключения имеет неверный формат."
		return result
	}

	address := domain
	if local {
		address = "127.0.0.1"
	} else {
		result.ResolvedIPs = resolveIPs(ctx, domain)
		if len(result.ResolvedIPs) == 0 {
			result.Status = "dns_error"
			result.Error = "Проверьте записи A и AAAA домена."
			return result
		}
	}
	dialCtx, cancelDial := context.WithTimeout(ctx, 4*time.Second)
	defer cancelDial()
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	rawConn, err := dialer.DialContext(dialCtx, "tcp", net.JoinHostPort(address, strconv.Itoa(port)))
	if err != nil {
		result.Status = "tls_unreachable"
		result.Error = "Не удалось установить TCP-соединение для проверки TLS: " + safeDiagnosticError(err)
		return result
	}
	defer rawConn.Close()

	tlsConn := tls.Client(rawConn, &tls.Config{
		ServerName: domain,
		MinVersion: tls.VersionTLS12,
		// Certificate validation is performed explicitly below so that
		// certificate metadata remains available when validation fails.
		InsecureSkipVerify: true, // #nosec G402 -- followed by x509.Verify below.
	})
	_ = tlsConn.SetDeadline(time.Now().Add(4 * time.Second))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		result.Status = "tls_handshake_error"
		result.Error = "TLS-соединение не удалось установить: " + safeDiagnosticError(err)
		return result
	}
	state := tlsConn.ConnectionState()
	result.TLSVersion = tlsVersionName(state.Version)
	result.CipherSuite = tls.CipherSuiteName(state.CipherSuite)
	if len(state.PeerCertificates) == 0 {
		result.Status = "certificate_missing"
		result.Error = "Сервер не предоставил TLS-сертификат."
		return result
	}

	leaf := state.PeerCertificates[0]
	result.Subject = leaf.Subject.String()
	result.Issuer = leaf.Issuer.String()
	result.SerialNumber = strings.ToUpper(hex.EncodeToString(leaf.SerialNumber.Bytes()))
	result.DNSNames = append([]string{}, leaf.DNSNames...)
	result.IPAddresses = make([]string, 0, len(leaf.IPAddresses))
	for _, ip := range leaf.IPAddresses {
		result.IPAddresses = append(result.IPAddresses, ip.String())
	}
	result.EmailAddresses = append([]string{}, leaf.EmailAddresses...)
	result.SignatureAlgorithm = leaf.SignatureAlgorithm.String()
	result.PublicKeyAlgorithm = leaf.PublicKeyAlgorithm.String()
	result.Version = leaf.Version
	result.Chain = make([]certificateSummary, 0, len(state.PeerCertificates))
	for _, cert := range state.PeerCertificates {
		result.Chain = append(result.Chain, certificateSummary{Subject: cert.Subject.String(), Issuer: cert.Issuer.String(), SerialNumber: strings.ToUpper(hex.EncodeToString(cert.SerialNumber.Bytes())), NotBefore: cert.NotBefore.UTC().Format(time.RFC3339), NotAfter: cert.NotAfter.UTC().Format(time.RFC3339), DNSNames: append([]string{}, cert.DNSNames...), SignatureAlgorithm: cert.SignatureAlgorithm.String(), PublicKeyAlgorithm: cert.PublicKeyAlgorithm.String()})
	}
	result.NotBefore = leaf.NotBefore.UTC().Format(time.RFC3339)
	result.NotAfter = leaf.NotAfter.UTC().Format(time.RFC3339)
	result.DaysRemaining = int(time.Until(leaf.NotAfter).Hours() / 24)

	intermediates := x509.NewCertPool()
	for _, cert := range state.PeerCertificates[1:] {
		intermediates.AddCert(cert)
	}
	roots, rootErr := x509.SystemCertPool()
	if rootErr != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	_, verifyErr := leaf.Verify(x509.VerifyOptions{
		DNSName:       domain,
		Roots:         roots,
		Intermediates: intermediates,
		CurrentTime:   time.Now(),
	})
	if verifyErr != nil {
		result.Status = "tls_invalid"
		result.Error = "Сертификат получен, но проверка доверия или имени домена не пройдена: " + safeDiagnosticError(verifyErr)
		return result
	}
	result.Status = "tls_valid"
	result.TLSValid = true
	return result
}

func tlsVersionName(version uint16) string {
	switch version {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	default:
		return fmt.Sprintf("TLS 0x%04x", version)
	}
}

func safeDiagnosticError(err error) string {
	if err == nil {
		return ""
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		if dnsErr.IsTimeout {
			return "время ожидания DNS истекло"
		}
		return "ошибка DNS"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		if opErr.Timeout() {
			return "время ожидания соединения истекло"
		}
		return "сетевая ошибка"
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "certificate has expired"):
		return "срок действия сертификата истёк"
	case strings.Contains(message, "not yet valid"):
		return "сертификат ещё не действует"
	case strings.Contains(message, "not valid for"):
		return "сертификат выпущен для другого домена"
	case strings.Contains(message, "unknown authority"):
		return "цепочка сертификата не доверена системой"
	default:
		return "проверка завершилась ошибкой"
	}
}
