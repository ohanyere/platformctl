FROM golang:1 AS build
WORKDIR /src
COPY go.* ./
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 GOMAXPROCS=2 go build -p 1 -o /platformctl ./cmd
FROM scratch
COPY --from=build /platformctl /platformctl
USER 65532:65532
ENTRYPOINT ["/platformctl"]
