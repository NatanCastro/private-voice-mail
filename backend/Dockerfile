FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
# The API creates an "audios" folder where it runs, so it must be writable
WORKDIR /home/nonroot
COPY --from=build /server /server
EXPOSE 8000
ENTRYPOINT ["/server"]
