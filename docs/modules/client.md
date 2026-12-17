# 业务模块 5：患者全链路交互演示端（`cmd/consultcli` / 前端）

> **一句话职责**：面向最终联调与答辩验收的可视化无人就诊终端——只调用网关 `:8080` 的 7 个标准 HTTP JSON 接口，把“预读病历开诊 → 多轮问诊 → 线下检查建议与传报告续诊 → 开方实时缴费当场出取药码 → 新病历自动沉淀”完整直观地跑通。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（仅需阅读 `§5.2 测试患者约定` 与 `§6 ~ §8 外部 HTTP 与错误码`）
> **工作量建议**：纯 HTTP 客户端交互与展示层，**工作量最轻**。

---

## 1. 职责边界

- **代码目录**：`cmd/consultcli/`（交互式命令行终端，或独立 Web 前端目录）。
- **零后端耦合**：完全不接触 Thrift、Kitex、MySQL、Redis、Kafka，只发标准 HTTP JSON 请求。

---

## 2. 网关通信通用规范（`:8080`）

1. **请求头**：
   - `Content-Type: application/json`
   - `X-Patient-Id: <patient_id>`（预置可一键切换：`P10001` 青霉素过敏老患者、`P10002` 普通患者、`P99999` 全新首诊患者）
2. **统一响应结构**（JSON `snake_case`）：
   ```json
   {
     "code": 0,
     "msg": "ok",
     "request_id": "req_7f8a9b0c1d2e",
     "data": {}
   }
   ```

---

## 3. 对接的 7 个患者侧 HTTP 接口与交互渲染

| 步骤 | 方法与路径 | 请求 JSON 示例 | 前端 / CLI 渲染动作 |
|---|---|---|---|
| **1. 开诊** | `POST /v1/consult/sessions` | `{"chief_complaint":"发烧两天嗓子疼","initial_exams":[]}` | 记录返回的 `session_id`，按 `action_kind` 展示 AI 首轮回复 |
| **2. 对话** | `POST /v1/consult/sessions/:id/chat` | `{"message":"最高38.8度，吞咽很痛"}` | · `ASK`：展示追问等待输入<br>· `ADVISE_EXAM`：高亮渲染**线下检查建议单**（`exam_advice`），引导进入传报告入口<br>· `PRESCRIBE`：渲染**电子处方单**（药品规格、盒数、用法、总价与 `pay_order_no`），弹出“立即缴费”操作<br>· `ADVICE_ONLY` / `EMERGENCY`：展示诊断医嘱并结束会话 |
| **3. 传检查单** | `POST /v1/consult/sessions/:id/exam-results` | `{"exam_results":[{"exam_name":"血常规","summary":"WBC 14.2 偏高，中性粒细胞85%","reported_at":"2026-12-17"}]}` | 唤醒挂起会话（或诊中补充报告），继续根据新返回的 `action_kind` 推进 |
| **4. 缴费领码** | `POST /v1/billing/orders/:order_no/pay` | `{"channel":"mockpay"}` | 成功后醒目框出**自动化取药码 `pickup_code`（如 `PICK-8A9K2M`）** |
| **5. 查缴费单** | `GET /v1/billing/orders/:order_no` | — | 展示支付状态、金额、渠道流水号与取药码 |
| **6. 查就诊详情** | `GET /v1/consult/sessions/:id` | — | 展示完整归档聊天记录、处方/检查建议与取药码（注：刚结束会话可延迟 200ms 查询以适配异步归档） |
| **7. 查我的病历** | `GET /v1/records/me?limit=20&offset=0` | — | 展示历史就诊列表，验证刚完成的诊断已自动入档 |

---

## 4. 核心业务错误码友好交互映射

| `code` | 场景说明 | 终端必须展示的交互提示 |
|---:|---|---|
| `40901` | 连点并发冲突 | “请求处理中，请勿重复提交” |
| `40902` | 付款瞬间最后库存售罄（后端已自动退款） | “手慢一步，药品刚售罄！系统已为您自动原路退款（订单状态：`REFUNDED`）” |
| `42901` | 触发网关限流或慢池舱壁保护 | “当前就诊人数较多，请稍后再试” |
| `50301` | 药房/会话缓存熔断（`data.fsm_state == "S_BUSY"`） | “药房系统维护繁忙，您的问诊进度已保留，请稍后重发刚才的消息” |
| `50401` | 上游超时（尤其缴费发药超时） | 若在支付环节遇到，提示“网络超时，请再次点击支付确认（不会重复扣款）” |

---

## 5. 答辩标准演示剧本（建议 CLI 内置一键/引导模式）

1. **演示线 A（完整闭环）**：以 `P10001`（自带青霉素过敏史）登录开诊 → AI 预读病历知道其青霉素过敏 → 建议做血常规（挂起 `S_WAIT_EXAM`）→ 输入血常规异常指标唤醒续诊 → AI 避开阿莫西林改开非青霉素类合规处方 → 一键支付当场打出取药码 `PICK-xxxxxx` → 打开 `GET /v1/records/me` 看到本次诊断已归档。
2. **演示线 B（仅医嘱分支）**：以 `P10002` 输入轻微普通着凉症状 → 多轮沟通后 AI 判断无需用药，走 `ADVICE_ONLY` 直接给出居家护理医嘱完结。
