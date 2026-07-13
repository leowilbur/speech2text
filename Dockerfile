FROM golang:1.25-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /server .

FROM alpine:3.22
RUN apk add --no-cache ffmpeg ca-certificates
COPY --from=build /server /server
ENV GIN_MODE=release PORT=8080
EXPOSE 8080
ENTRYPOINT ["/server"]
