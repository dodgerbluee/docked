# Stage 1: build the web app. The output is the same for every platform, so it
# runs on the machine doing the build.
FROM --platform=$BUILDPLATFORM node:25-alpine AS frontend-builder
WORKDIR /app/client
COPY client/package*.json client/.npmrc ./
RUN npm ci
COPY client/ ./
RUN npm run build

# Stage 2: build the Go server, cross-compiled for the target platform.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS backend-builder
WORKDIR /app/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
ARG TARGETOS TARGETARCH
# The released number, for example 3.32.0. The app shows it in the account menu.
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X github.com/dockedapp/backend/internal/buildinfo.version=$VERSION" \
      -o /docked-graphql ./cmd/api

# Stage 3: the server, the built web app and nothing else.
FROM alpine:3.25
# su-exec lets the entrypoint drop root after it has fixed file ownership. The
# folders are open to every user, so a new volume also works with `user:` and
# with `cap_drop: ALL`, where root may not write to the folder of someone else.
RUN apk upgrade --no-cache && apk add --no-cache tzdata ca-certificates su-exec \
  && adduser -D -H -u 10001 docked \
  && mkdir -p /data /app/logs \
  && chmod 1777 /data /app/logs
ENV TZ=America/Chicago
WORKDIR /app
COPY --from=backend-builder /docked-graphql /usr/local/bin/docked-graphql
COPY --from=frontend-builder /app/client/build ./public
COPY LICENSE NOTICE ./
COPY docker-entrypoint.sh /usr/local/bin/

ARG NODE_ENV=production
# PORT, not ADDR, so a PORT set in a compose file wins. ADDR still takes
# precedence over both. EDGE_SERVE makes the server add its own security headers.
ENV NODE_ENV=${NODE_ENV} \
    PORT=3001 \
    EDGE_SERVE=true
EXPOSE 3001

ARG VERSION=dev
LABEL org.opencontainers.image.title="Docked" \
      org.opencontainers.image.source="https://github.com/dodgerbluee/docked" \
      org.opencontainers.image.licenses="PolyForm-Noncommercial-1.0.0" \
      org.opencontainers.image.version="$VERSION"

HEALTHCHECK --interval=30s --timeout=5s --start-period=30s \
  CMD a="${ADDR:-:$PORT}"; wget -qO /dev/null "http://127.0.0.1:${a##*:}/healthz" || exit 1
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
