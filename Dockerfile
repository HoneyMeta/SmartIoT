FROM node:24-alpine AS web
ARG NPM_REGISTRY=https://registry.npmjs.org
WORKDIR /src/web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci --registry=$NPM_REGISTRY
COPY web ./
RUN npm run build

FROM golang:1.27-alpine AS build
ARG GOPROXY=https://proxy.golang.org,direct
ENV CGO_ENABLED=0
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist web/dist
RUN go build -trimpath -ldflags "-s -w" -o /smartiot ./cmd/smartiot

FROM alpine:3
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 smartiot && mkdir /data && chown smartiot /data
COPY --from=build /smartiot /usr/local/bin/smartiot
COPY LICENSE NOTICE THIRD-PARTY-NOTICES.md /usr/share/doc/smartiot/
ENV SMARTIOT_DATA=/data TZ=Asia/Shanghai
USER smartiot
WORKDIR /data
VOLUME /data
EXPOSE 8080 1883 8083
HEALTHCHECK --interval=30s --timeout=8s --start-period=60s CMD ["smartiot", "health"]
ENTRYPOINT ["smartiot"]
