# syntax=docker/dockerfile:1
FROM golang:1.24 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/kb ./cmd/kb \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/kbadmin ./cmd/kbadmin \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/kbreindex ./cmd/kbreindex

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/kb /kb
COPY --from=build /out/kbadmin /kbadmin
COPY --from=build /out/kbreindex /kbreindex
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/kb"]
