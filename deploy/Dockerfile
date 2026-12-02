# Stage 1: Build Vue 3 Frontend
FROM node:22-alpine AS frontend-builder
WORKDIR /app/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# Stage 2: Build Go Static Binary with Embedded Dist
FROM golang:1.26-alpine AS backend-builder
WORKDIR /app/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=frontend-builder /app/backend/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /sun-looking-glass ./cmd/server

# Stage 3: Minimal Runtime with mtr & traceroute
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata curl mtr traceroute libcap && \
    if command -v mtr-packet >/dev/null 2>&1; then \
      setcap cap_net_raw+ep "$(command -v mtr-packet)" || true; \
    fi

WORKDIR /app
COPY --from=backend-builder /sun-looking-glass /usr/local/bin/sun-looking-glass
COPY deploy/config.example.yaml /etc/sun-looking-glass/config.yaml
RUN mkdir -p /var/lib/sun-looking-glass/data

EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/sun-looking-glass", "-config", "/etc/sun-looking-glass/config.yaml", "-listen", "0.0.0.0:8080"]
