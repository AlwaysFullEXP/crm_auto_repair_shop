FROM node:26-alpine AS frontend-build
WORKDIR /build/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --prefer-offline --fetch-retries=4 --fetch-retry-mintimeout=5000 --fetch-retry-maxtimeout=30000
COPY frontend/ ./
COPY images/ /build/images/
RUN npm run build

FROM golang:1.27-alpine AS server-build
RUN apk add --no-cache gcc musl-dev
WORKDIR /build/server
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN mkdir -p /out && CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/srm-auto-repair-shop .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates libgcc su-exec
WORKDIR /app
COPY --from=server-build /out/srm-auto-repair-shop ./srm-auto-repair-shop
COPY --from=frontend-build /build/frontend/dist ./frontend/dist
COPY docker-entrypoint.sh ./docker-entrypoint.sh
RUN sed -i 's/\r$//' /app/docker-entrypoint.sh && mkdir -p /app/data
ENV LISTEN_ADDR=0.0.0.0:8080
EXPOSE 8080
ENTRYPOINT ["/bin/sh", "/app/docker-entrypoint.sh"]
