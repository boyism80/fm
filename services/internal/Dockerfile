# syntax=docker/dockerfile:1
# Built from the repository root. The config is mounted at /fm/config/internal.yaml.
#   docker build -f services/internal/Dockerfile -t fm/internal .
ARG DATA_IMAGE=fm/data
FROM ${DATA_IMAGE} AS data

FROM node:26-slim
ENV TZ=Asia/Seoul
WORKDIR /fm
COPY --link --from=data /fm/resources ./resources
COPY package.json package-lock.json ./
COPY services/shared/package.json ./services/shared/
COPY services/admin/package.json ./services/admin/
COPY services/internal/package.json ./services/internal/
COPY services/ranking/package.json ./services/ranking/
# The install scripts only build or fetch what the packages already ship for Linux, or tools for generating code.
RUN npm ci --ignore-scripts --workspace=@fm/internal-server
COPY infra/db/migrations ./infra/db/migrations
COPY services/shared ./services/shared
COPY services/internal ./services/internal
WORKDIR /fm/services/internal
ENV FM_INTERNAL_CONFIG=/fm/config/internal.yaml
EXPOSE 50051
CMD ["node", "--import", "tsx", "src/server.ts"]
