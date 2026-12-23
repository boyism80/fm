# syntax=docker/dockerfile:1
# The WZ data under /fm/resources, the base of every image that reads it. The images built on it must stay private.
# `assets` is a checkout of the private fm-assets repository, or the local resources directory:
#   docker build -f infra/docker/data.Dockerfile --build-context assets=resources -t fm/data .
FROM alpine:3.23
ENV TZ=Asia/Seoul
WORKDIR /fm
COPY --from=assets wz ./resources/wz
COPY resources/drops ./resources/drops
