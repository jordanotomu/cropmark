# cropmark developer tasks. Run `make help` for a list.

GO       ?= go
BIN      := bin/cropmark
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -s -w -X main.version=$(VERSION)
DEMO     ?= 127.0.0.1:8098

.PHONY: all build test race vet fmt lint cover golden fixtures demo serve e2e shots kit card clean help

all: vet test build ## vet, test and build

build: ## build bin/cropmark
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/cropmark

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

serve: build ## run the web page on 127.0.0.1:8097, local sites allowed
	./$(BIN) serve --allow-private

e2e: ## browser tests (Node, and an installed Chrome)
	cd e2e && npm ci --no-fund --no-audit && npx playwright test

shots: build ## capture every state of the page into e2e/shots
	$(GO) build -o bin/demo testdata/demo/serve.go
	@bin/demo & a=$$!; ./$(BIN) serve --allow-private & b=$$!; ./$(BIN) serve --addr 127.0.0.1:8096 & c=$$!; \
	trap 'kill $$a $$b $$c 2>/dev/null' EXIT; sleep 1; cd e2e && node shots.mjs shots

kit: ## write kit.html, every component in every state
	$(GO) run ./testdata/demo/kit.go

CHROME ?= /Applications/Google Chrome.app/Contents/MacOS/Google Chrome
card: ## redraw the site's own icon and preview picture
	$(GO) run ./internal/page/assets/gen.go
	"$(CHROME)" --headless=new --hide-scrollbars --allow-file-access-from-files --window-size=1200,630 \
	  --screenshot=internal/page/assets/card.png "file://$(CURDIR)/testdata/demo/card.html"

clean: ## remove build output
	$(GO) clean
	rm -rf bin dist coverage.out report.html kit.html e2e/shots e2e/test-results

help: ## list targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'
