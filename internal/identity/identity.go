// SPDX-License-Identifier: GPL-3.0-only

// Package identity keeps what makes this PC recognisable to its phones: a
// certificate and the secret in the QR code. Both are created once, so a phone
// has to pair only once.
package identity

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"foldkite/internal/files"
)

// ErrDamaged means that the identity file exists but cannot be used.
var ErrDamaged = errors.New("identity file is damaged")

// pairingVersion is raised when phones need to be updated to read the QR code.
const pairingVersion = 1

// stored is the content of the identity file.
type stored struct {
	ID          string `json:"id"`
	Token       string `json:"token"`
	Certificate []byte `json:"cert"`
	Key         []byte `json:"key"`
	WindowKey   string `json:"ui"`
}

// Identity is safe for use by several goroutines.
type Identity struct {
	Name string // shown on the phone
	Port int    // where phones connect

	path string
	mu   sync.Mutex
	data stored
}

// Load reads the identity from a file, or creates it on the first start.
func Load(path string) (*Identity, error) {
	id := &Identity{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return id, id.create()
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &id.data); err != nil || id.data.Token == "" || len(id.data.Certificate) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrDamaged, path)
	}
	if id.data.WindowKey == "" { // written by an early version
		id.data.WindowKey = Secret(32)
		return id, id.save()
	}
	return id, nil
}

func (id *Identity) create() error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	// Phones trust exactly this certificate by its fingerprint, so its name and
	// lifetime carry no security meaning.
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(now.UnixNano()),
		Subject:      pkix.Name{CommonName: "Foldkite"},
		DNSNames:     []string{"foldkite.local"},
		NotBefore:    now.Add(-24 * time.Hour),
		NotAfter:     now.AddDate(20, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	certificate, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	id.data = stored{ID: Secret(16), Token: Secret(32), Certificate: certificate, Key: encoded, WindowKey: Secret(32)}
	if err := os.MkdirAll(filepath.Dir(id.path), 0o700); err != nil {
		return err
	}
	return id.save()
}

func (id *Identity) save() error { return files.WriteJSON(id.path, id.data) }

// Secret returns n random bytes in hex. It cannot fail: Go stops the program if
// the system has no randomness.
func Secret(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var idPattern = regexp.MustCompile(`^[0-9A-Za-z-]{8,64}$`)

// ValidID reports whether a phone may choose this ID, for itself or for a text. The
// window puts IDs into addresses and lists, so they must not contain anything special.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// ID tells this PC from others. It is not secret.
func (id *Identity) ID() string { return id.data.ID }

// WindowKey opens the local page. Other users of this PC do not have it.
func (id *Identity) WindowKey() string { return id.data.WindowKey }

// ShowKey lets a second copy of the program ask for the window, and nothing else.
// Another program that has taken the port learns nothing useful from it.
func (id *Identity) ShowKey() string {
	mac := hmac.New(sha256.New, []byte(id.data.WindowKey))
	mac.Write([]byte("show"))
	return hex.EncodeToString(mac.Sum(nil))
}

// Token is the secret in the QR code, which lets a phone introduce itself.
func (id *Identity) Token() string {
	id.mu.Lock()
	defer id.mu.Unlock()
	return id.data.Token
}

// RenewToken makes earlier QR codes worthless.
func (id *Identity) RenewToken() error {
	id.mu.Lock()
	defer id.mu.Unlock()
	old := id.data.Token
	id.data.Token = Secret(32)
	if err := id.save(); err != nil {
		id.data.Token = old
		return err
	}
	return nil
}

// TLS returns the configuration for the server the phones connect to.
func (id *Identity) TLS() (*tls.Config, error) {
	key, err := x509.ParsePKCS8PrivateKey(id.data.Key)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{id.data.Certificate}, PrivateKey: key}},
	}, nil
}

// PairingCode is the content of the QR code. See docs/protocol.md.
func (id *Identity) PairingCode() string {
	fingerprint := sha256.Sum256(id.data.Certificate)
	b, _ := json.Marshal(struct {
		Version     int      `json:"v"`
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		Hosts       []string `json:"hosts"`
		Port        int      `json:"port"`
		Fingerprint string   `json:"fp"`
		Token       string   `json:"token"`
	}{pairingVersion, id.data.ID, id.Name, Hosts(), id.Port, hex.EncodeToString(fingerprint[:]), id.Token()})
	return string(b)
}
