FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -mod=mod -trimpath -ldflags='-s -w' -o /out/gateway ./cmd/gateway && CGO_ENABLED=0 go build -mod=mod -trimpath -ldflags='-s -w' -o /out/mock-provider ./cmd/mock-provider
FROM alpine:3.23
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app
COPY --from=build /out/ /app/
COPY config /app/config
WORKDIR /app
USER app
EXPOSE 8080
ENTRYPOINT ["/app/gateway"]
