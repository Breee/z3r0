# PoC 39: a localhost web UI that edits the config file

Issue #165.

## Question

Can a small web UI on localhost change a YAML config file so that a page from another origin cannot change anything, comments and key order of the file survive, a setting that widens access is refused, and the write is atomic?

## Result (2026-11-29, Go 1.26.3)

Yes, with a stand-in server. It listens only on `127.0.0.1` on a port the kernel picks. `run.sh`: 41 PASS, `fails: 0`.

| Check | Result |
|---|---|
| Same origin with cookie, token and JSON returns 200 and changes `model` | yes |
| All four comment lines of the sample survive | yes |
| Top-level key order and the keys inside `app` stay in order | yes |
| Unified diff has only the changed line (two `+`/`-` lines) | yes, with one space before inline comments (see Findings) |
| A new `instructions` key is appended and the file still loads with `KnownFields(true)` | yes |
| `POST /api/current` changes `current` to an existing workspace | yes |
| 16 forged or disallowed requests are refused and leave the file byte-identical | yes |
| The one-time code works once; the second `/enter` returns 401 | yes |
| Security headers on a refusal and on a success | yes |
| No temp file left in the config directory; file mode is 0600 | yes |
| Two changes at the same time both end up in the file | yes |
| `go vet` clean, `gofmt -l` empty | yes |

## Findings

**Which check refused which forged case.** `http.NewCrossOriginProtection()` was enough for the two cases where curl sent a browser's cross-origin headers. It was not enough for the rest: it compares `Origin` with `Host` but does not know which `Host` values are allowed, and it knows nothing about sessions, tokens or which settings may be written.

| Case | Refused by | Status |
|---|---|---|
| `Origin: https://evil.example` | `http.CrossOriginProtection` (Origin host differs from Host) | 403 |
| `Sec-Fetch-Site: cross-site` | `http.CrossOriginProtection` (header value) | 403 |
| `Host: evil.example:PORT` | Host allowlist | 403 |
| `Host: 127.0.0.1.evil.example:PORT` | Host allowlist | 403 |
| No `X-Zero-Token` header | constant-time token comparison | 403 |
| Wrong `X-Zero-Token` | constant-time token comparison | 403 |
| No `sid` cookie | session check | 401 |
| GET on the changing route | method check | 405 |
| `Content-Type: application/x-www-form-urlencoded` | content type check | 415 |
| `Content-Type: text/plain` with a JSON body | content type check | 415 |
| Body with `directories` | strict key check (widening text) | 403 |
| Body with `provider_keys` | strict key check (widening text) | 403 |
| Body with `tools` | strict key check | 403 |
| Body with an unknown key (`bogus`) | `DisallowUnknownFields` path / strict key check | 403 |
| `model` not in the workspace's `models` | model validation | 403 |
| `current` naming no workspace | workspace existence check | 403 |
| Body over 64 KiB | `http.MaxBytesReader` | 413 |

- The checks run in this order: `CrossOriginProtection`, Host, method, content type, cookie, token, keys and body size, then value validation. Each case above has one clear refusal.
- A widening refusal says the setting widens what the agent can reach and must be changed in the file by hand. `DisallowUnknownFields` is also on the typed decode, so a second layer refuses keys the strict check missed.
- The write holds one exclusive `flock` over read, node edit, re-parse and write. The temp file is made in the same directory, synced, closed, chmod 0600, renamed, and the directory is synced. Two parallel writes both landed.

**What the YAML round trip really loses.** `run.sh` prints a probe before and after. The probe uses a blank line between keys, 4 and 8 space indentation, quoted scalars and flow lists with inner spaces. Observed result:

- Comment **text** survives: the top comment, the comment above a key and the line-end comments are all still there. Key order survives too.
- **Blank lines:** the blank line after the first comment survived, but blank lines between `current` and `workspaces` and between `workspaces` and `app` were dropped.
- **Quoting:** kept. `"github_copilot/*"` stayed double quoted, and the changed `model` was written back still single quoted. The scalar node's style is preserved.
- **Indentation:** lost. `SetIndent(2)` rewrote the 4-space and 8-space levels to 2 and 4 spaces.
- **Flow lists:** the flow style is kept, but inner spacing is normalized. `[ /srv/app, /srv/other ]` became `[/srv/app, /srv/other]` and `[ default ]` became `[default]`. A one-item list such as `[github_copilot/*]` did not change.
- **Line-end comment alignment:** lost. `current: app      # inline note` became `current: app # inline note`. yaml.v3 stores the comment text but not the column; its emitter always writes one space before `#`. This is why the sample in `run.sh` uses one space before its inline comments. With the three spaces in the example config, the diff would also show the `current` line changing, even though only `model` was edited.

The file is parsed again into a plain struct with `KnownFields(true)` after encoding. A write that would not load is refused before the temp file is made.

## Sources

- OWASP CSRF cheat sheet: https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html
- MDN, `Sec-Fetch-Site`: https://developer.mozilla.org/en-US/docs/Web/HTTP/Headers/Sec-Fetch-Site
- Go 1.25 release notes (adds `net/http.CrossOriginProtection`): https://go.dev/doc/go1.25
- `go.yaml.in/yaml/v3` `Node`: https://pkg.go.dev/go.yaml.in/yaml/v3#Node
- GitHub Security Lab, localhost dangers, CORS and DNS rebinding: https://github.blog/security/application-security/localhost-dangers-cors-and-dns-rebinding
- Local: `pocs/38-in-screen-start/README.md` and `run.sh` for the form of this PoC.

## Limits

- No browser was used. curl only sets the headers a browser would; a real browser also sends `Sec-Fetch-Site` on its own and may preflight.
- DNS rebinding is covered only by the exact Host allowlist. A host that resolves to 127.0.0.1 but is not in the list is refused; the test sends the Host header by hand.
- This is not zero's real UI, config parser or session store. It is a stand-in that answers the question for one YAML file.
- One process only. Sessions live in memory and are gone when the server stops. `flock` protects this process and any other process that takes the same lock; cross-process contention was not driven in `run.sh`.
- Constant-time token comparison is used in code, but its timing was not measured from outside.
- The sample uses one space before inline comments so the diff check measures the model edit only. The probe above shows what happens with other spacing.

## Run

    pocs/39-ui-edit/run.sh

Builds `poc39` in a temporary directory, starts it on a free loopback port, drives it with curl, then stops it by pid and removes the directory. The code and port are written to files in that directory, not to stdout. `fails: 0` means the result above was seen again.

To watch one edit by hand, start the server with `ZERO_DIR` and `ZERO_CONFIG` set, read the code and port from `$ZERO_DIR/code` and `$ZERO_DIR/addr`, then call `/enter?code=...` with curl and save the cookie jar.
