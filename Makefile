GO      ?= go
BIN     := bin/socialdl-api

.PHONY: build run test vet fmt clean pot vnc-start vnc-stop

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o $(BIN) .

run: build
	./$(BIN)

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w .

clean:
	rm -rf bin

# Clone + build the YouTube PO token provider into third_party/.
pot:
	./scripts/setup-pot.sh

# On-demand browser desktop for (re)signing into Google.
vnc-start:
	./scripts/vnc-login.sh start

vnc-stop:
	./scripts/vnc-login.sh stop
