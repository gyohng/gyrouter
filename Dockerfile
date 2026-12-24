# The admin UI, built once and embedded in the binary.
FROM oven/bun:1 AS web
WORKDIR /src/web
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile --ignore-scripts
COPY web/ ./
RUN bun run build

FROM golang:1.27 AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
# The build cache outlives the layer, so a deploy compiles only what changed. Go notes the commit,
# and fails over a .git it cannot read, as that of a worktree.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    git rev-parse -q HEAD || export GOFLAGS=-buildvcs=false; \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/gyrouter . \
    && mkdir -m 1777 /out/tmp

# An API-only router: no userland for the CLIs. docker build --target slim
FROM scratch AS slim
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/ /
ENV DATA_DIR=/data
EXPOSE 8080
HEALTHCHECK --start-period=30s --start-interval=1s CMD ["/gyrouter", "healthcheck"]
ENTRYPOINT ["/gyrouter"]

# The default: what the CLI upstreams need. Node installs and runs them, and tini reaps
# the children they leave behind. No vendor CLI is baked in; they update weekly.
FROM debian:stable-slim AS full
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl nodejs npm git \
       bubblewrap tmux docker-cli tini \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/gyrouter /gyrouter
ENV DATA_DIR=/data NPM_CONFIG_PREFIX=/data/npm PATH=/data/npm/bin:$PATH
EXPOSE 8080
HEALTHCHECK --start-period=30s --start-interval=1s CMD ["/gyrouter", "healthcheck"]
ENTRYPOINT ["tini", "--", "/gyrouter"]
