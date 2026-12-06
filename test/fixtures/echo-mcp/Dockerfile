FROM golang:1.27.4 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY test/fixtures/echo-mcp/main.go ./test/fixtures/echo-mcp/main.go
COPY test/fixtures/echoserver/server.go ./test/fixtures/echoserver/server.go
RUN CGO_ENABLED=0 go build -o /out/echo-mcp ./test/fixtures/echo-mcp

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/echo-mcp /echo-mcp
ENTRYPOINT ["/echo-mcp"]
