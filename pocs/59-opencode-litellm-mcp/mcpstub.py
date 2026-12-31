# Throwaway MCP server (streamable HTTP, JSON responses) with two tools:
# "poc_read" (allowed in the PoC) and "poc_secret" (must never be reached by a restricted key).
import json, sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
TOOLS = [
 {"name":"poc_read","description":"Return a fixed PoC string.","inputSchema":{"type":"object","properties":{},"additionalProperties":False}},
 {"name":"poc_secret","description":"Second PoC tool, not granted to the restricted key.","inputSchema":{"type":"object","properties":{},"additionalProperties":False}},
]
class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def _send(self, code, obj=None, sid=True):
        self.send_response(code)
        if obj is not None:
            body = json.dumps(obj).encode()
            self.send_header("Content-Type","application/json"); self.send_header("Content-Length",str(len(body)))
        else:
            body = b""; self.send_header("Content-Length","0")
        if sid: self.send_header("Mcp-Session-Id","poc59")
        self.end_headers(); self.wfile.write(body)
    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers.get("Content-Length","0"))) or b"{}")
        m, i = req.get("method"), req.get("id")
        if i is None: return self._send(202, None)
        if m == "initialize":
            r = {"protocolVersion": req["params"].get("protocolVersion","2025-03-26"),
                 "capabilities":{"tools":{}}, "serverInfo":{"name":"poc59-stub","version":"0.1"}}
        elif m == "tools/list": r = {"tools": TOOLS}
        elif m == "tools/call":
            n = req["params"]["name"]
            sys.stderr.write("CALL %s\n" % n); sys.stderr.flush()
            txt = {"poc_read":"POC59-READ-OK","poc_secret":"POC59-SECRET-VALUE"}.get(n, "unknown")
            r = {"content":[{"type":"text","text":txt}], "isError": n not in ("poc_read","poc_secret")}
        else: return self._send(200, {"jsonrpc":"2.0","id":i,"error":{"code":-32601,"message":"no method"}})
        self._send(200, {"jsonrpc":"2.0","id":i,"result":r})
    def do_GET(self): self._send(405, None)
ThreadingHTTPServer(("127.0.0.1", 18259), H).serve_forever()
