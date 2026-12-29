// check decides one push the way the push gate does (ADR 0085): it reads the
// ref updates of a push (old new ref, one per line) and the host ownership
// record, and prints allow or the refusal. Used by run.sh.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/Breee/z3r0/internal/gate"
)

func main() {
	ws := os.Args[1]
	rec := map[string]string{}
	if b, err := os.ReadFile(os.Args[2]); err == nil {
		if err := json.Unmarshal(b, &rec); err != nil {
			fmt.Println("bad record:", err)
			os.Exit(2)
		}
	}
	var ups []gate.Update
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 3 {
			ups = append(ups, gate.Update{Old: f[0], New: f[1], Ref: f[2]})
		}
	}
	err := gate.CheckRefs(ups, ws, func(ref string) string { return rec[ref] })
	if err != nil {
		fmt.Println("refused:", err)
		os.Exit(1)
	}
	fmt.Println("allowed")
}
