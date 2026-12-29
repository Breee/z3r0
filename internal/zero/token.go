package zero

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// The token endpoint of zero-cp (ADR 0068). A sandbox supervisor proves which
// sandbox it is with its JWT-SVID and gets the credential zero keeps for that
// sandbox. The agent in the sandbox has no SVID and cannot reach this port.
const (
	tokenAudience = "zero-cp"
	tokenSecret   = "models.secret"
	forgeSecret   = "forge.secret"
)

func tokenURL() string { return fmt.Sprintf("http://127.0.0.1:%d/token", gatePort) }

var (
	svidKeysMu sync.Mutex
	svidKeys   map[string]crypto.PublicKey
)

// svidKey returns the SPIRE key with that id; an unknown id reloads the bundle
// once, since SPIRE rotates its keys.
func svidKey(kid string) (crypto.PublicKey, error) {
	svidKeysMu.Lock()
	defer svidKeysMu.Unlock()
	if k, ok := svidKeys[kid]; ok {
		return k, nil
	}
	out, err := spire("bundle", "show", "-format", "spiffe")
	if err != nil {
		return nil, fmt.Errorf("identity bundle: %w", err)
	}
	keys, err := parseSVIDKeys([]byte(out))
	if err != nil {
		return nil, err
	}
	svidKeys = keys
	if k, ok := keys[kid]; ok {
		return k, nil
	}
	return nil, errors.New("unknown signing key")
}

func parseSVIDKeys(bundle []byte) (map[string]crypto.PublicKey, error) {
	var set struct {
		Keys []struct {
			Use, Kty, Kid, Crv, N, E, X, Y string
		} `json:"keys"`
	}
	if err := json.Unmarshal(bundle, &set); err != nil {
		return nil, fmt.Errorf("identity bundle: %w", err)
	}
	num := func(s string) *big.Int {
		b, _ := base64.RawURLEncoding.DecodeString(s)
		return new(big.Int).SetBytes(b)
	}
	keys := map[string]crypto.PublicKey{}
	for _, k := range set.Keys {
		if k.Use != "jwt-svid" || k.Kid == "" {
			continue
		}
		switch {
		case k.Kty == "RSA":
			keys[k.Kid] = &rsa.PublicKey{N: num(k.N), E: int(num(k.E).Int64())}
		case k.Kty == "EC" && k.Crv == "P-256":
			keys[k.Kid] = &ecdsa.PublicKey{Curve: elliptic.P256(), X: num(k.X), Y: num(k.Y)}
		case k.Kty == "EC" && k.Crv == "P-384":
			// SPIRE 1.17 defaults jwt_key_type to ec-p384 (ES384).
			keys[k.Kid] = &ecdsa.PublicKey{Curve: elliptic.P384(), X: num(k.X), Y: num(k.Y)}
		}
	}
	return keys, nil
}

// verifySVID checks a JWT-SVID and returns its SPIFFE ID.
func verifySVID(token, audience string, key func(kid string) (crypto.PublicKey, error), now time.Time) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("not a JWT")
	}
	var head struct{ Alg, Kid string }
	var claims struct {
		Sub string `json:"sub"`
		Exp int64  `json:"exp"`
		Aud any    `json:"aud"`
	}
	for i, v := range []any{&head, &claims} {
		b, err := base64.RawURLEncoding.DecodeString(parts[i])
		if err != nil || json.Unmarshal(b, v) != nil {
			return "", errors.New("not a JWT")
		}
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", errors.New("not a JWT")
	}
	k, err := key(head.Kid)
	if err != nil {
		return "", err
	}
	signed := []byte(parts[0] + "." + parts[1])
	ok := false
	switch pub := k.(type) {
	case *rsa.PublicKey:
		sum := sha256.Sum256(signed)
		ok = head.Alg == "RS256" && rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig) == nil
	case *ecdsa.PublicKey:
		// The algorithm follows the key's curve, so the header cannot pick
		// another one (no alg confusion): P-256 is ES256, P-384 is ES384.
		var (
			alg  string
			size int
			sum  []byte
		)
		switch pub.Curve {
		case elliptic.P256():
			alg, size = "ES256", 32
			h := sha256.Sum256(signed)
			sum = h[:]
		case elliptic.P384():
			alg, size = "ES384", 48
			h := sha512.Sum384(signed)
			sum = h[:]
		}
		ok = alg != "" && head.Alg == alg && len(sig) == 2*size &&
			ecdsa.Verify(pub, sum, new(big.Int).SetBytes(sig[:size]), new(big.Int).SetBytes(sig[size:]))
	}
	if !ok {
		return "", errors.New("bad signature")
	}
	if claims.Exp == 0 || now.Unix() >= claims.Exp {
		return "", errors.New("expired")
	}
	var aud []string
	switch a := claims.Aud.(type) {
	case string:
		aud = []string{a}
	case []any:
		for _, v := range a {
			if s, ok := v.(string); ok {
				aud = append(aud, s)
			}
		}
	}
	for _, a := range aud {
		if a == audience {
			return claims.Sub, nil
		}
	}
	return "", errors.New("wrong audience")
}

// tokenSandbox finds the state directory of the sandbox with that SPIFFE ID.
func tokenSandbox(spiffeID string) string {
	id, ok := strings.CutPrefix(spiffeID, "spiffe://"+identityPaths().TrustDomain+"/openshell/sandbox/")
	if !ok || id == "" {
		return ""
	}
	files, _ := filepath.Glob(filepath.Join(core.StateRoot(), "*", "identity.id"))
	for _, f := range files {
		if readState(filepath.Dir(f), "identity.id") == id {
			return filepath.Dir(f)
		}
	}
	return ""
}

func tokenRecord(dir, path, spiffeID, decision, reason string) {
	log.Printf("token: %s %s: %s", decision, spiffeID, reason)
	if dir == "" {
		return
	}
	gateLogMu.Lock()
	defer gateLogMu.Unlock()
	f, err := os.OpenFile(filepath.Join(dir, "gate.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	json.NewEncoder(f).Encode(map[string]string{
		"time": time.Now().UTC().Format(time.RFC3339), "sandbox": filepath.Base(dir),
		"identity": spiffeID, "path": path, "decision": decision, "reason": reason,
	})
}

// tokenHandler grants one kept credential of the sandbox that proves its
// identity: file is the state file that holds it, what names it in the record.
func tokenHandler(w http.ResponseWriter, r *http.Request, file, what string) {
	deny := func(dir, id, reason string) {
		tokenRecord(dir, r.URL.Path, id, "refused", reason)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"invalid_client"}`))
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if r.Method != http.MethodPost || !identityOn() {
		deny("", "", "no identity part, or not a POST")
		return
	}
	id, err := verifySVID(r.PostFormValue("client_assertion"), tokenAudience, svidKey, time.Now())
	if err != nil {
		deny("", "", err.Error())
		return
	}
	dir := tokenSandbox(id)
	if dir == "" {
		deny("", id, "no sandbox of zero has this identity")
		return
	}
	secret := readState(dir, file)
	if secret == "" {
		deny(dir, id, "no credential kept for this sandbox")
		return
	}
	tokenRecord(dir, r.URL.Path, id, "granted", what)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"access_token": secret, "token_type": "Bearer", "expires_in": 60})
}
