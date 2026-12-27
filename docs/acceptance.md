# P046 部分验收记录（2/4）
- 精确 EVCC 458a0261dd771587cf944ce4dc2971eade9f9942 templates/definition/meter/sma-energymeter.yaml、sma-homemanager.yaml 同被动 meter；sma-hybrid-speedwire.yaml、sma-inverter-speedwire.yaml 需要主动用户密码会话，**后两项未开发未验收**。不冒称 4/4。
- GitHub public org SMA及Speedwire search 0，open Speedwire PR 0；公开市场可见20条无 matching。Mac 离线，私有/本机仓库及待审核项目最终查重尚待恢复，先不新建 GitHub。
- SMA 官方 EMETER-Protocol-TI-en-10 https://cdn.sma.de/fileadmin/content/www.developer.sma.de/docs/EMETER-Protokoll-TI-en-10.pdf（UDP9522，0x6069，SUSy+serial，OBIS，0.1W、Ws、mA、mV）及 https://manuals.sma.de/HM-20/en-US/1040837899.html （网络/IGMP），Sunny v0.17.2-0.20261125173945-8e6cafb06be9 固定 commit 8e6cafb06be9b338542f0ca09e463b6d32f4587d 确认 239.12.255.254:9522 与字段倍率；无驱动源码复制/链接。
- 独立人工 Speedwire frame：真实 big endian 长度/协议/tag/OBIS，倍率、负/真零、PV朝向、拒绝未知协议和缺字段，真实 loopback UDP exact source+serial 过滤、ticker重复/逆序/回绕；实际 multicast CI 待执行。SDK health/form/discovery、原始设备号与 platform namespace 区分、控制拒绝；模拟真实管理接口认证、设备 token 改变、故障恢复解绑。
- 云端实际 MQTT TCP fixture 解码 Paho CONNECT username, QoS1 PUBLISH/PUBACK 并校验功率/电量/零电流和 online，Mosquitto 无则明确 skip。全 Go、竞态、静态测试。
- 真正 ThingsPanel 平台安装/绑定/在线历史、实际设备/固件/L2网络未验收、镜像/市场未发布。只可将 passive 2 profiles 标记代码+模拟完成。

## Mac 恢复后的真实查重（2026-12-28）
原任务清单 P046 的 4 项来源与仓名、免费策略核实一致。仅实现 SMA Energy Meter 和 Sunny Home Manager 2.0 的被动 0x6069 数据，主动 hybrid/inverter 2/4 未开发。GitHub 已认证仓清单、exact repo、Speedwire 相关 repo/PR 查询无同名及重复；原仓 thingspanel-connector-sma-monitoring 是 OAuth client-credentials 云端 Monitoring API 商业候选，与本地被动 Telegram 不重复。公开市场关键词无匹配；本机项目目录恢复前无同名。Bundle SHA256 已核验，原始 f6017a92 平台脚手架切换到本机 checkout，Go test/vet 通过；真实平台尚未验收。
