# syntax=docker/dockerfile:1
# Huginn Flock — a replaceable public discovery service for self-hosted Huginn nests.
# Copyright (C) 2026 Artemii Fedotov (n45037)
#
# This program is free software: you can redistribute it and/or modify
# it under the terms of the GNU Affero General Public License as published
# by the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# This program is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU Affero General Public License for more details.
#
# You should have received a copy of the GNU Affero General Public License
# along with this program.  If not, see <https://www.gnu.org/licenses/>.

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
