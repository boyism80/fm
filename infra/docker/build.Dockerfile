# syntax=docker/dockerfile:1
# The Go programs of cmd/, built once for the images that run them:
#   docker build -f infra/docker/build.Dockerfile -t fm/build .
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# timetzdata puts the time zones in the programs, for TZ to work on an image without them.
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -tags timetzdata -o /out/ ./cmd/login ./cmd/game ./cmd/cash ./cmd/bot

FROM scratch
COPY --from=build /out/ /
