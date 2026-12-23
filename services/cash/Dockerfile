# syntax=docker/dockerfile:1
# Built from the repository root. The config is mounted at /fm/config/cashshop.yaml.
#   docker build -f services/cash/Dockerfile -t fm/cash .
ARG BUILD_IMAGE=fm/build
ARG DATA_IMAGE=fm/data
FROM ${BUILD_IMAGE} AS build

FROM ${DATA_IMAGE}
COPY --from=build /cash ./bin/cash
EXPOSE 8596
ENTRYPOINT ["/fm/bin/cash"]
CMD ["-config=config/cashshop.yaml"]
