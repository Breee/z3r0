package zero

import (
	"encoding/json"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"
)

// Format prints v for -o: "json" or "yaml" as the API's own shape. The table
// and the plain lines stay the default (no -o).
func Format(out io.Writer, format string, v any) error {
	switch format {
	case "json":
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(b))
		return err
	case "yaml":
		b, err := yaml.Marshal(v)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, string(b))
		return err
	}
	return fmt.Errorf("unknown output %q; use json or yaml", format)
}
