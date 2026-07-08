FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/bl505-monitor ./cmd/bl505-monitor

FROM gcr.io/distroless/static-debian12
COPY --from=build /out/bl505-monitor /bl505-monitor
EXPOSE 9505
ENTRYPOINT ["/bl505-monitor"]
