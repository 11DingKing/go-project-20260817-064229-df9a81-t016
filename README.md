# 供应链转型扶持资金协同管理平台

面向汽车产业电动化转型供应链企业的扶持资金协同管理 Go 后端服务，覆盖企业申报、专家评审、主管部门复核立项、财政拨付与监管追溯的全流程协作。

## 用途

- **转型企业**：提交电池及零部件改造项目申报，附产能与就业承诺
- **评审专家**：对申报项目独立评分并出具意见
- **主管部门**：复核立项，核定单企额度
- **财政部门**：在资金池余额内执行拨付
- **监管方**：通过操作日志追溯资金流向与就业承诺履约情况

## 核心规则

- 同一企业同一项目不得重复申报（已撤销或已驳回的除外）
- 专项池总额与单企上限在每次立项时实时校验，使用预留机制防止超拨
- 申报设固定开放窗口，逾期或材料不全自动退回，修正后可重提
- 支持多企业窗口期并发提交、多名专家并行评审
- 所有对项目状态或额度记录的并发修改通过互斥事务序列化，以最后校验为准
- 拨付失败（账户变更等）时原路回滚预留额度并生成待重试任务
- 全程保留操作日志供监管方追溯

## 启动方式

```bash
# 直接运行
go run ./cmd/server

# 自定义配置
PORT=52289 DATA_FILE=/tmp/data.json FUND_POOL_TOTAL=10000000000 FUND_POOL_CAP=500000000 go run ./cmd/server
```

默认监听端口 `52289`。

## 主要接口

| 方法 | 路径 | 说明 | 角色 |
|------|------|------|------|
| POST | `/api/applications` | 提交申报 | 企业 |
| GET | `/api/applications` | 查询申报列表 | 全部 |
| GET | `/api/applications/{id}` | 查询申报详情 | 全部 |
| POST | `/api/applications/{id}/withdraw` | 撤回申报 | 企业 |
| PUT | `/api/applications/{id}/account` | 更新拨付账户 | 企业 |
| POST | `/api/applications/{id}/reviews` | 提交评审意见 | 专家 |
| GET | `/api/applications/{id}/reviews` | 查看评审意见 | 全部 |
| POST | `/api/applications/{id}/approve` | 复核立项 | 主管部门 |
| POST | `/api/applications/{id}/reject` | 驳回申报 | 主管部门 |
| POST | `/api/applications/{id}/allocate` | 执行拨付 | 财政 |
| GET | `/api/allocations/pending` | 待重试拨付列表 | 财政 |
| POST | `/api/allocations/{id}/retry` | 重试拨付 | 财政 |
| GET | `/api/fund-pool` | 资金池状态 | 全部 |
| PUT | `/api/fund-pool` | 配置资金池 | 管理员 |
| POST | `/api/windows` | 创建申报窗口 | 管理员 |
| GET | `/api/windows/active` | 当前窗口 | 全部 |
| GET | `/api/logs` | 操作日志 | 监管方 |
| GET | `/api/health` | 健康检查 | 全部 |

### 申报示例

```bash
curl -X POST http://localhost:52289/api/applications \
  -H "Content-Type: application/json" \
  -H "X-Actor-ID: ENT-001" \
  -H "X-Actor-Role: enterprise" \
  -d '{
    "enterprise_id": "ENT-001",
    "project_name": "动力电池产线改造",
    "project_type": "battery",
    "description": "新增一条GWh级电池产线",
    "requested_amount": 500000000,
    "capacity_commit": 2000,
    "employment_commit": 80,
    "materials": [
      {"type": "project_plan", "content": "..."},
      {"type": "capacity_proof", "content": "..."},
      {"type": "employment_commitment", "content": "..."},
      {"type": "financial_statement", "content": "..."}
    ],
    "account": {
      "bank_name": "工商银行",
      "account_no": "6222000112345678901",
      "account_name": "XX新能源科技有限公司"
    }
  }'
```

## 输入输出

- 所有金额单位为分（1 元 = 100 分）
- 时间格式：RFC3339
- 响应格式：JSON
- 状态码：200 成功、201 创建、400 输入错误、404 未找到、409 状态冲突、422 业务校验失败

## 测试方法

```bash
go test -timeout=120s -count=1 ./...
```

测试覆盖正常路径、错误路径、状态迁移、并发提交/评审/立项、拨付失败恢复等场景，不依赖外部服务。

## Docker 部署

```bash
# 构建镜像
docker build -t supplyfund .

# 运行容器
docker run -p 52289:52289 supplyfund

# 持久化数据
docker run -p 52289:52289 -e DATA_FILE=/data/state.json -v fund-data:/data supplyfund

# 多架构构建（amd64 + arm64）
docker buildx build --platform linux/amd64,linux/arm64 -t supplyfund .
```

## 配置项

| 环境变量 | 默认值 | 说明 |
|----------|--------|------|
| `PORT` | 52289 | 监听端口 |
| `DATA_FILE` | （空） | 数据持久化文件路径 |
| `FUND_POOL_TOTAL` | 10000000000 | 资金池总额（分） |
| `FUND_POOL_CAP` | 500000000 | 单企上限（分） |
| `WINDOW_DURATION_HOURS` | 720 | 窗口持续时间（小时） |

## 项目结构

```
cmd/server/          — 服务入口
internal/domain/     — 领域模型与状态机
internal/store/      — 内存存储 + 文件持久化 + 事务
internal/service/    — 业务编排（申报/评审/立项/拨付）
internal/transport/  — HTTP 接口层
internal/background/ — 后台重试任务
```
