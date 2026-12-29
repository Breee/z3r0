package zero

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
)

// CLIAPI runs one of the operations the API serves for the workspace name and
// prints the answer. The CLI asks any question itself before this call: a
// refused up returns the approval record and the CLI asks (ADR 0096).
func CLIAPI(out io.Writer, op, name string, args []string) error {
	var body any
	switch op {
	case "up":
		body = map[string]any{}
	case "rm":
		body = map[string]any{"confirm": slices.Contains(args, "-y")}
	}
	text, err := apiCall(apiMethod(op), op, name, body)
	var need *NeedsApproval
	if errors.As(err, &need) {
		return need
	}
	if err != nil {
		return err
	}
	io.WriteString(out, text)
	return nil
}

// apiMethod is the HTTP method of an operation (ADR 0096, openapi.yaml).
func apiMethod(op string) string {
	switch op {
	case "up", "down", "rm":
		return "POST"
	}
	return "GET"
}

// Yes asks the user at the terminal about an approval record and reads the
// answer; only y or yes is a yes. Without a terminal the answer is No.
func Yes(in io.Reader, out io.Writer, a *Approval) bool {
	if !core.IsTerminal(os.Stdin) {
		return false
	}
	fmt.Fprintf(out, "policy widens for %s:\n", a.Sandbox)
	for _, l := range a.Widens {
		fmt.Fprintln(out, "  + "+l)
	}
	fmt.Fprint(out, "approve? [y/N] ")
	ans, _ := bufio.NewReader(in).ReadString('\n')
	t := strings.ToLower(strings.TrimSpace(ans))
	return t == "y" || t == "yes"
}

// CLIApproved sends the approval id back for op.
func CLIApproved(out io.Writer, op, name, id string) error {
	text, err := apiCall("POST", op, name, map[string]any{"approval": id})
	if err != nil {
		return err
	}
	io.WriteString(out, text)
	return nil
}
