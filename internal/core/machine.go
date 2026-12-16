package core

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// machineIDFile is in the login user's state; tests point it elsewhere.
var machineIDFile = func() string { return filepath.Join(StateRoot(), "machine-id") }

var machineIDRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

// MachineID is a random id made once for this machine and user. It goes into
// the name of every token zero mints, so tokens of another machine with the
// same hostname are never taken for this machine's (ADR 0075).
func MachineID() (string, error) {
	f := machineIDFile()
	if b, err := os.ReadFile(f); err == nil {
		return checkMachineID(f, b)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return "", err
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b)
	// Written whole under another name, then linked in place: a link is
	// atomic and fails if the file exists, so a reader never sees a part
	// and a second zero making one at the same time keeps the first.
	tmp, err := os.CreateTemp(filepath.Dir(f), ".machine-id-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(id + "\n"); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Link(tmp.Name(), f); errors.Is(err, fs.ErrExist) {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		return checkMachineID(f, b)
	} else if err != nil {
		return "", err
	}
	return id, nil
}

func checkMachineID(f string, b []byte) (string, error) {
	id := strings.TrimSpace(string(b))
	if !machineIDRe.MatchString(id) {
		return "", fmt.Errorf("%s does not hold a machine id; remove it, zero makes a new one (tokens minted with the old one then expire on their own)", f)
	}
	return id, nil
}
