# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/psstmsg .

# distroless/static ships CA certificates (needed for TLS to Slack and Upstash) and runs as non-root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/psstmsg /psstmsg
EXPOSE 8080
ENTRYPOINT ["/psstmsg"]
