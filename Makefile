.PHONY: build test vet bench corpus fuzz release-check

CORPUS_DIR ?= .corpus/godot-demo-projects
CORPUS_REF ?= 281a99f02178db944bcddef39aa694e3bfbe354a

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X github.com/mobiuscode-com/tscnlint/internal/cli.Version=$(shell git describe --tags --always --dirty 2>/dev/null || echo dev)" -o bin/tscnlint ./cmd/tscnlint

vet:
	go vet ./...

test: vet
	go test ./...

fuzz:
	go test -run xxx -fuzz FuzzParse -fuzztime 30s ./internal/parser

bench:
	go test -run xxx -bench BenchmarkLintProject -benchtime 3x ./internal/cli

# Fetch godot-demo-projects at a pinned commit (not committed) and lint all of it.
corpus:
	@if [ ! -d $(CORPUS_DIR)/.git ]; then \
		mkdir -p $(CORPUS_DIR) && git -C $(CORPUS_DIR) init -q && \
		git -C $(CORPUS_DIR) remote add origin https://github.com/godotengine/godot-demo-projects.git; \
	fi
	git -C $(CORPUS_DIR) fetch -q --depth 1 origin $(CORPUS_REF)
	git -C $(CORPUS_DIR) checkout -q FETCH_HEAD
	TSCNLINT_CORPUS=$(abspath $(CORPUS_DIR)) go test -count=1 -run TestDemoProjectsCorpus -v ./internal/cli
