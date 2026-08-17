# syntax=docker/dockerfile:1

FROM golang:1.26 AS builder
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/archivist ./cmd/archivist

FROM gcr.io/distroless/static-debian12:nonroot AS runtime
COPY --from=builder /out/archivist /archivist
ENTRYPOINT ["/archivist"]
