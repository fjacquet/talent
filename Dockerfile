# The two build stages run on the build machine; Go cross-compiles for the target.
# Node only builds here, nothing of it is served.
# nosemgrep: dockerfile.node.vulnerable-components.node-brotli-usage.node-brotli-usage
FROM --platform=$BUILDPLATFORM node:26-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
# The browser reads the same currency list as the server.
COPY internal/money/currencies.csv /src/internal/money/
# Shown in the settings beside the version of package.json: the commit and its day, when they are given.
ARG COMMIT COMMITTED
RUN VITE_COMMIT=$COMMIT VITE_COMMITTED=$COMMITTED npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
COPY statement/ statement/
COPY web/embed.go web/
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags='-s -w' -o /talent ./cmd/talent

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /talent /talent
USER 65532:65532
ENTRYPOINT ["/talent"]
CMD ["serve"]
