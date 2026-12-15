# ogpeek developer tasks. Run `make help` for a list.

GO       ?= go
BIN      := bin/ogpeek
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -s -w -X main.version=$(VERSION)
DEMO     ?= 127.0.0.1:8098

.PHONY: all build test race vet fmt lint cover golden fixtures demo clean help

all: vet test build ## vet, test and build

build: ## build bin/ogpeek
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/ogpeek

test: ## run tests
	$(GO) test ./...

race: ## run tests with the race detector
	$(GO) test -race ./...

vet: ## go vet
	$(GO) vet ./...

fmt: ## gofmt everything
	gofmt -s -w .

lint: vet ## vet plus a gofmt check
	@test -z "$$(gofmt -s -l .)" || (echo "gofmt needed:"; gofmt -s -l .; exit 1)

cover: ## test coverage summary
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | tail -1

golden: ## rewrite golden files after an intentional output change
	$(GO) test ./internal/report -update

fixtures: ## redraw the fixture images in testdata/site
	$(GO) run ./testdata/site/gen.go

demo: build ## serve the fixture site on 127.0.0.1 and write report.html from it
	@$(GO) run ./testdata/demo/serve.go -addr $(DEMO) -report report.html & \
	pid=$$!; sleep 2; \
	./$(BIN) --html report.html http://$(DEMO)/ http://$(DEMO)/blog/broken/; \
	echo "open http://$(DEMO)/report.html  (Ctrl-C to stop)"; wait $$pid

clean: ## remove build output
	$(GO) clean
	rm -rf bin dist coverage.out report.html

help: ## list targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'
