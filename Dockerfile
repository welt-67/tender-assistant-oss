FROM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
COPY api/ /api/
RUN EXPO_OFFLINE=1 npx expo export --platform web

FROM golang:1.26-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tender ./cmd/tender

FROM alpine:3.22
RUN adduser -D -u 10001 app && mkdir -p /data/files && chown app /data/files
WORKDIR /app
COPY --from=go /out/tender /usr/local/bin/tender
COPY --from=web /web/dist ./web
COPY fixtures ./fixtures
ENV WEB_DIR=/app/web FIXTURES_DIR=/app/fixtures/notices STORAGE_DIR=/data/files PORT=8090
USER app
EXPOSE 8090
HEALTHCHECK --interval=10s --timeout=3s --retries=10 CMD wget -qO- http://localhost:8090/api/health || exit 1
ENTRYPOINT ["tender"]
CMD ["serve"]
