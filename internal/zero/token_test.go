package zero

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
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

// testSVIDAlg signs with the curve's hash and writes the header alg as given,
// so a test can pair any alg with any key.
func testSVIDAlg(t *testing.T, k *ecdsa.PrivateKey, alg string, claims map[string]any) string {
	t.Helper()
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	in := enc(map[string]string{"alg": alg, "kid": "k1"}) + "." + enc(claims)
	var sum []byte
	if k.Curve == elliptic.P384() {
		h := sha512.Sum384([]byte(in))
		sum = h[:]
	} else {
		h := sha256.Sum256([]byte(in))
		sum = h[:]
	}
	r, s, err := ecdsa.Sign(rand.Reader, k, sum)
	if err != nil {
		t.Fatal(err)
	}
	size := (k.Curve.Params().BitSize + 7) / 8
	sig := make([]byte, 2*size)
	r.FillBytes(sig[:size])
	s.FillBytes(sig[size:])
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestVerifySVIDCurves(t *testing.T) {
	now := time.Now()
	id := "spiffe://openshell.local/openshell/sandbox/abc"
	claims := map[string]any{"sub": id, "aud": "zero-cp", "exp": now.Add(time.Minute).Unix()}
	p256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	keyOf := func(k *ecdsa.PrivateKey) func(string) (crypto.PublicKey, error) {
		return func(kid string) (crypto.PublicKey, error) {
			if kid != "k1" {
				return nil, errors.New("unknown key")
			}
			return &k.PublicKey, nil
		}
	}
	// Round trip through the bundle parser, as zero gets keys from SPIRE.
	bundle := func(k *ecdsa.PrivateKey, crv string, size int) []byte {
		pad := func(n *big.Int) string {
			b := make([]byte, size)
			n.FillBytes(b)
			return base64.RawURLEncoding.EncodeToString(b)
		}
		return []byte(fmt.Sprintf(`{"keys":[{"use":"jwt-svid","kty":"EC","crv":%q,"kid":"k1","x":%q,"y":%q}]}`,
			crv, pad(k.X), pad(k.Y)))
	}
	cases := []struct {
		name  string
		key   *ecdsa.PrivateKey
		alg   string
		ok    bool
		parse func() (crypto.PublicKey, error)
	}{
		{"ES256 on P-256", p256, "ES256", true, nil},
		{"ES384 on P-384", p384, "ES384", true, nil},
		{"ES384 header on P-256 key", p256, "ES384", false, nil},
		{"ES256 header on P-384 key", p384, "ES256", false, nil},
		{"unknown alg on P-384", p384, "none", false, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tok := testSVIDAlg(t, c.key, c.alg, claims)
			_, err := verifySVID(tok, "zero-cp", keyOf(c.key), now)
			if c.ok != (err == nil) {
				t.Fatalf("ok=%v, err=%v", c.ok, err)
			}
		})
	}
	t.Run("P-384 bundle key verifies ES384", func(t *testing.T) {
		keys, err := parseSVIDKeys(bundle(p384, "P-384", 48))
		if err != nil {
			t.Fatal(err)
		}
		tok := testSVIDAlg(t, p384, "ES384", claims)
		if got, err := verifySVID(tok, "zero-cp", func(kid string) (crypto.PublicKey, error) { return keys[kid], nil }, now); err != nil || got != id {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("P-384 with ES256 header from the bundle is rejected", func(t *testing.T) {
		keys, _ := parseSVIDKeys(bundle(p384, "P-384", 48))
		tok := testSVIDAlg(t, p384, "ES256", claims)
		if _, err := verifySVID(tok, "zero-cp", func(kid string) (crypto.PublicKey, error) { return keys[kid], nil }, now); err == nil {
			t.Fatal("accepted ES256 with a P-384 key")
		}
	})
}
