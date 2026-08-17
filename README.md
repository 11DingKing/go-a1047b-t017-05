# Arctic Freight Dispatch

旺季北极航线订舱与温敏货物在途保障后端服务。面向承运人货运调度团队，围绕
**订舱单**、**温控货柜批次**、**目的港靠泊计划** 三类核心实体，为货运调度主管、
冷危货物操作员、舱位规划员提供协同作业能力。

服务使用 Go 1.26 实现，默认监听 **55313** 端口，自包含、零外部依赖（仅标准库），
内置内存持久化与后台监控任务，开箱即用。

## 业务规则

| 规则 | 说明 | 实现位置 |
|------|------|----------|
| 一 | 旺季舱位按交付截止日倒推并结合温度敏感等级排序占用 | `domain/booking.PriorityLess` + `service.AllocateCapacity` |
| 二 | 温控货柜监测值超出阈值立即告警并冻结该柜后续作业 | `domain/container.Batch.RecordReading` |
| 三 | 冰区护航窗口未确认前不得锁定目的港靠泊时段 | `domain/berthing.Slot.Lock` |
| 四 | 单船单一靠泊时段作业线数量受码头配额约束 | `domain/berthing.Slot.AddOperationLine` |
| 五 | 改港改期必须重新触发申报与目的港预约且保留原订舱号 | `service.RescheduleService.Reschedule` |

并发与失败恢复：当多个货主在同一时间窗口争抢剩余舱位或靠泊时段时，系统按规则一
排序裁决并加锁，防止重复占用；若冰区护航取消或延误致整段顺延，系统自动回滚已锁定
靠泊时段、按新窗口重排并通知受影响货主。

## 工作流

```
订舱配额校验          储能/电池柜装船温控        冰区护航窗口编排        到港交付改期
Draft ──────────► QuotaChecked ──► Allocated ──► Loaded ──► InTransit ──► Delivered
                                        ▲            │
                                        │            ▼
                                  EscortConfirmed  Rescheduled (保留订舱号, 重新申报+预约)
                                        │
                              护航延误/取消 → 回滚靠泊 → 重排 → 通知货主
```

## 项目结构

```
cmd/server/             程序入口，启动 HTTP 服务与后台监控
internal/domain/        领域层（booking / container / berthing / escort / port）
internal/application/   应用编排层（配额、温控、护航、靠泊、改期服务）
internal/infrastructure/ 持久化（内存 Store）与后台任务（温度监控）
internal/interfaces/    HTTP 接入层（REST API）
```

共 **10 个生产包、15 个生产 Go 文件、6 个测试文件、24 个测试函数**。

## 启动方式

```bash
go run ./cmd/server
```

服务启动后监听 `http://localhost:55313`。

## 主要接口

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/api/bookings` | 创建订舱单（草稿态） |
| GET  | `/api/bookings/{id}` | 查询订舱单 |
| POST | `/api/bookings/{id}/load` | 装船（校验温控柜未冻结） |
| POST | `/api/bookings/{id}/reschedule` | 改港改期（保留订舱号，重新申报+预约） |
| POST | `/api/voyages/{id}/allocate` | 旺季舱位分配（规则一排序） |
| POST | `/api/containers` | 创建温控货柜批次 |
| POST | `/api/containers/{id}/readings` | 记录温度监测值（超阈值告警冻结） |
| POST | `/api/escorts` | 创建冰区护航窗口 |
| POST | `/api/escorts/{id}/confirm` | 确认护航窗口 |
| POST | `/api/escorts/{id}/disrupt` | 护航取消/延误（触发回滚重排） |
| POST | `/api/berths` | 创建靠泊时段 |
| POST | `/api/berths/{id}/lock` | 锁定靠泊时段（需护航已确认，受码头配额约束） |
| GET  | `/health` | 健康检查 |

### 示例：创建订舱单并分配舱位

```bash
# 创建订舱单
curl -s -X POST http://localhost:55313/api/bookings \
  -H 'Content-Type: application/json' \
  -d '{"number":"BK-001","shipper_id":"S1","cargo_type":"battery","sensitivity":3,"volume":4,"delivery_deadline":"2026-12-01T00:00:00Z","voyage_id":"V1","port_code":"ARCTIC-1"}'

# 分配舱位（容量 10 TEU）
curl -s -X POST http://localhost:55313/api/voyages/V1/allocate \
  -H 'Content-Type: application/json' \
  -d '{"capacity":10}'
```

## 测试方法

```bash
go test -timeout=120s -count=1 ./...
```

测试覆盖正常路径、错误路径、状态迁移、并发竞争、取消/冻结行为与失败恢复，不依赖
任何正在运行的外部服务。

## Docker

### 构建镜像

```bash
docker build -t arctic-dispatch:latest .
```

多平台构建（amd64 + arm64）：

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t arctic-dispatch:latest .
```

### 运行容器

```bash
docker run -p 55313:55313 arctic-dispatch:latest
```

容器启动后可通过 `http://localhost:55313/health` 验证服务可用性。
