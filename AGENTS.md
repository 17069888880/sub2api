# 本仓库的约定（17069888880 的 fork）

这是 `Wei-Shaw/sub2api` 的 fork，用于二次开发。线上服务跑在 Oracle Cloud 东京的服务器 `e2-sub2api` 上。本文件只写这个 fork 特有的规则；项目本身的开发说明见 `DEV_GUIDE.md`。

## 部署

- **唯一的上线方式是推送到 `main`。** `.github/workflows/build-image.yml` 会构建镜像并推送到 `ghcr.io/17069888880/sub2api:latest`，同时打一个 `sha-<提交>` 标签。服务器上的 `~/sub2api-deploy/auto-sync.sh` 每 10 分钟检查一次，镜像变了就拉取并重启（线上中断几秒）。
- **推送 `main` 就等于上线。** 没做完的改动放在分支上，通过 Pull Request 合并。
- **不要在服务器上改代码或构建。** 那台机器只有 1 GB 内存；它只保存数据库、`.env` 和编排文件，这三样都不进仓库。
- **不要推送 `v*` 标签。** 那会触发上游自带的 Release 工作流。
- **不要用管理后台里的在线更新。** 它会下载官方版本，覆盖这个 fork 的改动。
- **回滚**：在服务器的 `~/sub2api-deploy/docker-compose.yml` 里把镜像标签从 `latest` 改成上一个 `sha-<提交>`，再执行 `sudo docker compose up -d`；改回 `latest` 之前不会再自动更新。也可以在仓库里 revert 后推送。
- 改动这套流程之前，先征得仓库所有者同意。

## 跟随上游

- fork 不会自动更新。升级时优先把上游的**发布标签**（例如 `v0.2.28`）合并进 `main`。GitHub 页面上的 Sync fork 会同步到上游 `main` 的最新提交，其中可能有还没发布的改动；同步也是推送 `main`，会直接上线。
- 升级前先在服务器上备份：`bash ~/sub2api-deploy/backup.sh`（停服不到一分钟）。新版本启动时可能会升级数据库结构。
- 为了合并时少冲突：自己的改动尽量集中、范围小；尽量不新增数据库迁移文件，上游的迁移文件一直在增加。

## 改哪里

- 界面：`frontend/`（Vue 3 + Vite，必须用 pnpm，`pnpm-lock.yaml` 要一起提交）。
- 接口和业务逻辑：`backend/`（Go）。
- 前端是编译进镜像里的，所以改界面也必须走上面的构建流程才会生效。
