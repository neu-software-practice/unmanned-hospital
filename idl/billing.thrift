include "base.thrift"
include "pharmacy.thrift"
namespace go billing

struct CreateAndSettleOrderReq {
    1: string prescription_id       // RX_xxx
    2: string session_id            // SES_xxx（防超时重试双扣）
    3: string patient_id
    4: list<pharmacy.DispenseItem> items
    5: i64 total_amount_cents
}

struct PayOrderReq {
    1: string order_no
    2: string patient_id
    3: string channel               // "mockpay" / "alipay" / "wxpay"
    4: bool use_balance             // true=优先抵扣预存余额+差额走三方；false=不动预存直接全额三方付
}

struct OrderResp {
    1: base.BaseResp base
    2: string order_no
    3: string prescription_id
    4: string session_id
    5: i64 total_amount_cents
    6: i64 balance_paid_cents
    7: i64 channel_paid_cents
    8: i64 current_balance_cents
    9: string status                // UNPAID / PAYING / PAID / PICKED_UP / DISPENSE_PENDING / REFUNDING / REFUNDED / FAILED
    10: string channel
    11: string channel_trade_no
    12: string pickup_code
    13: i64 paid_at_ms
}

struct OrderSummary {
    1: string order_no
    2: string prescription_id
    3: string session_id
    4: i64 total_amount_cents
    5: i64 balance_paid_cents
    6: i64 channel_paid_cents
    7: string status                // 同 OrderResp.status
    8: string channel
    9: string channel_trade_no
    10: string pickup_code
    11: i64 paid_at_ms
    12: i64 created_at_ms
}

struct ListOrdersReq {
    1: string patient_id            // 仅由网关注入 JWT sub，不接受客户端指定
    2: i32 limit                    // 0 默认 20；超过 100 按 100 处理
    3: i32 offset                   // 必须 >= 0
    4: string status                // 空=全部；否则为 OrderResp.status 中的状态值
}

struct ListOrdersResp {
    1: base.BaseResp base
    2: list<OrderSummary> orders     // 按下单时间倒序、单号倒序
    3: i64 current_balance_cents     // 当前钱包余额，便于一次刷新列表与余额
}

struct GetOrderReq {
    1: string order_no
    2: string patient_id
}

struct RefundOrderReq {
    1: string order_no
    2: string patient_id
    3: string reason
}

struct PickupOrderReq {
    1: string order_no
    2: string patient_id
    3: string pickup_code
}

struct LedgerItem {
    1: string ledger_id
    2: string change_type           // RECHARGE / ORDER_PAY / ORDER_PAY_ROLLBACK / ORDER_REFUND / BALANCE_WITHDRAW
    3: i64 delta_cents
    4: i64 balance_after_cents
    5: string related_order_no
    6: string remark
    7: i64 created_at_ms
}

struct GetAccountReq {
    1: string patient_id
    2: i32 ledger_limit
}

struct AccountResp {
    1: base.BaseResp base
    2: string patient_id
    3: i64 balance_cents
    4: bool auto_deduct
    5: list<LedgerItem> recent_ledgers
}

struct RechargeAccountReq {
    1: string patient_id
    2: string request_id
    3: i64 amount_cents
    4: string channel
}

struct WithdrawAccountReq {
    1: string patient_id
    2: string request_id
    3: i64 amount_cents             // 0=一键全部退清；>0 退指定金额
}

struct UpdateAccountSettingsReq {
    1: string patient_id
    2: bool auto_deduct
}

service BillingService {
    OrderResp CreateAndSettleOrder(1: CreateAndSettleOrderReq req)
    OrderResp PayOrder(1: PayOrderReq req)
    OrderResp GetOrder(1: GetOrderReq req)
    OrderResp RefundOrder(1: RefundOrderReq req)
    OrderResp PickupOrder(1: PickupOrderReq req)
    AccountResp GetAccount(1: GetAccountReq req)
    AccountResp RechargeAccount(1: RechargeAccountReq req)
    AccountResp WithdrawAccount(1: WithdrawAccountReq req)
    AccountResp UpdateAccountSettings(1: UpdateAccountSettingsReq req)
    ListOrdersResp ListOrders(1: ListOrdersReq req)
}
