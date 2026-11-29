// PoC 37 (#178): the answer zero-cp gives agentgateway for one request.
// The caller shows the tool key of a sandbox; the answer carries that workspace's forge token and tool list.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18090", "listen address")
	dir := flag.String("sessions", "", "directory with one directory per session, named by the SHA-256 of its tool key (files: name, token, tools)")
	logFile := flag.String("log", "", "file for one JSON line per decision")
	flag.Parse()

	out := os.Stdout
	if *logFile != "" {
		f, err := os.OpenFile(*logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			log.Fatal(err)
		}
		out = f
	}
	enc := json.NewEncoder(out)
	decide := func(w http.ResponseWriter, session, reason string, ok bool) {
		enc.Encode(map[string]any{"time": time.Now().UTC().Format(time.RFC3339), "session": session, "allowed": ok, "reason": reason})
		if !ok {
			http.Error(w, reason, http.StatusForbidden)
		}
	}

	http.HandleFunc("/authz/", func(w http.ResponseWriter, r *http.Request) {
		key, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !found || key == "" {
			decide(w, "", "no key", false)
			return
		}
		sum := sha256.Sum256([]byte(key))
		session := filepath.Join(*dir, hex.EncodeToString(sum[:]))
		name, err := os.ReadFile(filepath.Join(session, "name"))
		if err != nil {
			decide(w, "", "unknown key", false)
			return
		}
		token, err := os.ReadFile(filepath.Join(session, "token"))
		if err != nil {
			decide(w, strings.TrimSpace(string(name)), "no token", false)
			return
		}
		tools, _ := os.ReadFile(filepath.Join(session, "tools"))
		w.Header().Set("X-Zero-Backend-Token", strings.TrimSpace(string(token)))
		w.Header().Set("X-Zero-Tools", strings.Join(strings.Fields(string(tools)), ","))
		decide(w, strings.TrimSpace(string(name)), "token and tool list of the session", true)
	})
	log.Fatal(http.ListenAndServe(*addr, nil))
}
