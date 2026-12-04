# Tools V1.0.0 本地部署

仅用于开发测试；不要导入真实资产的助记词、私钥或生产验证码种子。

需要 Docker Compose 和 OpenSSL。解压后在本目录执行：

1. `install -m 600 .env.example .env`，编辑 `.env`，设置管理员账号和强密码。
2. `sh scripts/init.sh`，生成仅属于本机的主密钥。普通 Linux Docker Engine 首次部署再执行 `sudo chown 10001:10001 ./data`。
3. `docker compose up -d`，从 Docker Hub 拉取 `laughingliu/tools:v1.0.0` 并启动。
4. 打开 `http://localhost:8848`。

本部署包不含主密钥或数据库。备份时先停止服务，保存 `data/` 和 `secrets/master.key`；丢失主密钥无法恢复已加密数据。镜像发布前，第 3 步暂不可用。
