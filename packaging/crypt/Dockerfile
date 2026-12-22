# coreshift-crypt: a static binary in an empty (scratch) image, not run as root.
# Build from the repository root:
#   docker build -t coreshift-crypt -f packaging/crypt/Dockerfile engine
FROM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -ldflags="-s -w" -o /out/coreshift-crypt ./cmd/coreshift-crypt

FROM scratch
COPY --from=build /out/coreshift-crypt /coreshift-crypt
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/coreshift-crypt"]
