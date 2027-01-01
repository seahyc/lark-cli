package drafts

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

func private(t *testing.T, text string) *ecdh.PrivateKey {
	t.Helper()
	key, err := pushKey(text)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// The example of RFC 8291, section 5 and appendix A.
func TestSealIsTheStandards(t *testing.T) {
	to, auth, err := readKeys("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", "BTBZMqHH6r4Tts7J_aSIgg")
	if err != nil {
		t.Fatal(err)
	}
	salt, _ := b64.DecodeString("DGv6ra1nlYgDCS1FRnbzlw")
	got, err := seal([]byte("When I grow up, I want to be a watermelon"), to, auth, private(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"), salt)
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Fatal(b64.EncodeToString(got))
	}
	if _, err := seal(make([]byte, pushSize), to, auth, private(t, newPushKey()), salt); err == nil {
		t.Fatal("more than one record")
	}
}

func TestOnlyPushServicesAreAsked(t *testing.T) {
	for _, good := range []string{"https://web.push.apple.com/abc", "https://api.push.apple.com/3/x", "https://fcm.googleapis.com/fcm/send/x:y", "https://updates.push.services.mozilla.com/wpush/v2/x", "https://db5p.notify.windows.com/w/?token=x"} {
		if !pushHost(good) {
			t.Error("refused", good)
		}
	}
	for _, bad := range []string{"", "http://web.push.apple.com/a", "https://web.push.apple.com:443/a", "https://web.push.apple.com:8443/a", "https://me" + "@web.push.apple.com/a", "https://web.push.apple.com.evil.test/a", "https://evilpush.apple.com/a",
		"https://.push.apple.com/a", "https://push.apple.com/a", "https://x:1.push.apple.com/a", "https://127.0.0.1/a", "https://[::1]/a", "https://localhost/a", "https://x.fcm.googleapis.com/a", "https://fcm.googleapis.com./a", "https://evil.test/#.push.apple.com",
		"https://evil.test\\.push.apple.com/a", "https://evil.test%2f.push.apple.com/a", "//web.push.apple.com/a", "https:web.push.apple.com", "https://fcm.googleapis.com/" + strings.Repeat("a", 2000)} {
		if pushHost(bad) {
			t.Error("let through", bad)
		}
	}
}

// phones is a push service, and the browsers behind it. It checks what the real ones check.
type phones struct {
	t      *testing.T
	w      *world
	keys   map[string]*ecdh.PrivateKey // by address
	got    map[string][]showing
	answer map[string]int
	down   bool
}

var phoneAuth = []byte("0123456789abcdef")

func newPhones(w *world) *phones {
	p := &phones{t: w.t, w: w, keys: map[string]*ecdh.PrivateKey{}, got: map[string][]showing{}, answer: map[string]int{}}
	w.store.pusher.Transport = p
	return p
}

func (p *phones) RoundTrip(r *http.Request) (*http.Response, error) {
	if p.down {
		return nil, errors.New("no network")
	}
	p.w.store.mu.Lock() // so that the calls for several devices come one after another
	defer p.w.store.mu.Unlock()
	at := r.URL.String()
	code := p.answer[at]
	if code == 0 {
		code = 201
	}
	body, _ := io.ReadAll(r.Body)
	if r.Method != "POST" || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" || r.Header.Get("Urgency") != "high" {
		p.t.Errorf("%v %v", r.Method, r.Header)
	}
	p.checkSender(r)
	if code/100 == 2 {
		var s showing
		raw := p.open(p.keys[at], body)
		if len(raw) > 1500 || json.Unmarshal(raw, &s) != nil || s.Title == "" || s.Token == "" {
			p.t.Errorf("%s", raw)
		}
		p.got[at] = append(p.got[at], s)
	}
	return &http.Response{StatusCode: code, Header: http.Header{"Location": {"https://127.0.0.1/"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
}

func (p *phones) checkSender(r *http.Request) {
	token, public, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "vapid t="), ", k=")
	part := strings.Split(token, ".")
	if len(part) != 3 {
		p.t.Errorf("no signature: %s", token)
		return
	}
	point, _ := b64.DecodeString(public)
	signature, _ := b64.DecodeString(part[2])
	sum := sha256.Sum256([]byte(part[0] + "." + part[1]))
	key := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(point[1:33]), Y: new(big.Int).SetBytes(point[33:])}
	if len(signature) != 64 || !ecdsa.Verify(key, sum[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		p.t.Error("the signature is wrong")
	}
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	raw, _ := b64.DecodeString(part[1])
	json.Unmarshal(raw, &claims)
	if left := time.Unix(claims.Exp, 0).Sub(p.w.now); claims.Aud != "https://"+r.URL.Host || claims.Sub != origin || left <= 0 || left > 24*time.Hour {
		p.t.Errorf("%s", raw)
	}
}

// open is the browser's half of RFC 8291.
func (p *phones) open(key *ecdh.PrivateKey, body []byte) []byte {
	salt, from, sealed := body[:16], body[21:86], body[86:]
	sender, err := ecdh.P256().NewPublicKey(from)
	if err != nil {
		p.t.Fatal(err)
	}
	shared, _ := key.ECDH(sender)
	secret, _ := hkdf.Key(sha256.New, shared, phoneAuth, "WebPush: info\x00"+string(key.PublicKey().Bytes())+string(from), 32)
	k, _ := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(k)
	gcm, _ := cipher.NewGCM(block)
	raw, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	return bytes.TrimSuffix(raw, []byte{2})
}

// add turns notifications on for a made-up phone, as its page does.
func (p *phones) add(name string) string {
	p.t.Helper()
	at := "https://web.push.apple.com/" + name
	key := private(p.t, newPushKey())
	p.keys[at] = key
	if code := p.w.post("/api/push/on", map[string]string{"endpoint": at, "p256dh": b64.EncodeToString(key.PublicKey().Bytes()), "auth": b64.EncodeToString(phoneAuth)}, nil); code != 200 {
		p.t.Fatal(code)
	}
	return at
}

// prove adds one that has shown a test.
func (p *phones) prove(name string) string {
	p.t.Helper()
	at := p.add(name)
	if code := p.w.post("/api/push/test", map[string]string{"endpoint": at}, nil); code != 200 {
		p.t.Fatal(code)
	}
	p.seen(p.last(at), false)
	p.got[at] = nil
	return at
}

func (p *phones) last(at string) showing {
	p.t.Helper()
	if len(p.got[at]) == 0 {
		p.t.Fatal("no push arrived")
	}
	return p.got[at][len(p.got[at])-1]
}

func (p *phones) seen(s showing, opened bool) {
	p.t.Helper()
	if code := p.w.post("/api/push/seen", map[string]any{"token": s.Token, "opened": opened}, nil); code != 200 {
		p.t.Fatal(code)
	}
}

// pass lets time go by, with the notices that come in it.
func (w *world) pass(by time.Duration) {
	w.now = w.now.Add(by)
	w.store.Remind()
	w.store.Remind()
}
