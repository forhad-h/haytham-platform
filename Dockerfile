# syntax=docker/dockerfile:1
FROM golang:1.25 AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=none
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X github.com/forhad-h/haytham-platform/internal/version.Version=${VERSION} -X github.com/forhad-h/haytham-platform/internal/version.Commit=${COMMIT}" \
      -o /out/haytham-orchestrator ./cmd/haytham-orchestrator

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/haytham-orchestrator /haytham-orchestrator
COPY scenarios /scenarios
ENV HAYTHAM_SCENARIOS=/scenarios
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/haytham-orchestrator", "serve"]
