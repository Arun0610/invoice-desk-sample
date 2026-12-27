FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27 AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
# SQLite is C code, so link it statically to run on a bare image.
RUN CGO_ENABLED=1 go build -trimpath -tags "sqlite_omit_load_extension netgo osusergo" \
    -ldflags '-s -w -linkmode external -extldflags "-static"' -o /invoice-desk .

FROM alpine:3
RUN adduser -D app
USER app
COPY --from=server /invoice-desk /invoice-desk
ENV PORT=8080 DB_PATH=/tmp/sample.db
EXPOSE 8080
CMD ["/invoice-desk"]
