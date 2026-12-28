# SMA Speedwire 本地被动电表插件（P046，部分任务 2/4）
仅支持 SMA Energy Meter（电网/PV测量）和 Sunny Home Manager 2.0 的 0x6069 Meter UDP Telegram。免费任务。**不支持 SMA hybrid/inverter Speedwire 的主动读取/登录**（另两项仍待办），不访问 SMA cloud、不发送广播扫描/查询/控制/凭据。也不等价现有 Modbus/HA。
## 安装
Go 1.22+：go build -trimpath -o /tmp/sma-speedwire-local .；docker build -t sma-speedwire-local:local .。正式镜像未发布。示例签名目录需使用实际镜像 ID/架构；官方 Agent 安装。
- 管理员仅允许明确授权 SMA 源 IPv4（SMA_SPEEDWIRE_ALLOWED_CIDRS 精确 /32），指定实际隔离网络接口 SMA_SPEEDWIRE_INTERFACE（例 eth0）；设备与监听者必须在同一授权 multicast 可达 L2/VLAN，UDP group 239.12.255.254:9522，网络允许正确 IGMP。没有把用户真实物理网桥映射进测试，若隔离 Agent 网络不能收到真实外部 multicast，请由管理员独立验证网络支持，不得放开全网或伪称通过。
- 租户服务访问填写设备授权 source_ip、已知 SUSy-ID 与 serial（从设备管理界面获得，不进行扫描/枚举）、usage grid 或 pv、采样/等待秒数。示例为合成编号。接收实际匹配 IP/SUSy/serial 的有效 Telegram 才显示可绑定设备；稳定外部设备号/remote_id 为 SUSy-ID+serial 哈希，平台 namespaced number 独立，原始序列不回传至发现结果。只配置一个物理电表的正确朝向，PV 使用反向符号。
## 字段
- power_import_w、power_export_w：正向/反向 OBIS 1/2.4.0 (0.1W→W)，power_w 为 grid import−export 或已确认 PV 反向。
- energy_import_kwh、energy_export_kwh：1/2.8.0，Ws÷3,600,000，两个都存在才发布，缺项不伪造零。
- 可选三相功率（需正负对齐）、电流 mA÷1000 A、电压 mV÷1000 V。meter_ticker_ms：原始设备 32 位毫秒计数，允许 overflow，不是 Unix 时间，observed_at 为接收时间。
## 安全及限制
仅加入固定 multicast 组（系统 IGMP 成员加入，不是 SMA 应用查询）；无应用发送、主动发现、登录或控制。严格 4KiB datagram、0x6069 tag/长度/end、重复 OBIS/未知宽度拒绝；过滤授权源 IP+SUSy+serial，不保留未订阅设备数据；短时间内拒绝重复/逆序 ticker（120s 后允许设备重启），并处理 32-bit 回绕。该原生仪表流无加密/认证，不冒称能防同网伪造；须受控网络。超时离线、恢复在线、取消绑定取消订阅，实际平台及物理机型均待验收。

## 1.0.1 stock installer compatibility test-only candidate
Exact licensed baseline 714ef7373ab1f76bc637d177d4a41101f5d1cbba; no production Go source changes. Required operator-approved SMA_SPEEDWIRE_ALLOWED_CIDRS without defaults; /0 rejected; image UID:GID 65534:65534. Only unique test-only candidate tag. No approved main/tag, marketplace submission or production signing changed. Explicit operator multicast interface required, no fixed default. Passive Energy Meter/SHM only (2/4); no active inverter control.
