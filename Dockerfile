# syntax=docker/dockerfile:1

# The build stages run on the build machine's own architecture and Go
# cross-compiles for the target, so building for another one stays fast.

FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/pickarr ./cmd/pickarr \
    && mkdir /out/data

FROM gcr.io/distroless/static-debian13:nonroot

COPY --from=build /out/pickarr /pickarr
# Owned by the image user, so that a named volume mounted there is writable.
COPY --from=build --chown=nonroot:nonroot /out/data /data

ENV DATABASE_PATH=/data/pickarr.db
VOLUME /data
EXPOSE 7877

# The image has no shell or curl: the binary checks its own health.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/pickarr", "-healthcheck"]
ENTRYPOINT ["/pickarr"]
