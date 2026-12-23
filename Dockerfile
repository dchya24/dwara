# syntax=docker/dockerfile:1
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN mkdir /empty && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/gateway ./cmd/gateway

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/gateway /gateway
COPY --from=build --chown=nonroot:nonroot /empty /data
ENV GATEWAY_ADDR=:20128 GATEWAY_DATA_DIR=/data GATEWAY_ENV=production
VOLUME /data
EXPOSE 20128
USER nonroot:nonroot
ENTRYPOINT ["/gateway"]
