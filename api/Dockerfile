FROM golang:1.27.5-alpine AS build
WORKDIR /src
# Dependencies change rarely, so they get their own cached layer.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Without cgo the result is one file with no library dependencies.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /seatgate ./cmd/seatgate

FROM alpine:3.25
COPY --from=build /seatgate /usr/local/bin/seatgate
USER nobody
EXPOSE 8080
ENTRYPOINT ["seatgate"]
CMD ["api"]
