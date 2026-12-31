# Husky 映像，在倉庫根目錄建置。
#   服務（預設目標）：husky-api（含內建網頁）、husky-worker、husky-plugin-worker、husky-session、husky-config
#     docker build -f deploy/Dockerfile -t husky:local .
#   外掛 Runner：只含 husky-plugin-runner 與 Docker CLI，部署於專用 Linux Docker 主機
#     docker build -f deploy/Dockerfile --target runner -t husky-runner:local .
# 內部環境以 build-arg 換成鏡像來源與套件代理。
ARG NODE_IMAGE=node:26-bookworm-slim
ARG GO_IMAGE=golang:1.27-alpine
ARG RUNTIME_IMAGE=alpine:3.25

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
    && for command in api:husky-api worker:husky-worker plugin-worker:husky-plugin-worker husky-session:husky-session husky-config:husky-config plugin-runner:husky-plugin-runner; do \
         go build -trimpath -ldflags="-s -w" -o "/out/${command#*:}" "./cmd/${command%:*}" || exit 1; \
       done

# 外掛 Runner。須以 root 執行：每個步驟要在工作目錄掛 tmpfs，容器另由主機 Docker daemon 建立。
# 執行條件（Docker socket、同路徑 rshared 掛載、SYS_ADMIN）見 deploy/runner/README.md。
FROM ${RUNTIME_IMAGE} AS runner
RUN apk add --no-cache ca-certificates docker-cli tzdata
COPY --from=build /out/husky-plugin-runner /usr/local/bin/
COPY LICENSE NOTICE /usr/share/licenses/husky/
ARG HUSKY_REVISION=unknown
LABEL org.opencontainers.image.title="husky-runner" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.revision="$HUSKY_REVISION"
ENTRYPOINT ["husky-plugin-runner"]

# 服務映像保持最後一段，未指定 --target 時建置它。
FROM ${RUNTIME_IMAGE} AS service
# git：worker 組版與發版需要。
RUN apk add --no-cache ca-certificates git tzdata \
    && addgroup -S -g 10001 husky \
    && adduser -S -D -u 10001 -G husky -h /var/lib/husky husky \
    && install -d -o husky -g husky -m 0700 /var/lib/husky/artifacts /var/lib/husky/git-cache /var/lib/husky/plugin-scratch
COPY --from=build /out/husky-api /out/husky-worker /out/husky-plugin-worker /out/husky-session /out/husky-config /usr/local/bin/
COPY --from=web /src/web/dist /srv/husky/web
COPY LICENSE NOTICE /usr/share/licenses/husky/
ENV HUSKY_API_ADDR=:8080 \
    HUSKY_BUNDLED_WEB_DIR=/srv/husky/web
ARG HUSKY_REVISION=unknown
LABEL org.opencontainers.image.title="husky" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.revision="$HUSKY_REVISION"
USER 10001:10001
WORKDIR /var/lib/husky
EXPOSE 8080
CMD ["husky-api"]
