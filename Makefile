.PHONY: all frontend embed test build clean run css-audit dev verify verify-browser promote

BINARY := zenit-ops
FRONTEND_DIR := frontend
EMBED_DIST := internal/webui/dist

all: build

frontend:
	cd $(FRONTEND_DIR) && npm ci && npm run build

embed: frontend
	rm -rf $(EMBED_DIST)
	mkdir -p $(EMBED_DIST)
	@if [ -d "$(FRONTEND_DIR)/dist/zenit-ops/browser" ]; then \
		cp -R $(FRONTEND_DIR)/dist/zenit-ops/browser/. $(EMBED_DIST)/; \
	else \
		cp -R $(FRONTEND_DIR)/dist/zenit-ops/. $(EMBED_DIST)/; \
	fi
	touch $(EMBED_DIST)/.gitkeep

test:
	go test -race ./...

build: embed test
	go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/zenit-ops

run: build
	./$(BINARY) --port 3333

css-audit:
	./scripts/self-verify.sh --css-only

dev:
	./scripts/self-dev.sh

verify:
	./scripts/self-verify.sh

verify-browser:
	./scripts/self-verify.sh --browser

promote:
	./scripts/self-promote.sh

clean:
	rm -f $(BINARY) $(BINARY).exe
	rm -rf $(EMBED_DIST)/*
	touch $(EMBED_DIST)/.gitkeep
	rm -rf $(FRONTEND_DIR)/dist
