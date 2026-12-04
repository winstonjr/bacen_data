TEMPL ?= $(shell command -v templ 2>/dev/null || echo $(HOME)/go/bin/templ)
BIN := tmp/web_app

.PHONY: generate build run test vet clean

generate:
	$(TEMPL) generate

build: generate
	go build -o $(BIN) ./cmd/web

run: build
	./$(BIN)

test: generate
	go test ./...

vet: generate
	go vet ./...

clean:
	rm -rf tmp
