// gen writes zero's model proxy config for one endpoint with zero's own code
// (litellm.EndpointIDs + litellm.Config). Usage: gen BASE_URL (key in UP_KEY).
package main

import (
	"fmt"
	"os"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/model/litellm"
)

func main() {
	e := core.Endpoint{Name: "mine", BaseURL: os.Args[1], AllowHTTP: true}
	ids, err := litellm.EndpointIDs(e, os.Getenv("UP_KEY"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(litellm.Config(nil, nil, litellm.EndpointModels{Endpoint: e, IDs: ids}))
}
