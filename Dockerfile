FROM golang:1.25-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -a -installsuffix cgo -ldflags="-w -s" -o app ./cmd/sms-gateway

FROM alpine:3 AS prod
WORKDIR /app

RUN apk add --no-cache tzdata ca-certificates

COPY --from=build /src/app /app
COPY config.yml /app/config.yml
COPY scripts/docker-entrypoint.sh /docker-entrypoint.sh
RUN chmod +x /docker-entrypoint.sh

ENV CONFIG_PATH=/app/config.yml
EXPOSE 3000

USER guest

ENTRYPOINT ["/docker-entrypoint.sh"]
CMD ["/app/app"]