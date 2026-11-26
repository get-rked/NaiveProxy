module github.com/get-rked/NaiveProxy

go 1.26.11

require (
	github.com/caddyserver/forwardproxy v0.0.0
 github.com/mattn/go-sqlite3 v1.14.24
 golang.org/x/crypto v0.31.0
 golang.org/x/term v0.27.0
)

replace github.com/caddyserver/forwardproxy => ./third_party/forwardproxy
