# Common tasks. Run `make` for the list.
#
#   make run                                          # run pickarr as configured in .env
#   make push IMAGE=rrvieir4/pickarr VERSION=2.0      # publish :2.0 and :latest
#   make push deploy                                  # publish, then update the server (IMAGE, NAS and NAS_DIR in .env)

# Repository to tag the image as, without the tag.
IMAGE    ?= pickarr
VERSION  ?= latest
# linux/amd64 for an Intel/AMD NAS, linux/arm64 for ARM. A comma-separated
# list builds a multi-arch image, which only works with push.
PLATFORM ?= linux/amd64
# SSH host of the server and the path of the Compose project that runs pickarr
# there, whose deploy.sh pulls the image of the services it is given and
# recreates their containers.
NAS      ?=
NAS_DIR  ?=

# The configuration of run and dev, and possibly IMAGE, NAS and NAS_DIR: see
# .env.example.
-include .env
export

ifneq ($(filter push,$(MAKECMDGOALS)),)
ifeq ($(findstring /,$(IMAGE)),)
$(error Set IMAGE to your Docker Hub repository, e.g. make push IMAGE=myuser/pickarr)
endif
endif
ifneq ($(filter deploy,$(MAKECMDGOALS)),)
ifeq ($(and $(NAS),$(NAS_DIR)),)
$(error Set NAS and NAS_DIR to the SSH host and the Compose project path, e.g. in .env)
endif
endif

TAGS := -t $(IMAGE):$(VERSION)
ifneq ($(VERSION),latest)
TAGS += -t $(IMAGE):latest
endif
BUILD_IMAGE := docker buildx build --platform $(PLATFORM) $(TAGS)

GO_SRC  := cmd internal web/embed.go
WEB_SRC := $(shell find web/src web/public -type f) $(wildcard web/*.json web/*.ts web/index.html)

.PHONY: help run dev build test lint check fmt image push deploy clean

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

deploy: ## Update the container on the server to the last pushed image (needs NAS and NAS_DIR)
	ssh -t $(NAS) $(NAS_DIR)/deploy.sh pickarr

clean: ## Remove the binary and the built UI
	rm -rf pickarr web/dist

web/node_modules: web/package-lock.json
	cd web && npm ci
	@touch $@

web/dist/index.html: $(WEB_SRC) | web/node_modules
	cd web && npm run build
