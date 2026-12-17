# Multi-stage build, base images pinned by digest (same versions on every machine).
#   docker build --target web .            runs the frontend tests and build
#   docker build --target web --output type=local,dest=internal/app/web/dist .   writes just the built UI (deploy/deploy.sh does this)
#   docker build .                         the openloop binary with the UI embedded (final stage = starting point for running it in a container)

FROM node:22-alpine@sha256:2dcba0c1231f6aeb65339ab6c76a46f4c1e5f697de5a48243abdcbf50edbc498 AS webbuild
WORKDIR /w
COPY internal/app/web/package.json internal/app/web/package-lock.json ./
RUN npm ci
COPY internal/app/web/ ./
RUN npm test && npm run build

# only the built files, so --output exports nothing else
FROM scratch AS web
COPY --from=webbuild /w/dist /

FROM golang:1.27-alpine@sha256:cf2fc05a29c7c40e7e14c6528ed5ca016d2b82daa1104c8004d9679589c7ed4d AS bin
WORKDIR /src
COPY . .
COPY --from=web / internal/app/web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /openloop ./cmd/openloop

FROM alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
COPY --from=bin /openloop /usr/local/bin/openloop
ENTRYPOINT ["openloop"]
