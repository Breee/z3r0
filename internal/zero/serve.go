package zero

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
)

// zero-cp (#97, #119) is the zero service, the one long-running host process: it hosts the push
// gate for all sandboxes and keeps forge tokens renewed and orphans revoked,
// so neither depends on the next `zero up`.

const (
	serveUnit     = "zero-cp.service"
	upkeepEvery   = 10 * time.Minute
	serveGreeting = "zero-cp"
)

// Serve runs the service; it is the whole of the zero-cp binary.
func Serve() error {
	log.SetFlags(log.LstdFlags | log.LUTC)
	mcp := &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", mcpPort),
		Handler:           http.HandlerFunc(mcpOnlyHandler),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       pushTimeout,
		WriteTimeout:      pushTimeout,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	// The relay's port must bind: without it granted MCP calls fail silently,
	// so a failed bind stops zero-cp (systemd restarts it) instead of logging.
	ml, err := net.Listen("tcp", mcp.Addr)
	if err != nil {
		return fmt.Errorf("MCP relay cannot listen on %s: %w", mcp.Addr, err)
	}
	go func() {
		for {
			upkeep()
			time.Sleep(upkeepEvery)
		}
	}()
	addr := fmt.Sprintf("127.0.0.1:%d", gatePort)
	log.Printf("zero-cp: push gate on %s, upkeep every %s", addr, upkeepEvery)
	// the API failing never stops the gate: it is logged, and the gate runs on
	// (ADR 0096). A transient Accept error is retried inside apiServer.
	startAPI() // logs and goes on without an API when the socket fails
	srv := &http.Server{
		Addr:              addr,
		Handler:           http.HandlerFunc(gateHandler),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       pushTimeout,
		WriteTimeout:      pushTimeout,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	llm := &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", llmPort),
		Handler:           http.HandlerFunc(llmOnlyHandler),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       pushTimeout,
		WriteTimeout:      pushTimeout,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	// Without the model relay's port a sandbox's model calls fail, so a failed
	// bind stops zero-cp too.
	ll, err := net.Listen("tcp", llm.Addr)
	if err != nil {
		return fmt.Errorf("model relay cannot listen on %s: %w", llm.Addr, err)
	}
	go func() {
		if err := llm.Serve(ll); err != nil {
			log.Printf("zero-cp: model relay on %s stopped: %v", llm.Addr, err)
		}
	}()
	go func() {
		if err := mcp.Serve(ml); err != nil {
			log.Printf("zero-cp: MCP relay on %s stopped: %v", mcp.Addr, err)
		}
	}()
	return srv.ListenAndServe()
}

// mcpOnlyHandler serves the MCP relay's listener: only /s/<key>/mcp/... paths
// reach gateHandler. The forge token endpoint and the git paths are not
// reachable here, so the relay's sandbox rule never leads to the forge
// credential (#468).
func mcpOnlyHandler(w http.ResponseWriter, r *http.Request) {
	// doctor probes the relay's port with /healthz: the same greeting as the
	// gate proves the port is zero-cp's (doctor.go relayProblem).
	if r.URL.Path == "/healthz" {
		fmt.Fprintln(w, serveGreeting)
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/s/")
	_, rest, _ = strings.Cut(rest, "/")
	if !ok || !strings.HasPrefix(rest, mcpPrefix) {
		http.NotFound(w, r)
		return
	}
	gateHandler(w, r)
}

// llmOnlyHandler serves the model relay's listener: only /s/<key>/llm/... paths
// reach gateHandler (ADR 0105). Nothing else is reachable on this port.
func llmOnlyHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		fmt.Fprintln(w, serveGreeting)
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/s/")
	_, rest, _ = strings.Cut(rest, "/")
	if !ok || !strings.HasPrefix(rest, llmPrefix) {
		http.NotFound(w, r)
		return
	}
	gateHandler(w, r)
}

// startAPI serves the API on the socket in the background. A socket that
// cannot be made is logged and no API runs; the gate does not depend on it.
func startAPI() bool {
	sock, err := SocketPath()
	if err != nil {
		log.Printf("zero-cp: no API: %v", err)
		return false
	}
	l, err := listenSock(sock)
	if err != nil {
		log.Printf("zero-cp: no API: %v", err)
		return false
	}
	log.Printf("zero-cp: API on %s", sock)
	go func() {
		if err := apiServer(l); err != nil {
			log.Printf("zero-cp: API stopped, the gate still runs: %v", err)
		}
	}()
	return true
}

func readState(dir, name string) string {
	if dir == "" {
		return ""
	}
	b, _ := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimSpace(string(b))
}

// upkeep renews the token of every live forge sandbox and revokes tokens no
// sandbox owns. A sandbox another zero command holds the lock on is skipped.
func upkeep() {
	ids, _ := filepath.Glob(filepath.Join(core.StateRoot(), "*", "forge.id"))
	used := map[string]core.ForgeHost{}
	// A sandbox whose token could not be revoked has no forge.id left; its
	// forge is still swept for orphans.
	marks, _ := filepath.Glob(filepath.Join(core.StateRoot(), "*", "forge"))
	for _, p := range marks {
		if f := forgeOf(filepath.Dir(p)); f != nil {
			used[f.Name()+"@"+f.Host()] = f
		}
	}
	for _, p := range ids {
		dir := filepath.Dir(p)
		s := &Sandbox{Name: filepath.Base(dir), State: dir}
		f := s.forge()
		if f == nil {
			continue
		}
		used[f.Name()+"@"+f.Host()] = f
		caps := strings.Fields(s.read("caps"))
		if len(caps) == 0 {
			log.Printf("upkeep %s: no recorded capabilities, run zero up once", s.Name)
			continue
		}
		l, err := s.acquireLock()
		if err != nil {
			continue
		}
		rt := openshell.For(s.read("gateway"))
		if !rt.Exists(s.Name) || rt.Stopped(s.Name) {
			l.release()
			continue
		}
		s.Host = rt.HostAlias(s.Name)
		old := s.read("forge.id")
		if err := s.renewForge(caps, false); err != nil {
			log.Printf("upkeep %s: renew: %v", s.Name, err)
		} else if id := s.read("forge.id"); id != old {
			log.Printf("upkeep %s: %s token renewed %s -> %s", s.Name, f.Name(), old, id)
		}
		l.release()
	}
	for _, f := range used {
		if err := revokeOrphans(f); err != nil {
			log.Printf("upkeep: %v", err)
		}
	}
}

// cpBinary finds zero-cp: next to this zero binary, else on PATH.
func cpBinary() (string, error) {
	if exe, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(exe), "zero-cp"); core.FileExists(p) {
			return p, nil
		}
	}
	p, err := exec.LookPath("zero-cp")
	if err != nil {
		return "", fmt.Errorf("zero-cp not found next to zero or on PATH: sudo zero install")
	}
	return p, nil
}

// ensureServe starts zero-cp if it is not answering, and replaces one that runs
// another build: through its systemd user unit when installed, else detached.
// A running zero-cp of another build is not used: a different build can speak
// another API, and its answers are not this zero's.
func ensureServe() error {
	if gateUp() {
		v, err := serveVersion()
		if err == nil && v == Version() {
			return nil
		}
		if !serveUnitInstalled() {
			return fmt.Errorf("zero-cp runs build %q, this zero is %q: stop it (pkill -x zero-cp), then run zero up again", v, Version())
		}
		if err := restartServe(); err != nil {
			return err
		}
	} else if err := startServe(); err != nil {
		return err
	}
	// systemctl start returns before zero-cp has bound its gate and socket
	// (after a restart the old process may still hold the port): poll for
	// readiness, up to 15 s, instead of failing at the first look (#402)
	for i := 0; i < 150; i++ {
		if gateUp() {
			if v, err := serveVersion(); err == nil && v == Version() {
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("zero-cp not answering as build %q on 127.0.0.1:%d after 15s (see %s)", Version(), gatePort, serveOut())
}

// serveVersion is the build the running zero-cp reports on /v1/health.
var serveVersion = func() (string, error) {
	var h Health
	if _, err := apiDo("GET", "/v1/health", nil, &h); err != nil {
		return "", err
	}
	return h.ZeroVersion, nil
}

// serveUnitInstalled reports whether the systemd user unit of zero-cp exists.
var serveUnitInstalled = func() bool {
	_, err := core.Sh("systemctl", "--user", "cat", serveUnit)
	return err == nil
}

// restartServe restarts the systemd user unit of zero-cp.
var restartServe = func() error {
	_, err := core.Sh("systemctl", "--user", "restart", serveUnit)
	return err
}

func serveOut() string {
	if serveUnitInstalled() {
		return "journalctl --user -u " + serveUnit
	}
	return filepath.Join(core.StateRoot(), "zero-cp.out")
}

// startServe starts zero-cp: through its unit when installed, else detached.
var startServe = func() error {
	if err := os.MkdirAll(core.StateRoot(), 0o700); err != nil {
		return err
	}
	if serveUnitInstalled() {
		_, err := core.Sh("systemctl", "--user", "start", serveUnit)
		return err
	}
	exe, err := cpBinary()
	if err != nil {
		return err
	}
	logf, err := os.OpenFile(filepath.Join(core.StateRoot(), "zero-cp.out"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer logf.Close()
	cmd := exec.Command(exe)
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start zero-cp: %w", err)
	}
	go cmd.Wait()
	return nil
}
