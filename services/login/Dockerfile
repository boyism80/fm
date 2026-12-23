# syntax=docker/dockerfile:1
# Built from the repository root. The config is mounted at /fm/config/login.yaml.
#   docker build -f services/login/Dockerfile -t fm/login .
ARG BUILD_IMAGE=fm/build
FROM ${BUILD_IMAGE} AS build

FROM alpine:3.23
ENV TZ=Asia/Seoul
WORKDIR /fm
COPY --from=build /login ./bin/login
EXPOSE 8484
ENTRYPOINT ["/fm/bin/login"]
CMD ["-config=config/login.yaml"]
