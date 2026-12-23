# syntax=docker/dockerfile:1
# Built from the repository root. The config is mounted at /fm/config/game.yaml, one container a channel.
#   docker build -f services/game/Dockerfile -t fm/game .
ARG BUILD_IMAGE=fm/build
ARG DATA_IMAGE=fm/data
FROM ${BUILD_IMAGE} AS build

FROM ${DATA_IMAGE}
WORKDIR /fm/services/game
COPY --from=build /game /fm/bin/game
COPY services/game/script ./script
EXPOSE 8485
ENTRYPOINT ["/fm/bin/game"]
CMD ["-config=config/game.yaml"]
