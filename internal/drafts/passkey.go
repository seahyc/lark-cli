package drafts

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
)

// Key is the public half of one of the owner's passkeys (ES256, the algorithm
// every phone and password manager offers). The first come from the
// configuration file, which only the administrator writes; others only with the
// signature of one that already works (keys.go, move.go).
type Key struct {
	ID string `json:"id"` // base64url, no padding
	X  string `json:"x"`
	Y  string `json:"y"`
}

// Assertion is what the browser returns from navigator.credentials.get, each
// field base64url without padding.
type Assertion struct {
	ID         string `json:"id"`
	ClientData string `json:"client_data"`
	AuthData   string `json:"auth_data"`
	Signature  string `json:"signature"`
}

const (
	flagPresent  = 0x01
	flagVerified = 0x04
)

var b64 = base64.RawURLEncoding

var errPasskey = errors.New("the passkey could not be verified")

func (k Key) public() (*ecdsa.PublicKey, error) {
	x, errX := b64.DecodeString(k.X)
	y, errY := b64.DecodeString(k.Y)
	if errX != nil || errY != nil || len(x) != 32 || len(y) != 32 {
		return nil, fmt.Errorf("passkey %.8s: x and y must be 32 bytes, base64url", k.ID)
	}
	key := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
	if _, err := key.ECDH(); err != nil { // checks that the point is on the curve
		return nil, fmt.Errorf("passkey %.8s: %w", k.ID, err)
	}
	return key, nil
}

// verifyAssertion checks one WebAuthn assertion: made by one of keys, for this
// site and this challenge, with the person present and verified.
func verifyAssertion(a Assertion, keys []Key, rpID, origin string, challenge []byte) error {
	var key *ecdsa.PublicKey
	for _, k := range keys {
		if k.ID == a.ID {
			var err error
			if key, err = k.public(); err != nil {
				return err
			}
		}
	}
	clientData, err1 := b64.DecodeString(a.ClientData)
	authData, err2 := b64.DecodeString(a.AuthData)
	signature, err3 := b64.DecodeString(a.Signature)
	if key == nil || err1 != nil || err2 != nil || err3 != nil {
		return errPasskey
	}
	var client struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}
	if json.Unmarshal(clientData, &client) != nil || client.Type != "webauthn.get" || client.Origin != origin ||
		client.CrossOrigin || len(challenge) == 0 || client.Challenge != b64.EncodeToString(challenge) {
		return errPasskey
	}
	site := sha256.Sum256([]byte(rpID))
	if len(authData) < 37 || !bytes.Equal(authData[:32], site[:]) || authData[32]&flagPresent == 0 || authData[32]&flagVerified == 0 {
		return errPasskey
	}
	said := sha256.Sum256(clientData)
	signed := sha256.Sum256(append(append([]byte{}, authData...), said[:]...))
	if !ecdsa.VerifyASN1(key, signed[:], signature) {
		return errPasskey
	}
	return nil
}
