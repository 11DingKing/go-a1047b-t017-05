# syntax=docker/dockerfile:1

# Build stage: cross-compile a static binary using the Go 1.26 toolchain.
FROM --platform=$BUILDPLATFORM golang:1.26 AS builder
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -ldflags="-s -w" -trimpath -o /out/dispatch ./cmd/server

# Runtime stage: minimal image containing only the compiled binary.
FROM scratch
COPY --from=builder /out/dispatch /dispatch
EXPOSE 55313
ENTRYPOINT ["/dispatch"]
