FROM golang:1.27-alpine AS builder

ARG APP
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download
COPY . .
# timetzdata embeds timezone data into the static binary so minimal alpine needs no extra packages.
RUN test -n "$APP" \
	&& CGO_ENABLED=0 go build -tags timetzdata -trimpath -ldflags='-s -w' -o "/out/$APP" "./cmd/$APP" \
	&& cp "/out/$APP" /out/app

FROM alpine:3.22

RUN addgroup -S -g 65532 nonroot \
	&& adduser -S -D -H -u 65532 -G nonroot nonroot
COPY --from=builder /out/app /usr/local/bin/app
USER nonroot
ENTRYPOINT ["/usr/local/bin/app"]
