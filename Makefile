# UnionStudioEngine —— 本机模型运行时
# 面向 POSIX 环境；Windows 请使用 scripts/build.ps1。

APP     := unionstudio-engine
CMD     := ./cmd/unionstudio-engine
VERSION := $(shell cat VERSION)
COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILTAT := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
OUT     := bin/$(APP)

LDFLAGS := -s -w \
	-X main.version=$(VERSION) \
	-X main.commit=$(COMMIT) \
	-X main.builtAt=$(BUILTAT)

.PHONY: all build test vet fmt fmt-check run clean

all: build

build:
	@mkdir -p bin
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT) $(CMD)

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

fmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "$$out"; exit 1; fi

run:
	go run $(CMD)

clean:
	rm -rf bin dist
