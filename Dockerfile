# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build -- --outDir /out/dist --emptyOutDir

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /out/dist/ internal/web/dist/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/... && mkdir -p /out/data/attachments

FROM gcr.io/distroless/static-debian12:nonroot AS runtime
COPY --from=build --chown=nonroot:nonroot /out/data /data
COPY --from=build /out/api /out/worker /usr/local/bin/
ENV OHJ_ATTACHMENT_DIR=/data/attachments TZ=Asia/Taipei
EXPOSE 8080
CMD ["/usr/local/bin/api"]

# 本機示範用：附假 AD 與示範資料（compose.dev.yaml 指定 target: dev）
FROM runtime AS dev
COPY --from=build /out/devldap /out/devseed /out/devhq /usr/local/bin/

# 未指定 target 時建置正式映像，不含任何開發工具
FROM runtime
