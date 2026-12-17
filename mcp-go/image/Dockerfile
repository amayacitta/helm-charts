FROM golang:1.24 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /docs-mcp .

FROM node:22-bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends git ca-certificates \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /docs-mcp /usr/local/bin/docs-mcp
COPY git-askpass.sh /usr/local/bin/git-askpass
RUN chmod 0755 /usr/local/bin/git-askpass /usr/local/bin/docs-mcp \
 && mkdir -p /data && chgrp -R 0 /data && chmod -R g=u /data
# OpenShift runs this under an arbitrary UID in group 0; all state lives in /data.
ENV DATA_DIR=/data HOME=/data/home PORT=8080
USER 1000
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/docs-mcp"]
