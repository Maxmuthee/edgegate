# syntax=docker/dockerfile:1
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
# static binary: runs on an empty base image
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /edgegate ./cmd/edgegate

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /edgegate /edgegate
EXPOSE 8080 9091
ENTRYPOINT ["/edgegate"]
