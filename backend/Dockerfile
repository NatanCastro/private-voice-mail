FROM golang:1.23-alpine AS source
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

# Compiles the code every time it starts. After an error, it waits for the next
# change (see docker-compose.dev.yaml).
FROM source AS dev
# Fills the build cache
RUN go build -o /server ./cmd/server
WORKDIR /var/lib/api
EXPOSE 8000
CMD ["sh", "-c", "go build -C /src -o /server ./cmd/server && exec /server; exec sleep infinity"]

FROM source AS build
RUN CGO_ENABLED=0 go build -o /server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
# The API creates an "audios" folder where it runs, so it must be writable
WORKDIR /home/nonroot
COPY --from=build /server /server
EXPOSE 8000
ENTRYPOINT ["/server"]
