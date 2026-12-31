package zero

import (
	"bytes"
	"fmt"
	"os/exec"
	"testing"
	"time"
)

// probeRT is a runtime with a live sandbox; it records egress only.
type probeRT struct{ egressRecorder }

func (probeRT) Exists(string) bool  { return true }
func (probeRT) Stopped(string) bool { return false }

// Code (VS Code) under LiteLLM with models: [] must open no Copilot egress.
func TestCodeWithLiteLLMNoModelsOpensNoCopilotEgress(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir(), LiteLLM: "https://llm.example.com", Host: "zero-a"}
	rec := &probeRT{}
	s.runtime = rec
	cmd := exec.Command("sh", "-c", "sleep 60", fmt.Sprintf("127.0.0.1:55555:127.0.0.1:%d", servePort))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	time.Sleep(100 * time.Millisecond)
	s.write("fwd.pid", fmt.Sprint(cmd.Process.Pid), 0o600)
	s.write("ssh.conf", "Host zero-a\n", 0o600)
	var out bytes.Buffer
	_ = s.Code(&out)
	if len(rec.allowed) != 0 {
		t.Fatalf("Code under LiteLLM with models: [] applied egress %v; want none", rec.allowed)
	}
}
