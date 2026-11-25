.PHONY: test build vet fmt-check frontend-check plugin-check check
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
plugin-check:
	cd third_party/forwardproxy && go mod tidy && go test ./...
check: fmt-check vet test build plugin-check
