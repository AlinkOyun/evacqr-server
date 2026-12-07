FROM golang:1.23-alpine AS build
WORKDIR /src
COPY . .
# go.sum генерируется при сборке, если его нет в репозитории
RUN go mod tidy && CGO_ENABLED=0 go build -trimpath -o /out/server ./cmd/server

FROM alpine:3.20
RUN adduser -D -u 10001 app && mkdir /data && chown app /data
USER app
COPY --from=build /out/server /server
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/server"]
