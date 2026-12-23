# syntax=docker/dockerfile:1
# Built from the repository root. It is the bot dashboard (-mode master), which keeps all it has in /fm/bot/out, and its
# workers (-mode worker). What they run is the code pushed to the dashboard (-mode push), so the image has no scripts and
# no config.
#   docker build -f bot/Dockerfile -t fm/bot .
ARG BUILD_IMAGE=fm/build
ARG DATA_IMAGE=fm/data
FROM ${BUILD_IMAGE} AS build

FROM ${DATA_IMAGE}
WORKDIR /fm/bot
COPY --from=build /bot /fm/bin/bot
VOLUME /fm/bot/out
EXPOSE 8090
ENTRYPOINT ["/fm/bin/bot"]
