# 共享车辆调度服务

这是一个面向共享单车、助力车等车辆的内存调度服务。服务支持车辆注册和服务区域维护，并按照可用、已预约、使用中、暂停服务的顺序处理预约、取车、还车和暂停命令。预约到期后会在下一次业务操作时自动释放车辆，还车按实际使用分钟向上取整计费，相同预约的重复还车会返回同一张结算单。

## 本地运行

项目仅依赖 Go 标准库。启动服务：

```sh
GOTOOLCHAIN=local go run ./cmd/fleetd
```

默认监听 `:8080`，可以通过 `FLEET_ADDR` 调整地址。健康检查为 `GET /healthz`。

执行完整验证：

```sh
GOTOOLCHAIN=local go test ./... -count=1
GOTOOLCHAIN=local go test -race ./... -count=1
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go build ./...
```

## HTTP 示例

注册车辆：

```sh
curl -X POST http://127.0.0.1:8080/v1/vehicles -H 'Content-Type: application/json' -d '{"id":"bike-01","zones":["north"]}'
```

创建预约、取车和还车：

```sh
curl -X POST http://127.0.0.1:8080/v1/reservations -H 'Content-Type: application/json' -d '{"id":"reservation-01","vehicle_id":"bike-01","zone":"north"}'
curl -X POST http://127.0.0.1:8080/v1/reservations/reservation-01/pickup
curl -X POST http://127.0.0.1:8080/v1/reservations/reservation-01/return
```

接口字段、状态码和分页规则见 `docs/API.md`。

## 容器构建与离线验收

仓库内 Dockerfile 固定使用官方 Go 1.26.5 多架构镜像摘要，模块语言版本为 Go 1.21，容器内设置 `GOTOOLCHAIN=local`。构建脚本不会联网补取基础镜像或模块；使用前应由生产环境预热锁定的基础镜像和 BuildKit 缓存。

```sh
BUILDER=desktop-linux ./build_docker.sh hwj-go-0216:amd64 linux/amd64
BUILDER=desktop-linux ./build_docker.sh hwj-go-0216:arm64 linux/arm64
```

分别执行无网络验收：

```sh
docker run --rm --platform linux/amd64 --network none hwj-go-0216:amd64 bash -c 'go version && go env GOOS GOARCH GOTOOLCHAIN && cp -a /workspace /tmp/check && cd /tmp/check && go test ./... -count=1 && go build ./...'
docker run --rm --platform linux/arm64 --network none hwj-go-0216:arm64 bash -c 'go version && go env GOOS GOARCH GOTOOLCHAIN && cp -a /workspace /tmp/check && cd /tmp/check && go test ./... -count=1 && go build ./...'
```

容器保留 `/workspace` 下的完整源码和 Go 工具链，便于在隔离环境中复现和修改。
