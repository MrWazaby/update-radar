# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:22.24.0-bookworm-slim AS frontend
WORKDIR /build/frontend
ENV NPM_CONFIG_AUDIT=false \
    NPM_CONFIG_FUND=false \
    NPM_CONFIG_LOGLEVEL=error \
    NPM_CONFIG_FETCH_RETRIES=5 \
    NPM_CONFIG_FETCH_RETRY_MINTIMEOUT=10000 \
    NPM_CONFIG_FETCH_RETRY_MAXTIMEOUT=60000
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /build/frontend/.output/public/. web/
ARG TARGETARCH=amd64
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} \
    go build -buildvcs=false -trimpath \
    -ldflags="-s -w -buildid= -X main.version=${VERSION}" \
    -o /out/update-radar .

FROM alpine:3.25
RUN apk add --no-cache ca-certificates \
    && addgroup -S app && adduser -S -G app app \
    && mkdir -p /data && chown app:app /data
COPY --from=builder /out/update-radar /app/update-radar
USER app
WORKDIR /app
ENV UPDATE_RADAR_DATA_DIR=/data/pb_data
EXPOSE 8090
ENTRYPOINT ["/app/update-radar"]
CMD ["serve"]
