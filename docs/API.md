# HTTP JSON 接口

所有响应均为 JSON。失败响应使用 `{"error":"说明"}`，参数错误返回 400，资源不存在返回 404，状态冲突返回 409。请求体超过 1 MiB 或包含未声明字段时按参数错误处理。

## 车辆

- `POST /v1/vehicles`：注册车辆，请求字段为 `id` 和非空 `zones`。
- `PUT /v1/vehicles/{id}/zones`：更新可用或暂停车辆的服务区域。
- `POST /v1/vehicles/{id}/pause`：暂停可用车辆；重复暂停保持幂等。
- `POST /v1/vehicles/{id}/resume`：恢复暂停车辆；已可用车辆重复恢复保持幂等。
- `GET /v1/vehicles?zone=north&limit=20&cursor=bike-01`：按车辆编号稳定升序列出指定区域的可用车辆。`limit` 范围为 1 到 100，存在下一页时响应包含 `next_cursor`。

## 预约与行程

- `POST /v1/reservations`：创建预约，请求字段为 `id`、`vehicle_id` 和 `zone`。同一预约编号以相同参数重试时返回原预约，以不同参数重试时返回冲突。
- `POST /v1/reservations/{id}/pickup`：在预约有效期内取车，重复取车返回当前预约。
- `POST /v1/reservations/{id}/return`：归还使用中的车辆并生成结算单，重复还车返回首次生成的结算单。

预约过期判断采用服务时钟。核心包允许注入可控时钟，因此并发和时间边界可以稳定测试，不依赖运行机器的当前时间。
