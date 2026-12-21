// Package accounts validates proxy credentials and reads the managed TSV in export order.
package accounts

import (
	"bufio"
	"errors"
	"os"
	"regexp"
	"strings"
)

const MaxUsers = 500

var Username = regexp.MustCompile("^[A-Za-z0-9._-]{1,64}$")
var Password = regexp.MustCompile("^[A-Za-z0-9._~!$()*+,=@%/-]{12,128}$")

func Read(path string) ([][]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	users := [][]string{}
	seen := map[string]bool{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if scanner.Text() == "" {
			continue
		}
		name, pw, ok := strings.Cut(scanner.Text(), "\t")
		if !ok || !Username.MatchString(name) || !Password.MatchString(pw) || seen[name] || len(users) >= MaxUsers {
			return nil, errors.New("invalid or duplicate proxy account, or account limit exceeded")
		}
		seen[name] = true
		users = append(users, []string{name, pw})
	}
	return users, scanner.Err()
}
