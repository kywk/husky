# Husky 單一映像：husky-api（含內建網頁）、husky-worker、husky-session、husky-config。
# 在倉庫根目錄建置：docker build -f deploy/Dockerfile -t husky:local .
# 內部環境以 build-arg 換成鏡像來源與套件代理。
ARG NODE_IMAGE=node:22-bookworm-slim
ARG GO_IMAGE=golang:1.25-alpine
ARG RUNTIME_IMAGE=alpine:3.22

FROM ${NODE_IMAGE} AS web
ARG npm_config_registry=https://registry.npmjs.org/
# 部署於子路徑時改為該路徑，例如 /husky/。建置後無法再變更。
ARG HUSKY_WEB_BASE=/
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build -- --base="$HUSKY_WEB_BASE"

FROM ${GO_IMAGE} AS build
ARG GOPROXY=https://proxy.golang.org,direct
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
RUN export CGO_ENABLED=0 \
    && for command in api:husky-api worker:husky-worker plugin-worker:husky-plugin-worker husky-session:husky-session husky-config:husky-config; do \
         go build -trimpath -ldflags="-s -w" -o "/out/${command#*:}" "./cmd/${command%:*}" || exit 1; \
       done

FROM ${RUNTIME_IMAGE}
# git：worker 組版與發版需要。
RUN apk add --no-cache ca-certificates git tzdata \
    && addgroup -S -g 10001 husky \
    && adduser -S -D -u 10001 -G husky -h /var/lib/husky husky \
    && install -d -o husky -g husky -m 0700 /var/lib/husky/artifacts /var/lib/husky/git-cache
COPY --from=build /out/ /usr/local/bin/
COPY --from=web /src/web/dist /srv/husky/web
ENV HUSKY_API_ADDR=:8080 \
    HUSKY_BUNDLED_WEB_DIR=/srv/husky/web
ARG HUSKY_REVISION=unknown
LABEL org.opencontainers.image.title="husky" \
      org.opencontainers.image.revision="$HUSKY_REVISION"
USER 10001:10001
WORKDIR /var/lib/husky
EXPOSE 8080
CMD ["husky-api"]
