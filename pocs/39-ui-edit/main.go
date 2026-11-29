// Command poc39 is a stand-in for a localhost web UI that edits zero's YAML
// config. It exists to answer issue #165: can a small UI change a few settings
// without letting another origin change anything, without losing the file's
// comments and key order, and without a torn write?
//
// It is not zero's real UI. It listens only on 127.0.0.1 on a port picked by
// the kernel at run time. The port and the one-time code are written to files
// in ZERO_DIR, never to stdout.
package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"go.yaml.in/yaml/v3"
)

const maxBody = 64 << 10

// Settings that would let the agent reach more than it does today. The UI
// never writes them; they have to be changed in the file by hand.
var widenFields = map[string]bool{
	"directories":   true,
	"tools":         true,
	"models":        true,
	"providers":     true,
	"provider_keys": true,
	"parts":         true,
	"runtime":       true,
}

var workspaceAllowed = map[string]bool{
	"model":        true,
	"instructions": true,
	"skills":       true,
}

type workspaceBody struct {
	Model        string   `json:"model"`
	Instructions []string `json:"instructions"`
	Skills       []string `json:"skills"`
}

type currentBody struct {
	Current string `json:"current"`
}

// config is the plain form used only to check that a file loads. Every key
// that can appear in the file must be here, because KnownFields(true) refuses
// anything else.
type config struct {
	Current    string               `yaml:"current"`
	Workspaces map[string]workspace `yaml:"workspaces"`
}

type workspace struct {
	Directories  []string `yaml:"directories"`
	Models       []string `yaml:"models"`
	Model        string   `yaml:"model"`
	Tools        []string `yaml:"tools"`
	Instructions []string `yaml:"instructions"`
	Skills       []string `yaml:"skills"`
}

type session struct {
	token string
}

type server struct {
	config   string
	dir      string
	port     int
	code     string
	codeUsed bool
	sessions map[string]session
	mu       sync.Mutex
}

func main() {
	if len(os.Args) >= 2 {
		switch os.Args[1] {
		case "roundtrip":
			if len(os.Args) != 3 {
				log.Fatal("usage: poc39 roundtrip FILE")
			}
			if err := roundtrip(os.Args[2]); err != nil {
				log.Fatal(err)
			}
			return
		case "check":
			if len(os.Args) != 3 {
				log.Fatal("usage: poc39 check FILE")
			}
			if err := checkFile(os.Args[2]); err != nil {
				log.Fatal(err)
			}
			fmt.Println("ok")
			return
		}
	}
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}

func serve() error {
	dir := os.Getenv("ZERO_DIR")
	config := os.Getenv("ZERO_CONFIG")
	if dir == "" || config == "" {
		return errors.New("ZERO_DIR and ZERO_CONFIG are required")
	}
	code, err := randomHex(32)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "code"), []byte(code+"\n"), 0600); err != nil {
		return err
	}

	s := &server{config: config, dir: dir, code: code, sessions: make(map[string]session)}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	addr := fmt.Sprintf("127.0.0.1:%d", s.port)
	if err := os.WriteFile(filepath.Join(dir, "addr"), []byte(addr+"\n"), 0600); err != nil {
		ln.Close()
		return err
	}

	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		writeError(w, http.StatusForbidden, "cross-origin request refused")
	}))

	return http.Serve(ln, protection.Handler(http.HandlerFunc(s.route)))
}

func (s *server) route(w http.ResponseWriter, r *http.Request) {
	want := fmt.Sprintf("127.0.0.1:%d", s.port)
	also := fmt.Sprintf("localhost:%d", s.port)
	if r.Host != want && r.Host != also {
		setSecurityHeaders(w)
		writeError(w, http.StatusForbidden, "this Host header is not allowed")
		return
	}
	setSecurityHeaders(w)

	switch {
	case r.URL.Path == "/enter":
		s.enter(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/workspace/"):
		name := strings.TrimPrefix(r.URL.Path, "/api/workspace/")
		s.editWorkspace(w, r, name)
	case r.URL.Path == "/api/current":
		s.editCurrent(w, r)
	default:
		writeError(w, http.StatusNotFound, "no such route")
	}
}

func (s *server) enter(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}

	s.mu.Lock()
	if s.codeUsed || r.URL.Query().Get("code") != s.code {
		s.mu.Unlock()
		writeError(w, http.StatusUnauthorized, "bad or already used one-time code")
		return
	}
	s.codeUsed = true
	s.mu.Unlock()

	sid, err := randomHex(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	token, err := randomHex(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	s.mu.Lock()
	s.sessions[sid] = session{token: token}
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     "sid",
		Value:    sid,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

// auth applies the method, content type, cookie and token checks in that
// order, so each refusal has one clear status.
func (s *server) auth(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return false
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "need Content-Type: application/json")
		return false
	}
	cookie, err := r.Cookie("sid")
	if err != nil {
		writeError(w, http.StatusUnauthorized, "no session cookie")
		return false
	}
	s.mu.Lock()
	sess, ok := s.sessions[cookie.Value]
	s.mu.Unlock()
	if !ok {
		writeError(w, http.StatusUnauthorized, "no session cookie")
		return false
	}
	got := r.Header.Get("X-Zero-Token")
	if subtle.ConstantTimeCompare([]byte(got), []byte(sess.token)) != 1 {
		writeError(w, http.StatusForbidden, "bad token")
		return false
	}
	return true
}

func (s *server) editWorkspace(w http.ResponseWriter, r *http.Request, name string) {
	if !s.auth(w, r) {
		return
	}
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	if !checkKeys(w, body, workspaceAllowed) {
		return
	}
	var in workspaceBody
	if err := decodeStrict(bytes.NewReader(body), &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}

	var change func(*yaml.Node, *config) error
	switch {
	case in.Model != "":
		change = changeModel(name, in.Model)
	case in.Instructions != nil:
		change = changeList(name, "instructions", in.Instructions)
	case in.Skills != nil:
		change = changeList(name, "skills", in.Skills)
	default:
		writeError(w, http.StatusBadRequest, "nothing to change")
		return
	}
	s.commit(w, change)
}

func (s *server) editCurrent(w http.ResponseWriter, r *http.Request) {
	if !s.auth(w, r) {
		return
	}
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	if !checkKeys(w, body, map[string]bool{"current": true}) {
		return
	}
	var in currentBody
	if err := decodeStrict(bytes.NewReader(body), &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	if in.Current == "" {
		writeError(w, http.StatusBadRequest, "nothing to change")
		return
	}
	s.commit(w, changeCurrent(in.Current))
}

// commit holds one exclusive lock over the whole read-change-check-write.
func (s *server) commit(w http.ResponseWriter, change func(*yaml.Node, *config) error) {
	if err := s.change(change); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) change(change func(*yaml.Node, *config) error) error {
	lockPath := s.config + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)

	data, err := os.ReadFile(s.config)
	if err != nil {
		return err
	}
	var cfg config
	if err := decodeConfig(data, &cfg); err != nil {
		return fmt.Errorf("current file does not load: %w", err)
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	if err := change(&doc, &cfg); err != nil {
		return err
	}

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		enc.Close()
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}

	var rebuilt config
	if err := decodeConfig(out.Bytes(), &rebuilt); err != nil {
		return fmt.Errorf("edited file would not load: %w", err)
	}
	return atomicWrite(s.config, out.Bytes())
}

func decodeConfig(data []byte, dst *config) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	return dec.Decode(dst)
}

func checkFile(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var cfg config
	return decodeConfig(data, &cfg)
}

func atomicWrite(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".zero-config-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			os.Remove(name)
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(name, 0600); err != nil {
		return err
	}
	if err = os.Rename(name, path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func changeModel(name, model string) func(*yaml.Node, *config) error {
	return func(doc *yaml.Node, cfg *config) error {
		ws, ok := cfg.Workspaces[name]
		if !ok {
			return fmt.Errorf("no workspace named %q", name)
		}
		if !modelAllowed(ws.Models, model) {
			return fmt.Errorf("model %q is not allowed for workspace %q", model, name)
		}
		wsNode := mapValue(mapValue(docMapping(doc), "workspaces"), name)
		if wsNode == nil {
			return errors.New("workspace missing from file")
		}
		if value := mapValue(wsNode, "model"); value != nil {
			value.Value = model // keep Tag, Style and the line comment
		} else {
			appendKey(wsNode, "model", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: model})
		}
		return nil
	}
}

func changeList(name, key string, values []string) func(*yaml.Node, *config) error {
	return func(doc *yaml.Node, cfg *config) error {
		if _, ok := cfg.Workspaces[name]; !ok {
			return fmt.Errorf("no workspace named %q", name)
		}
		wsNode := mapValue(mapValue(docMapping(doc), "workspaces"), name)
		if wsNode == nil {
			return errors.New("workspace missing from file")
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, v := range values {
			seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
		}
		if old := mapValue(wsNode, key); old != nil {
			head, line, foot := old.HeadComment, old.LineComment, old.FootComment
			*old = *seq
			old.HeadComment, old.LineComment, old.FootComment = head, line, foot
		} else {
			appendKey(wsNode, key, seq)
		}
		return nil
	}
}

func changeCurrent(name string) func(*yaml.Node, *config) error {
	return func(doc *yaml.Node, cfg *config) error {
		if _, ok := cfg.Workspaces[name]; !ok {
			return fmt.Errorf("no workspace named %q", name)
		}
		value := mapValue(docMapping(doc), "current")
		if value == nil {
			return errors.New("current missing from file")
		}
		value.Value = name // keep the line comment
		return nil
	}
}

func modelAllowed(models []string, want string) bool {
	for _, m := range models {
		if m == want {
			return true
		}
		if ok, _ := path.Match(m, want); ok {
			return true
		}
	}
	return false
}

func docMapping(doc *yaml.Node) *yaml.Node {
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		return doc.Content[0]
	}
	return doc
}

func mapValue(mapping *yaml.Node, key string) *yaml.Node {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func appendKey(mapping *yaml.Node, key string, value *yaml.Node) {
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		value,
	)
}

func roundtrip(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	wsNode := mapValue(mapValue(docMapping(&doc), "workspaces"), "app")
	if wsNode == nil {
		return errors.New("no app workspace in file")
	}
	if value := mapValue(wsNode, "model"); value != nil {
		value.Value = "probe/new-model"
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		enc.Close()
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	_, err = os.Stdout.Write(out.Bytes())
	return err
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "body is over 64 KiB")
		return nil, false
	}
	return body, true
}

func checkKeys(w http.ResponseWriter, body []byte, allowed map[string]bool) bool {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		writeError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return false
	}
	for key := range raw {
		if allowed[key] {
			continue
		}
		if widenFields[key] {
			writeError(w, http.StatusForbidden, fmt.Sprintf(
				"setting %q widens what the agent can reach and must be changed in the file by hand", key))
		} else {
			writeError(w, http.StatusForbidden, fmt.Sprintf(
				"unknown field %q; only model, instructions and skills can be changed here", key))
		}
		return false
	}
	return true
}

func decodeStrict(r io.Reader, dst any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func setSecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
