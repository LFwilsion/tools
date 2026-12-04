FROM node:22-alpine AS ui
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.25-alpine AS build
RUN apk add --no-cache build-base
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=ui /src/backend/dist ./dist
RUN mkdir /licenses && cp "$(go env GOROOT)/LICENSE" /licenses/Go-LICENSE && \
    cp "$(go list -m -f '{{.Dir}}' github.com/mattn/go-sqlite3)/LICENSE" /licenses/go-sqlite3-LICENSE
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/tools .

FROM alpine:3.22
RUN addgroup -g 10001 tools && adduser -D -H -u 10001 -G tools tools && mkdir -p /var/lib/tools && chown tools:tools /var/lib/tools && chmod 700 /var/lib/tools
COPY --from=build /out/tools /usr/local/bin/tools
COPY LICENSE /usr/share/licenses/tools/LICENSE
COPY --from=build /licenses/ /usr/share/licenses/tools/
COPY --from=ui /src/backend/dist/third-party-licenses.md /usr/share/licenses/tools/frontend.md
USER tools:tools
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/tools"]
