.PHONY: deps test build vet fmt-check frontend-check check

deps:
	go mod tidy

test: deps
	go test ./...

build: deps
	go build -trimpath -o bin/npmgr ./cmd/npmgr

vet: deps
	go vet ./...

fmt-check:
	@test -z "$$(gofmt -l $$(find . -name '*.go' -not -path './vendor/*'))"

frontend-check:
	cd frontend && npm install --no-audit --no-fund --no-progress --package-lock=false && npm run typecheck && npm run build

check: fmt-check deps vet test build
