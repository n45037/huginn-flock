# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build

WORKDIR /src

RUN apk add --no-cache ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
RUN CGO_ENABLED=0 go build \
    -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/flock \
    ./cmd/flock

FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S flock \
    && adduser -S -G flock -H -h /app flock

WORKDIR /app
COPY --from=build /out/flock /app/flock

USER flock
EXPOSE 8081

ENTRYPOINT ["/app/flock"]
CMD ["serve"]
