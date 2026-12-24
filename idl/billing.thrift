include "base.thrift"
include "pharmacy.thrift"
namespace go billing

struct OrderItem {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
    5: i64 unit_price_cents
    6: string dosage
    7: string frequency
    8: string duration
}

struct CreateAndSettleOrderReq {
    1: string prescription_id       // RX_xxx
    2: string session_id            // 线上 SES_xxx 或线下 ENC_xxx（防超时重试双扣）
    3: string patient_id
    4: list<pharmacy.DispenseItem> items
    5: i64 total_amount_cents
    6: optional list<OrderItem> item_details // 与 items 顺序、药品和盒数一致的签发快照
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
    14: string source                // ONLINE / OUTPATIENT
    15: i64 created_at_ms
    16: list<OrderItem> items        // 历史无快照订单只有 drug_id 和 boxes，其他字段为空串或 0
}

struct ListOrdersReq {
    1: string patient_id
    2: i32 limit                     // 0 默认 20，最大 100
    3: i32 offset
    4: string session_id             // 为空时查询本人的全部订单
}

struct ListOrdersResp {
    1: base.BaseResp base
    2: list<OrderResp> orders
    3: i64 total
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
    ListOrdersResp ListOrders(1: ListOrdersReq req)
    OrderResp RefundOrder(1: RefundOrderReq req)
    OrderResp PickupOrder(1: PickupOrderReq req)
    AccountResp GetAccount(1: GetAccountReq req)
    AccountResp RechargeAccount(1: RechargeAccountReq req)
    AccountResp WithdrawAccount(1: WithdrawAccountReq req)
    AccountResp UpdateAccountSettings(1: UpdateAccountSettingsReq req)
}
