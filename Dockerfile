# ---- Build stage ----
# Compile a static binary so the runtime image can be tiny and dependency-free.
FROM golang:1.26-alpine AS builder

WORKDIR /src

# Cache module downloads separately from the source for faster rebuilds.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# CGO disabled → a fully static binary that runs on scratch/alpine unchanged.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/server ./cmd/server

# ---- Runtime stage ----
FROM alpine:3.20

# ca-certificates for any outbound TLS; wget is used by the compose healthcheck.
RUN apk add --no-cache ca-certificates wget && adduser -D -u 10001 app

WORKDIR /app
COPY --from=builder /out/server /app/server

USER app
EXPOSE 8080

ENTRYPOINT ["/app/server"]
