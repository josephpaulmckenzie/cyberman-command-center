package app

// TLS for the LAN camera listener (security review Priority 1).
//
// Design: Command Center generates ONE self-signed ECDSA P-256
// certificate on first run and persists it (cert 0600, key 0600,
// parent dir 0700) next to config.json as lan-cert.pem /
// lan-key.pem. The phone pins the certificate by its SHA-256
// fingerprint, shown in the dashboard status and printed at
// startup — no CA, no manual certificate files to copy, no
// plaintext fallback: the listener speaks TLS or nothing, so the
// bearer token never crosses the LAN in cleartext.
//
// Rotation: the cert is valid for ~2 years. On startup, an expired
// (or <30 days from expiry), corrupt, or mismatched cert/key pair
// is regenerated and the NEW fingerprint is printed/logged; the
// phone will reject the new cert until Joseph re-pins the new
// fingerprint in CybermanWatch (explicit, never silent). Deleting
// lan-cert.pem + lan-key.pem forces the same rotation manually.
// See README "LAN camera TLS" for setup/migration.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cyberman-command-center/internal/securefile"
)

const (
	lanCertFile = "lan-cert.pem"
	lanKeyFile  = "lan-key.pem"
	lanCertLife = 2 * 365 * 24 * time.Hour
	// Regenerate when this close to expiry so a cert never dies
	// mid-use without a startup-visible rotation.
	lanCertRenewBefore = 30 * 24 * time.Hour
)

// lanTLSIdentity is a loaded/generated cert plus its pin.
type lanTLSIdentity struct {
	cert        tls.Certificate
	fingerprint string // lowercase hex SHA-256 of the leaf DER
	rotated     bool   // true when this call generated a fresh cert
}

// fingerprintOf returns the SHA-256 pin for a DER certificate.
func fingerprintOf(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// formatFingerprint renders a pin as colon-separated byte pairs
// for eyeball comparison during pairing.
func formatFingerprint(fp string) string {
	var parts []string
	for i := 0; i+2 <= len(fp); i += 2 {
		parts = append(parts, strings.ToUpper(fp[i:i+2]))
	}
	return strings.Join(parts, ":")
}

// loadOrCreateLanTLS returns the persisted LAN identity in dir,
// generating (or rotating) it when missing/expired/corrupt.
func loadOrCreateLanTLS(dir string) (*lanTLSIdentity, error) {
	if err := securefile.EnsureDir(dir); err != nil {
		return nil, err
	}
	certPath := filepath.Join(dir, lanCertFile)
	keyPath := filepath.Join(dir, lanKeyFile)
	// Tighten existing files; reject symlinks.
	for _, p := range []string{certPath, keyPath} {
		if err := securefile.SecureExisting(p); err != nil {
			return nil, err
		}
	}
	if cert, leaf, err := loadLanPair(certPath, keyPath); err == nil {
		if time.Until(leaf.NotAfter) > lanCertRenewBefore &&
			time.Now().After(leaf.NotBefore.Add(-time.Hour)) {
			return &lanTLSIdentity{cert: cert, fingerprint: fingerprintOf(leaf.Raw)}, nil
		}
		// Expired / near expiry / not yet valid: rotate below.
	}
	cert, leaf, err := generateLanPair(certPath, keyPath)
	if err != nil {
		return nil, err
	}
	return &lanTLSIdentity{
		cert: cert, fingerprint: fingerprintOf(leaf.Raw), rotated: true,
	}, nil
}

func loadLanPair(certPath, keyPath string) (tls.Certificate, *x509.Certificate, error) {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	if len(cert.Certificate) == 0 {
		return tls.Certificate{}, nil, fmt.Errorf("empty certificate chain")
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	cert.Leaf = leaf
	return cert, leaf, nil
}

func generateLanPair(certPath, keyPath string) (tls.Certificate, *x509.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Cyberman Command Center LAN"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(lanCertLife),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	// SANs for this Mac's current names/addresses are informational
	// (the phone pins the fingerprint, not the name), but include
	// them so standard validators also see a sane cert.
	if host, err := os.Hostname(); err == nil && host != "" {
		tmpl.DNSNames = append(tmpl.DNSNames, host)
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
				tmpl.IPAddresses = append(tmpl.IPAddresses, ipnet.IP)
			}
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	// Key first, then cert: a crash between them leaves a mismatched
	// pair, which the next startup detects and rotates — never a
	// silently half-valid identity.
	if err := securefile.AtomicWrite(keyPath, keyPEM); err != nil {
		return tls.Certificate{}, nil, err
	}
	if err := securefile.AtomicWrite(certPath, certPEM); err != nil {
		return tls.Certificate{}, nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	return tls.Certificate{
		Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf,
	}, leaf, nil
}

// lanTLSConfig is the server TLS config: TLS 1.2+, this cert only.
func (id *lanTLSIdentity) serverConfig() *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{id.cert},
		MinVersion:   tls.VersionTLS12,
	}
}

// pinnedClientConfig builds a client config that accepts exactly
// one certificate fingerprint (used by tests and documented for
// the Android client). Any other cert — including a valid cert
// from a different Command Center — is rejected.
func pinnedClientConfig(fingerprint string) *tls.Config {
	want := strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(fingerprint))
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // replaced by the pin check below
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return fmt.Errorf("server presented no certificate")
			}
			if got := fingerprintOf(rawCerts[0]); got != want {
				return fmt.Errorf("certificate fingerprint mismatch: got %s", got)
			}
			return nil
		},
	}
}
