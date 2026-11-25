.PHONY: test build vet fmt-check frontend-check check
test:
	go test ./...
build:
	go build -trimpath -o bin/npmgr ./cmd/npmgr
vet:
	go vet ./...
fmt-check:
	@test -z "$$(gofmt -l $$(find . -name '*.go' -not -path './vendor/*'))"
frontend-check:
	cd frontend && npm ci && npm run typecheck && npm run build
check: fmt-check vet test build
