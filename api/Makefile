TAGS := fts5

.PHONY: tidy build test clean

tidy:
	go mod tidy

build:
	CGO_ENABLED=1 go build -tags "$(TAGS)" -ldflags="-s -w" -o bin/imeji ./cmd/imeji

test:
	CGO_ENABLED=1 go test -tags "$(TAGS)" -v ./...

clean:
	rm -rf bin/
