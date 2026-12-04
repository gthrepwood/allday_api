FROM golang:1.26 AS builder

ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" -o /api-collection ./cmd/api-collection

FROM scratch

COPY --from=builder /api-collection /api-collection

EXPOSE 8080
VOLUME ["/data"]

ENV SECRETS_FILE=/data/secrets.json

ENTRYPOINT ["/api-collection"]
