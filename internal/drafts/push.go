package drafts

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Web Push without a library: RFC 8291 encrypts what a device shows, so that the
// push service cannot read it, and RFC 8292 (VAPID, Voluntary Application Server
// Identification) signs who sends it.

const (
	pushLife = 12 * time.Hour // how long a push service keeps it for a phone that is off
	pushWait = 10 * time.Second
	pushSize = 4096
)

// errUnsubscribed: the push service no longer knows the device.
var errUnsubscribed = errors.New("the device is not subscribed any more")

// newPusher never follows a redirect: only the allowed hosts are ever asked.
func newPusher() *http.Client {
	return &http.Client{Timeout: pushWait, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// pushHost says whether an address a browser gave is a known push service. The
// server posts to it, so nothing else is let through.
func pushHost(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || len(endpoint) > 2000 || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" {
		return false
	}
	switch u.Host { // with the port, so one that names a port is not in the list
	case "web.push.apple.com", "fcm.googleapis.com", "updates.push.services.mozilla.com":
		return true
	}
	for _, under := range []string{".push.apple.com", ".notify.windows.com"} {
		if name, found := strings.CutSuffix(u.Host, under); found && name != "" && !strings.ContainsAny(name, ":[]%") {
			return true
		}
	}
	return false
}

func newPushKey() string {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err) // no randomness: nothing here can work
	}
	return b64.EncodeToString(key.Bytes())
}

// pushKey reads the kept private key.
func pushKey(kept string) (*ecdh.PrivateKey, error) {
	raw, err := b64.DecodeString(kept)
	if err == nil {
		var key *ecdh.PrivateKey
		if key, err = ecdh.P256().NewPrivateKey(raw); err == nil {
			return key, nil
		}
	}
	return nil, errors.New("the key for notifications cannot be read")
}

// readKeys checks what a browser gave to encrypt for it.
func readKeys(public, auth string) (*ecdh.PublicKey, []byte, error) {
	raw, e1 := b64.DecodeString(strings.TrimRight(public, "="))
	secret, e2 := b64.DecodeString(strings.TrimRight(auth, "="))
	if e1 != nil || e2 != nil || len(secret) != 16 {
		return nil, nil, errors.New("unreadable keys")
	}
	key, err := ecdh.P256().NewPublicKey(raw)
	return key, secret, err
}

// seal encrypts text for a device as one aes128gcm record (RFC 8188 and 8291).
func seal(text []byte, device *ecdh.PublicKey, auth []byte, own *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	shared, err := own.ECDH(device)
	if err != nil {
		return nil, err
	}
	from := own.PublicKey().Bytes()
	info := "WebPush: info\x00" + string(device.Bytes()) + string(from)
	secret, err := hkdf.Key(sha256.New, shared, auth, info, 32)
	if err != nil {
		return nil, err
	}
	key, e1 := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, e2 := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12)
	if err := errors.Join(e1, e2); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	head := binary.BigEndian.AppendUint32(bytes.Clone(salt), pushSize)
	head = append(append(head, byte(len(from))), from...)
	if len(head)+len(text)+1+gcm.Overhead() > pushSize {
		return nil, errors.New("too long for a notification")
	}
	return gcm.Seal(head, nonce, append(bytes.Clone(text), 2), nil), nil // 2 ends the last record
}

// vapid is the Authorization header: who sends, to which push service, until when.
func vapid(key *ecdh.PrivateKey, endpoint, sender string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", errors.New("unreadable address")
	}
	public := key.PublicKey().Bytes() // 4, then X and Y
	signer := &ecdsa.PrivateKey{D: new(big.Int).SetBytes(key.Bytes()), PublicKey: ecdsa.PublicKey{Curve: elliptic.P256(),
		X: new(big.Int).SetBytes(public[1:33]), Y: new(big.Int).SetBytes(public[33:])}}
	claims, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": now.Add(12 * time.Hour).Unix(), "sub": sender})
	token := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(token))
	r, s, err := ecdsa.Sign(rand.Reader, signer, sum[:])
	if err != nil {
		return "", err
	}
	return "vapid t=" + token + "." + b64.EncodeToString(append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)) + ", k=" + b64.EncodeToString(public), nil
}

// post hands one notification to the push service of a device. Its errors never
// name the address: who knows it can find the device.
func (d *device) post(client *http.Client, key *ecdh.PrivateKey, sender string, text []byte, now time.Time) error {
	if !pushHost(d.Endpoint) {
		return errors.New("not a known push service")
	}
	to, auth, err := readKeys(d.Public, d.Auth)
	if err != nil {
		return err
	}
	own, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	body, err := seal(text, to, auth, own, salt)
	if err != nil {
		return err
	}
	signed, err := vapid(key, d.Endpoint, sender, now)
	if err != nil {
		return err
	}
	r, err := http.NewRequest(http.MethodPost, d.Endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("unreadable address")
	}
	r.Header.Set("Authorization", signed)
	r.Header.Set("Content-Encoding", "aes128gcm")
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("TTL", fmt.Sprint(int(pushLife.Seconds())))
	r.Header.Set("Urgency", "high")
	answer, err := client.Do(r)
	if err != nil {
		return errors.New("no answer from the push service")
	}
	defer answer.Body.Close()
	io.Copy(io.Discard, io.LimitReader(answer.Body, 4<<10))
	switch {
	case answer.StatusCode == http.StatusNotFound || answer.StatusCode == http.StatusGone:
		return errUnsubscribed
	case answer.StatusCode/100 != 2:
		return fmt.Errorf("the push service answered %d", answer.StatusCode)
	}
	return nil
}
