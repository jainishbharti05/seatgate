FROM golang:1.27.5-alpine AS build
WORKDIR /src
# Dependencies change rarely, so they get their own cached layer.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Without cgo the result is one file with no library dependencies.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o / ./cmd/seatgate ./cmd/fakepay ./cmd/loadtest

# The stand-in for Stripe, built only when asked for with --target fakepay.
FROM alpine:3.25 AS fakepay
COPY --from=build /fakepay /usr/local/bin/fakepay
USER nobody
EXPOSE 8090
ENTRYPOINT ["fakepay"]

# Creates events for load tests and checks the results.
FROM alpine:3.25 AS loadtest
COPY --from=build /loadtest /usr/local/bin/loadtest
USER nobody
ENTRYPOINT ["loadtest"]

FROM alpine:3.25
COPY --from=build /seatgate /usr/local/bin/seatgate
USER nobody
EXPOSE 8080
ENTRYPOINT ["seatgate"]
CMD ["api"]
