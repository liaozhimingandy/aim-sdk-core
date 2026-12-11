# AIM V1 风险登记册（AIM_V1_RISK_REGISTER）

- 更新时间：2026-12-11
- 基线：SDK `27ccdeb2`（v0.1.0），Server `ae7fae40`（v0.1.0）
- 等级：P0 = 阻断系统测试；P1 = 影响业务正确性；P2 = 影响可运维性；P3 = 记录项

## 一、Seq 与消息可靠性

| ID | 风险 | 等级 | 证据 | 状态 |
|---|---|---|---|---|
| SQ-01 | Redis 值回退（旧备份/主从落后切换/AOF 丢写）导致 `CURR` 落后，直接复用已用 Seq | **P0** | `pkg/common/storage/cache/redis/seq_conversation.go:379-389` 状态 0 不做 Mongo 比对 | OPEN |
| SQ-02 | Kafka toRedis 重放窗口：写缓存后、`SetSeq` 前崩溃 → 幂等 seq=0 → 二次分配 | **P0** | `pkg/common/storage/controller/msg_transfer.go:302-311` | OPEN |
| SQ-03 | Mongo 快照回退 + 进程重启：`knownMax` 内存态丢失，`persisted` 同步回退，防线失效 | P1 | `mgo/seq_conversation.go:95-116, 200-257` | OPEN |
| SQ-04 | `conversation.max_seq` 长期为 0，未随消息同步 | P1 | `conversation` 文档实测 `max_seq=0`，`seq` 文档 102 | OPEN |
| SQ-05 | toMongo 毒消息（`seq is invalid`）直接跳过并提交 offset，可能丢失消息 | P1 | `online_msg_to_mongo_handler.go:61-63, 89-93` | OPEN |
| SQ-06 | 无 DLQ/恢复扫描，toMongo 永久失败会阻塞分区 | P1 | `online_msg_to_mongo_handler.go:101-104`；无 DLQ 代码 | OPEN（本轮不修） |

## 二、幂等

| ID | 风险 | 等级 | 证据 | 状态 |
|---|---|---|---|---|
| ID-01 | 命中 RESERVED 直接返回成功：若首次 Kafka 生产失败，消息静默丢失 | **P0** | `send.go:46-56`；占位记录不删除 | OPEN |
| ID-02 | 租约接管改写 serverMsgID，破坏“原 ServerMsgID”语义 | P1 | `msg_idempotency.go:59-85` | OPEN |
| ID-03 | 状态机无 FAILED/清理，RESERVED/SEQ_ASSIGNED 可长期滞留 | P2 | 模型仅三态；无清理任务 | OPEN |
| ID-04 | 消息集合对 `(conv,sender,clientMsgID)` 无唯一约束，重复消息只能靠应用层避免 | P1 | 消息写入按 `doc_id+index`，无 clientMsgID 唯一索引 | OPEN |
| ID-05 | 重复响应不含 Seq（协议无字段），客户端无法据此确认 Seq | P3 | `protocol@v0.0.73-alpha.12/msg.pb.go:388-396` | 设计限制 |

## 三、环境与测试

| ID | 风险 | 等级 | 证据 | 状态 |
|---|---|---|---|---|
| EN-01 | Docker CLI 无响应，容器/Redis/Kafka/MinIO 状态无法核对 | **P0（当前）** | `docker ps/exec/version` 均超时 >45s | OPEN |
| EN-02 | C 盘仅剩 4.6 GB | P2 | `Get-PSDrive` 实测 | OPEN |
| EN-03 | Kafka 分区/offset 无法采集（单监听器 19194，容器内 CLI bootstrap 失败） | P2 | 上轮实测 | OPEN |
| EN-04 | `harness.exe` 预编译硬编码 10102/10101；源码版离线不可构建 | P2 | 上轮记录 | OPEN |
| EN-05 | SDK 无 64 位 CGO 工具链；sqlite 测试受限 | P2 | 上轮构建日志 | OPEN |

## 四、平台与构建

| ID | 风险 | 等级 | 说明 |
|---|---|---|---|
| PL-01 | Android/iOS 无 NDK/Xcode，无法验证 | P1（对平台目标） | NOT_TESTED/BLOCKED |
| PL-02 | WASM 未构建 | P2 | NOT_TESTED |
| PL-03 | SDK 5 包、Server 5 包单测 FAIL，vet 告警 | P2 | 继承缺陷，未修 |
| PL-04 | 模块路径/二进制名仍为 openim | P3 | 品牌化遗留 |

## 五、法律

| ID | 风险 | 等级 | 说明 |
|---|---|---|---|
| LG-01 | SDK 继承 AGPL-3.0，闭源商业分发义务未决策 | P1（法律） | 需人工/法律评估，代码审查无法替代 |

## 六、本轮门禁判定

- **P0 = 2 项（SQ-01、SQ-02）+ 环境 EN-01**：阻断“Seq 门禁通过”的结论。
- 系统测试计划可以提交审批，但**执行前必须**：① 修复/缓解 SQ-01、SQ-02（或书面对风险签字接受）；② 恢复 Docker 控制面并重新盘点环境。
- 幂等 ID-01 属业务正确性 P0 级缺陷，建议与 SQ-02 一并修复后再进入故障注入测试。
