package litellmauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
)

// ProvidedFrom reads a token the user keeps in their own local file (0600
// only; never team config, the repo, argv or logs). The file path is the only
// thing zero is given; the token is read here and stored at once.
func ProvidedFrom(path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("token file %s is readable by others; chmod 600 it", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	t := strings.TrimSpace(string(b))
	if t == "" {
		return "", errors.New("token file is empty")
	}
	return t, nil
}

// CanMintKeys checks a provided token before zero stores it: the proxy must
// accept it for /key/generate. zero checks the user's role on the proxy
// (/user/info) and does not mint a key to find out. A token that cannot create
// keys is refused with what it needs; zero never gives it to a sandbox.
func CanMintKeys(ctx context.Context, c *Client, token string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/user/info", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	var u struct {
		UserInfo struct {
			UserRole string `json:"user_role"`
		} `json:"user_info"`
	}
	if err := c.do(req, &u); err != nil {
		return fmt.Errorf("the token is not accepted by %s (%w)", c.Base, err)
	}
	switch u.UserInfo.UserRole {
	case "proxy_admin", "internal_user":
		return nil
	}
	return fmt.Errorf("the token's role %q cannot create keys; it needs proxy_admin or internal_user on %s", u.UserInfo.UserRole, c.Base)
}
