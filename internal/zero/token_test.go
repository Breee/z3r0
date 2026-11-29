package zero

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func testSVID(t *testing.T, k *ecdsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	in := enc(map[string]string{"alg": "ES256", "kid": "k1"}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(in))
	r, s, err := ecdsa.Sign(rand.Reader, k, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestVerifySVID(t *testing.T) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	keys := func(kid string) (crypto.PublicKey, error) {
		if kid != "k1" {
			return nil, errors.New("unknown key")
		}
		return &k.PublicKey, nil
	}
	now := time.Now()
	id := "spiffe://openshell.local/openshell/sandbox/abc"
	good := map[string]any{"sub": id, "aud": []string{"zero-cp"}, "exp": now.Add(time.Minute).Unix()}
	if got, err := verifySVID(testSVID(t, k, good), "zero-cp", keys, now); err != nil || got != id {
		t.Fatalf("good token: %q %v", got, err)
	}
	bad := map[string]string{
		"other key":      testSVID(t, other, good),
		"expired":        testSVID(t, k, map[string]any{"sub": id, "aud": "zero-cp", "exp": now.Add(-time.Minute).Unix()}),
		"other audience": testSVID(t, k, map[string]any{"sub": id, "aud": "other", "exp": now.Add(time.Minute).Unix()}),
		"not a token":    "x.y",
	}
	for name, tok := range bad {
		if _, err := verifySVID(tok, "zero-cp", keys, now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
