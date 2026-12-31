#!/usr/bin/env python3
"""Stand-in provider endpoints for PoC 60. Records each request (path, auth
headers present, model) to LOG as JSON lines. Serves:
  :PORT_OAI  OpenAI-style:  GET /v1/models, POST /v1/chat/completions
  :PORT_ANT  Anthropic-style: GET /v1/models, POST /v1/messages
No real keys: the bearer/x-api-key values are fake and only their presence is logged."""
import json, os, sys, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

LOG = os.environ["POC_LOG"]
NAME = sys.argv[1]  # "oai" or "ant"

class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    @property
    def route(self): return self.path.split("?", 1)[0]
    def _rec(self, body=None):
        model = None
        if body:
            try: model = json.loads(body).get("model")
            except Exception: pass
        with open(LOG, "a") as f:
            f.write(json.dumps({"stand_in": NAME, "method": self.command, "path": self.route,
                "authorization": "Authorization" in self.headers,
                "x_api_key": "x-api-key" in self.headers,
                "anthropic_version": self.headers.get("anthropic-version"),
                "model": model}) + "\n")
    def _json(self, obj):
        b = json.dumps(obj).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)
    def _sse(self, chunks):
        out = b"".join(b"data: " + json.dumps(c).encode() + b"\n\n" for c in chunks) + b"data: [DONE]\n\n"
        self.send_response(200); self.send_header("Content-Type", "text/event-stream")
        self.send_header("Content-Length", str(len(out))); self.end_headers(); self.wfile.write(out)
    def _sse_named(self, events):
        out = b"".join(b"event: " + e.encode() + b"\ndata: " + json.dumps(d).encode() + b"\n\n" for e, d in events)
        self.send_response(200); self.send_header("Content-Type", "text/event-stream")
        self.send_header("Content-Length", str(len(out))); self.end_headers(); self.wfile.write(out)
    def do_GET(self):
        self._rec()
        if self.route.rstrip("/").endswith("/models"):
            self._json({"object": "list", "data": [{"id": f"{NAME}-model-1", "object": "model"}]})
        else:
            self.send_response(404); self.end_headers()
    def do_POST(self):
        n = int(self.headers.get("Content-Length", 0)); body = self.rfile.read(n).decode()
        self._rec(body)
        req = json.loads(body) if body else {}
        if NAME == "oai" and self.route == "/v1/chat/completions" and req.get("stream"):
            self._sse([
                {"id": "x", "object": "chat.completion.chunk", "model": req["model"], "choices": [{"index": 0, "delta": {"role": "assistant", "content": "ok"}, "finish_reason": None}]},
                {"id": "x", "object": "chat.completion.chunk", "model": req["model"], "choices": [{"index": 0, "delta": {}, "finish_reason": "stop"}]}])
        elif NAME == "oai" and self.route == "/v1/chat/completions":
            self._json({"id": "x", "object": "chat.completion", "model": json.loads(body)["model"],
                "choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant", "content": "ok"}}],
                "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
        elif NAME == "ant" and self.route == "/v1/messages" and req.get("stream"):
            m = req["model"]
            self._sse_named([
                ("message_start", {"type": "message_start", "message": {"id": "x", "type": "message", "role": "assistant", "model": m, "content": [], "stop_reason": None, "usage": {"input_tokens": 1, "output_tokens": 0}}}),
                ("content_block_start", {"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}}),
                ("content_block_delta", {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": "ok"}}),
                ("content_block_stop", {"type": "content_block_stop", "index": 0}),
                ("message_delta", {"type": "message_delta", "delta": {"stop_reason": "end_turn", "stop_sequence": None}, "usage": {"output_tokens": 1}}),
                ("message_stop", {"type": "message_stop"})])
        elif NAME == "ant" and self.route == "/v1/messages":
            self._json({"id": "x", "type": "message", "role": "assistant", "model": json.loads(body)["model"],
                "content": [{"type": "text", "text": "ok"}], "stop_reason": "end_turn",
                "usage": {"input_tokens": 1, "output_tokens": 1}})
        else:
            self.send_response(404); self.end_headers()

ThreadingHTTPServer(("127.0.0.1", int(sys.argv[2])), H).serve_forever()
