VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)-$(shell date +%Y%m%d)
LDFLAGS := -s -w -X main.version=$(VERSION)

# Keep Go caches inside the project; see .envrc.
export GOPATH := $(CURDIR)/.go
export GOMODCACHE := $(CURDIR)/.go/mod
export GOCACHE := $(CURDIR)/.go/cache
export GOTOOLCHAIN := local

.PHONY: test run build-pi bundle samples clean

test:
	go vet ./...
	go test ./...

run:
	go run ./cmd/gigprompt -addr :8080 -data data

build-pi:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/gigprompt-linux-arm64 ./cmd/gigprompt

# Folder to copy onto the boot partition of a fresh Raspberry Pi OS card.
bundle: build-pi
	rm -rf bin/gigprompt-setup
	mkdir -p bin/gigprompt-setup
	cp bin/gigprompt-linux-arm64 bin/gigprompt-setup/gigprompt
	cp deploy/* REPAIR.md bin/gigprompt-setup/
	echo '$(VERSION)' > bin/gigprompt-setup/VERSION
	@echo "bin/gigprompt-setup is ready — edit setup.conf in it, then copy the folder to the card's boot partition."

# Made-up lyric PDFs for trying out the app (committed; regenerate after
# changing tools/samplepdfs).
samples:
	go run ./tools/samplepdfs testdata/sample-pdfs

clean:
	rm -rf bin
