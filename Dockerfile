# Small multi platform image: docker run -d -p 8080:8080 -v salah:/data ghcr.io/samadfm/salah-screen
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /salah-screen .
FROM scratch
COPY --from=build /salah-screen /salah-screen
USER 65532:65532
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/salah-screen", "-data", "/data", "-listen", ":8080"]
