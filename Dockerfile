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
# Go takes the version from the repository, which Coolify removes. Its history is fetched then, and
# used if these are the files of its last commit, but for the two that Coolify rewrites.
RUN git rev-parse HEAD >/dev/null 2>&1 || { rm -rf .git \
    && git clone -qn --filter=tree:0 https://github.com/gyohng/gyrouter /tmp/history \
    && mv /tmp/history/.git . && git reset -q \
    && git diff --quiet -- . ':!Dockerfile' ':!docker-compose.yml' && git checkout -q .; } \
    || rm -rf .git
# The build cache outlives the layer, so a deploy compiles only what changed.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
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
       bubblewrap tmux tini \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/gyrouter /gyrouter
ENV DATA_DIR=/data
EXPOSE 8080
HEALTHCHECK --start-period=30s --start-interval=1s CMD ["/gyrouter", "healthcheck"]
ENTRYPOINT ["tini", "--", "/gyrouter"]
