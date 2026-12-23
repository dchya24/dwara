# syntax=docker/dockerfile:1
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
RUN mkdir /empty && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/dwara ./cmd/dwara

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/dwara /dwara
COPY --from=build --chown=nonroot:nonroot /empty /data
ENV DWARA_ADDR=:20128 DWARA_DATA_DIR=/data DWARA_ENV=production
VOLUME /data
EXPOSE 20128
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s CMD ["/dwara", "healthcheck"]
ENTRYPOINT ["/dwara"]
