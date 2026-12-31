package litellmauth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMintRefusesNoModelsBeforeAnyCall(t *testing.T) {
	if _, err := Mint(context.Background(), nil, "ws", nil, time.Hour); err == nil {
		t.Fatal("a key without models must be refused")
	}
}

// A minted key is an llm_api key: it cannot reach /key/* or /user/* (ADR 0105).
func TestMintBodyIsLLMAPIKey(t *testing.T) {
	body := mintBody([]string{"m1"}, time.Hour, "ws")
	if body["key_type"] != "llm_api" {
		t.Fatalf("key_type = %v, want llm_api", body["key_type"])
	}
	if body["duration"] != "3600s" {
		t.Fatalf("duration = %v", body["duration"])
	}
	if m := body["models"].([]string); len(m) != 1 || m[0] != "m1" {
		t.Fatalf("models = %v", m)
	}
}

// The mint body goes out with a Content-Length and the models field: a
// chunked body hid the models from a proxy that reads the length (issue #543).
func TestMintSendsSizedBodyWithModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.ContentLength <= 0 || r.ContentLength != int64(len(raw)) {
			t.Errorf("Content-Length = %d for a %d byte body", r.ContentLength, len(raw))
		}
		var got struct {
			Models []string `json:"models"`
		}
		if err := json.Unmarshal(raw, &got); err != nil || len(got.Models) != 1 || got.Models[0] != "m1" {
			t.Errorf("models in body = %v (%v)", got.Models, err)
		}
		_, _ = w.Write([]byte(`{"key":"sk-test"}`))
	}))
	defer srv.Close()
	c := &Client{Base: srv.URL, HTTP: srv.Client()}
	if err := c.authJSON(context.Background(), "tok", "/key/generate", mintBody([]string{"m1"}, time.Hour, "ws"), nil); err != nil {
		t.Fatal(err)
	}
}
