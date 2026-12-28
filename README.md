# OVMS Cloud P036 接入（只读自托管）
免费基础插件：只接入运营者本人控制的、已授权 OVMS Server V2 HTTP API 的 HTTPS 服务和已有 API token（用户名+token）；不得用任何他人设备/账号，不保证第三方公共服务器收费/服务条款。不会发起车辆连接、唤醒/控制。采用固定 GET /api/cookie、/api/vehicles、/api/status/<id>。源码确认 status 读取服务端缓存并检查授权，不调用 AppConnect/CarTransmit；明确禁止 GET /api/vehicle（会改变采集频率）、命令、位置、任意路径及控制。
## 必要条件

正式签名目录按需安装；运营方须明确填写 `OVMS_ALLOWED_CIDRS`，仅允许获授权的设备/API 目标 CIDR，无默认值，禁止 IPv4/IPv6 `/0`、管理及云元数据网段。正式镜像以非 root（UID:GID 65534:65534）运行，绑定状态每 10 秒同步，与设备采集周期独立。
运营方自托管 OVMS，可信标准 TLS 证书，服务端及反向代理管理方必须禁用/删去所有 URL query 日志（官方 cookie 登录必须在 HTTPS URL query 中提供用户名及 token；只用于认证请求，程序错误/日志不输出该 URL）。启用同账号下指定 vehicle_id 的合法授权，显式 owner_managed=true；OVMS_ALLOWED_CIDRS 精确允许目标 IP/CIDR，无代理/重定向、不支持公共服务器未经同意。服务接入券见 examples/voucher.json，示例凭据占位不使用。车 ID 支持 ASCII 字母数字 _ -，不支持其他格式的车辆 ID。按实际可信自托管服务器 TLS 域名与端口配置。
## 配置与绑定
device-connector.yaml 和 example catalog 镜像占位，正式平台需真实镜像签名。租户接入点填 base_url、username、password（既有 API token）、vehicle_id、owner_managed=true、interval_seconds（默认900）、max_age_seconds（默认3600）、timeout_seconds（默认15）。服务账号配置按完整 credential group 哈希隔离。发现只选授权列表中指定车辆，返回哈希稳定身份，不输出原始车 ID/用户名/凭据。配置绑定/解绑由 SDK v1.1.0 处理，使用平台每设备 MQTT token。
字段 battery_soc_pct (0..100%)、estimated_range_km（可选，只按已知 M/K 单位转换）、source_age_seconds、source_time、observed_at。拒绝 stale/缺失/未授权/坏响应，不伪造0。在线状态表示缓存记录读取成功并非车辆实时在线；不读取 location。普通服务器认证 cookie 三分钟闲置过期，采集时重新登录、不保留他人 session。
## 开发与参考
go test -race ./...、go vet ./...、go mod verify；正式安装使用签名目录；实际自托管实例、设备身份和可信 TLS 证书须由使用方核对。来源与查重见 docs/sources.md，SDK 与第三方许可保留，免费第一方 P036 源码采用 Apache-2.0（详见 LICENSE_SCOPE.md）；第三方各自许可不变。
