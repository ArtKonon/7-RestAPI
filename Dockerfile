# syntax=docker/dockerfile:1

# Build stage: a static Go binary. It always runs on the platform of the build machine
# and Go cross-compiles for the target, so an image for another CPU needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src

# Dependencies first: this layer stays cached until go.mod or go.sum changes.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# Run stage: no shell, no package manager, a non-root user (65532).
FROM gcr.io/distroless/static-debian13:nonroot
WORKDIR /app

# Templates, static files and Swagger UI are embedded in the binary; the server
# reads only the migrations from disk (MIGRATIONS_PATH=migrations, relative to /app).
COPY --from=build /out/api ./api
COPY --from=build /src/migrations ./migrations

USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/api"]
