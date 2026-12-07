# Builds the web page and the program from source and runs the page as an unprivileged user.
FROM node:24-alpine AS ui
RUN corepack enable
WORKDIR /src/ui
COPY ui/package.json ui/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY ui/ ./
RUN pnpm build

FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
COPY --from=ui /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/echo-requests ./cmd/echo-requests

# static, with CA certificates (the program calls HTTPS APIs) and a non-root user
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/echo-requests /usr/local/bin/echo-requests
USER 65532:65532
EXPOSE 8090
ENTRYPOINT ["echo-requests"]
CMD ["serve", "--addr", "0.0.0.0:8090"]
