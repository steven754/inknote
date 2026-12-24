FROM --platform=$BUILDPLATFORM node:22-bookworm-slim AS frontend
WORKDIR /src
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --prefer-offline --maxsockets=5 --no-audit --no-fund
COPY web/ web/
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.24.13-bookworm AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY server/*.go server/
COPY --from=frontend /src/server/dist/ server/dist/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build go test ./server && go vet ./server
ARG TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -buildvcs=false -ldflags="-s -w" -o /inknote ./server

FROM scratch
LABEL org.opencontainers.image.title="InkNote" \
      org.opencontainers.image.source="https://github.com/steven754/inknote-fnos"
COPY --from=backend /inknote /inknote
COPY --chown=10001:10001 packaging/docker/seed/ /data/
COPY THIRD_PARTY.txt /THIRD_PARTY.txt
ENV INKNOTE_ADDR=:18736 INKNOTE_DATA=/data
EXPOSE 18736
USER 10001:10001
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 CMD ["/inknote","-healthcheck"]
ENTRYPOINT ["/inknote"]
