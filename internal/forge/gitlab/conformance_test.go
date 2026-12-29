package gitlab

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/conformance"
)

// stubGlab answers the few glab API calls the token lifecycle makes. Tokens
// are files in $STUB_DIR: tok-<id> holds "name user_id active". Signed in as
// user 1.
const stubGlab = `#!/bin/sh
D="$STUB_DIR"
[ "$1" = auth ] && exit 0
[ "$1" = api ] || exit 1
shift
method=GET; path=""; body=""
while [ $# -gt 0 ]; do
  case "$1" in
  -X) method=$2; shift ;;
  -H|--hostname|--input) shift ;;
  -*) ;;
  *) path=$1 ;;
  esac
  shift
done
case "$method $path" in
"GET /user") echo '{"id":1,"is_admin":false}' ;;
"GET projects/"*) echo '{"id":7}' ;;
"POST /user/personal_access_tokens")
  n=$(cat "$D/next" 2>/dev/null || echo 1)
  echo $((n+1)) > "$D/next"
  name=$(sed -n 's/.*"name":"\([^"]*\)".*/\1/p')
  echo "$name 1 1" > "$D/tok-$n"
  echo "{\"ID\":$n,\"Token\":\"glpat-$n\"}" ;;
"GET /personal_access_tokens/"*)
  id=${path##*/}
  [ -f "$D/tok-$id" ] || { echo "HTTP 404" >&2; exit 1; }
  set -- $(cat "$D/tok-$id")
  act=false; [ "$3" = 1 ] && act=true
  echo "{\"id\":$id,\"user_id\":$2,\"name\":\"$1\",\"active\":$act}" ;;
"DELETE /personal_access_tokens/"*)
  id=${path##*/}
  set -- $(cat "$D/tok-$id")
  echo "$1 $2 0" > "$D/tok-$id" ;;
"GET /personal_access_tokens"*)
  sep=""; printf '['
  for f in "$D"/tok-*; do
    [ -e "$f" ] || continue
    set -- $(cat "$f")
    [ "$3" = 1 ] || continue
    id=${f##*/tok-}
    printf '%s{"id":%s,"user_id":%s,"name":"%s","expires_at":"2099-01-01"}' "$sep" "$id" "$2" "$1"
    sep=","
  done
  echo ']' ;;
*) echo "unexpected: $method $path" >&2; exit 1 ;;
esac
`

func TestConformance(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "glab")
	if err := os.WriteFile(bin, []byte(stubGlab), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUB_DIR", dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	var f core.ForgeHost = Forge{HostName: "gitlab.test"}
	conformance.Run(t, f)
}
