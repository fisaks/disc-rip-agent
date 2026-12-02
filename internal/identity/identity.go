// Package identity holds the Ed25519 key that makes this computer known to VID.
package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const keyFile = "agent.key"

// Identity is the key pair of this agent. The key lives in the profile of the user who runs the agent.
type Identity struct {
	private ed25519.PrivateKey
	// PublicKey is the SPKI DER, base64: what VID registers.
	PublicKey string
	// Fingerprint is the sha256 of the SPKI DER, hex. VID shows the same, and the user compares them before accepting.
	Fingerprint string
}

// Load reads the key in dir, or creates it on the first start.
func Load(dir string) (*Identity, error) {
	path := filepath.Join(dir, keyFile)
	encoded, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return create(dir, path)
	}
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("%s is not a valid key: run the agent with --reset to link this computer again", path)
	}
	return fromPrivate(ed25519.PrivateKey(raw))
}

// Remove deletes the key in dir, so the next start links this computer as a new agent. It reports whether there was a key.
func Remove(dir string) (bool, error) {
	err := os.Remove(filepath.Join(dir, keyFile))
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

func create(dir, path string) (*Identity, error) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(private)), 0o600); err != nil {
		return nil, err
	}
	return fromPrivate(private)
}

func fromPrivate(private ed25519.PrivateKey) (*Identity, error) {
	der, err := x509.MarshalPKIXPublicKey(private.Public())
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(der)
	return &Identity{
		private:     private,
		PublicKey:   base64.StdEncoding.EncodeToString(der),
		Fingerprint: hex.EncodeToString(sum[:]),
	}, nil
}

// shortLength is how much of the fingerprint a person compares: 20 hex digits, 80 bits.
const shortLength = 20

// Short is the fingerprint as a person compares it: 20 hex digits in upper case, in groups of four.
// VID's UI shows the same text (fingerprintText in RipPage.tsx), keep them the same.
func (i *Identity) Short() string {
	short := strings.ToUpper(i.Fingerprint[:shortLength])
	groups := make([]string, 0, shortLength/4)
	for start := 0; start < shortLength; start += 4 {
		groups = append(groups, short[start:start+4])
	}
	return strings.Join(groups, " ")
}

// ID is the agent id VID derives from the key: the first 16 hex digits of the fingerprint.
func (i *Identity) ID() string {
	return i.Fingerprint[:16]
}

// Sign signs what VID asks for, base64.
func (i *Identity) Sign(message []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(i.private, message))
}
