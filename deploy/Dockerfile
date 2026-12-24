# syntax=docker/dockerfile:1

# Multi-stage build for org-portal. Two runtime targets share the source
# stages, so each image only pays for the stages it depends on:
#
#   docker build -f deploy/Dockerfile --target backend  -t org-portal/backend .
#   docker build -f deploy/Dockerfile --target frontend -t org-portal/frontend .

# ---------- stage: web-build ----------
# Static SPA assets for the nginx target. npm ci needs the lockfile only,
# which keeps this layer cacheable across source changes.
FROM node:22-alpine AS web-build
ARG NPM_REGISTRY=https://registry.npmjs.org
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm config set registry "$NPM_REGISTRY" && npm ci
COPY web/ ./
RUN npm run build

# ---------- stage: server-build ----------
# CGO is disabled so the binary links no libc and runs on scratch.
FROM golang:1.26-alpine AS server-build
ARG GOPROXY=https://goproxy.cn,direct
ENV CGO_ENABLED=0 \
    GOOS=linux \
    GOPROXY=$GOPROXY
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
RUN go build -trimpath -ldflags="-s -w" -o /out/org-portal ./cmd/server

# ---------- target: backend ----------
# scratch keeps the runtime image to the binary plus certificates and the
# timezone database. There is no shell: the app must run as-is.
FROM scratch AS backend
COPY --from=server-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=server-build /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=server-build /out/org-portal /org-portal
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/org-portal"]

# ---------- target: frontend ----------
# nginx serves the built SPA and reverse-proxies /api to the backend service.
FROM nginx:1.27-alpine AS frontend
COPY deploy/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=web-build /src/web/dist /usr/share/nginx/html
EXPOSE 80
