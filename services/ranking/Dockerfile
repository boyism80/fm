# syntax=docker/dockerfile:1
# Built from the repository root. The config is mounted at /fm/config/ranking.yaml.
#   docker build -f services/ranking/Dockerfile -t fm/ranking .
FROM node:26-slim
ENV TZ=Asia/Seoul
WORKDIR /fm
COPY package.json package-lock.json ./
COPY services/shared/package.json ./services/shared/
COPY services/admin/package.json ./services/admin/
COPY services/internal/package.json ./services/internal/
COPY services/ranking/package.json ./services/ranking/
# The install scripts only build or fetch what the packages already ship for Linux, or tools for generating code.
RUN npm ci --ignore-scripts --workspace=@fm/ranking
COPY infra/db/migrations ./infra/db/migrations
COPY services/shared ./services/shared
COPY services/ranking ./services/ranking
WORKDIR /fm/services/ranking
ENV FM_RANKING_CONFIG=/fm/config/ranking.yaml
CMD ["node", "--import", "tsx", "src/server.ts"]
