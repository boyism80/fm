# syntax=docker/dockerfile:1
# Built from the repository root. The config is mounted at /fm/config/bot.yaml, and /fm/bot/out holds what runs read and
# write (tapes, reports). The simulator runs as many plays at a time as the container has CPUs by
# affinity, so limit it with --cpuset-cpus; --cpus does not change that number.
#   docker build -f bot/Dockerfile -t fm/bot .
#   docker run --rm -v ./config:/fm/config -v ./bot/out:/fm/bot/out fm/bot -mode sim
ARG BUILD_IMAGE=fm/build
ARG DATA_IMAGE=fm/data
FROM ${BUILD_IMAGE} AS build

FROM ${DATA_IMAGE}
WORKDIR /fm/bot
COPY --from=build /bot /fm/bin/bot
COPY services/game/script /fm/services/game/script
COPY bot/script ./script
VOLUME /fm/bot/out
EXPOSE 8090
ENTRYPOINT ["/fm/bin/bot"]
