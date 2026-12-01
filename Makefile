.PHONY: all frontend embed test build clean run

BINARY := zenit-ops
FRONTEND_DIR := frontend
EMBED_DIST := internal/webui/dist

all: build

frontend:
	cd $(FRONTEND_DIR) && npm ci && npm run build

embed: frontend
	rm -rf $(EMBED_DIST)
	mkdir -p $(EMBED_DIST)
	cp -R $(FRONTEND_DIR)/dist/zenit-ops/. $(EMBED_DIST)/
	touch $(EMBED_DIST)/.gitkeep

test:
	go test -race ./...

build: embed test
	go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/zenit-ops

run: build
	./$(BINARY) --port 3333

clean:
	rm -f $(BINARY) $(BINARY).exe
	rm -rf $(EMBED_DIST)/*
	touch $(EMBED_DIST)/.gitkeep
	rm -rf $(FRONTEND_DIR)/dist
