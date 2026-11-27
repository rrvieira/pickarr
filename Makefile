# Common tasks. Run `make` for the list.
#
#   make run                                          # run pickarr as configured in .env
#   make push IMAGE=rrvieir4/pickarr VERSION=2.0      # publish :2.0 and :latest

# Repository to tag the image as, without the tag.
IMAGE    ?= pickarr
VERSION  ?= latest
# A comma-separated list builds a multi-arch image, which only works with push.
PLATFORM ?= linux/amd64

# The configuration of run and dev: see .env.example.
-include .env
export

TAGS := -t $(IMAGE):$(VERSION)
ifneq ($(VERSION),latest)
TAGS += -t $(IMAGE):latest
endif
BUILD_IMAGE := docker buildx build --platform $(PLATFORM) $(TAGS)

GO_SRC  := cmd internal web/embed.go
WEB_SRC := $(shell find web/src web/public -type f) $(wildcard web/*.json web/*.ts web/index.html)

.PHONY: help run dev build test lint check fmt image push clean

help: ## Show this list
	@awk -F ':.*## ' '/^[a-z]+:.*## / {printf "  make %-6s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

run: build ## Build and run pickarr, configured by .env, at http://localhost:7877
	./pickarr

dev: build ## Run pickarr with a live-reloading UI at http://localhost:5173
	@trap 'kill 0' EXIT; \
	./pickarr & \
	cd web && npm run dev

build: web/dist/index.html ## Build the pickarr binary
	go build -o pickarr ./cmd/pickarr

test: web/dist/index.html ## Run the Go tests
	go test ./...

lint: web/dist/index.html ## Run go vet, gofmt, golangci-lint and the UI type check and lint
	go vet ./...
	@test -z "$$(gofmt -l $(GO_SRC))" || { gofmt -l $(GO_SRC); echo "Not formatted, run make fmt" >&2; exit 1; }
	golangci-lint run
	cd web && npx tsc -b && npm run lint

check: test lint ## Run the tests and lint, e.g. before pushing

fmt: ## Format the Go code
	gofmt -w $(GO_SRC)

image: ## Build the Docker image into the local Docker
	$(BUILD_IMAGE) --load .

push: ## Build the Docker image and push it (needs IMAGE=<user>/pickarr)
	$(BUILD_IMAGE) --push .

clean: ## Remove the binary and the built UI
	rm -rf pickarr web/dist

web/node_modules: web/package-lock.json
	cd web && npm ci
	@touch $@

web/dist/index.html: $(WEB_SRC) | web/node_modules
	cd web && npm run build
