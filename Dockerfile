FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=1 go build -ldflags="-s -w" -o /out/workstation-monitor ./cmd/workstation-monitor

FROM gcr.io/distroless/base-debian12
COPY --from=build /out/workstation-monitor /workstation-monitor
EXPOSE 9505
ENTRYPOINT ["/workstation-monitor"]
