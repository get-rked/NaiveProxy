package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// The CLI rotates a private staging copy. The installer publishes it only
// after validating the corresponding Caddyfile.
func consoleBasePath(path string, rotate bool) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		return "", errors.New("unsafe auth file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var record authFile
	if json.Unmarshal(data, &record) != nil || !basePathPattern.MatchString(record.BasePath) {
		return "", errors.New("invalid panel base path")
	}
	if !rotate {
		return record.BasePath, nil
	}
	next, err := randomToken(24)
	if err != nil {
		return "", err
	}
	if err = updatePanelBasePath(path, next); err != nil {
		return "", err
	}
	return next, nil
}

func consoleCredentials(in io.Reader, generated bool) (string, error) {
	var c initialCredentials
	data, err := io.ReadAll(io.LimitReader(in, 65537))
	if err != nil || len(data) > 65536 || json.Unmarshal(data, &c) != nil || c.Username == "" || generated && c.Password == "" {
		return "", errors.New("invalid administrator credentials")
	}
	if generated {
		// An automatically generated password is a URL-safe token. Reject control
		// sequences before displaying the one-time output on the terminal.
		if !basePathPattern.MatchString(c.Password) || !panelUsernamePattern.MatchString(c.Username) {
			return "", errors.New("invalid generated credentials")
		}
		return fmt.Sprintf("Логин: %s\nПароль: %s", c.Username, c.Password), nil
	}
	password := "не сохранён для восстановления. Смените его в панели или сгенерируйте новые данные."
	if c.Password != "" {
		password = fmt.Sprintf("%q", c.Password)
	}
	return fmt.Sprintf("Логин: %q\nПароль: %s", c.Username, password), nil
}
