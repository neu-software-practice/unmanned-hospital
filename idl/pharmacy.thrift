include "base.thrift"
namespace go pharmacy

struct DrugSpecInfo {
    1: i64 drug_id
    2: string name                  // 标准通用名，如 "阿莫西林胶囊"
    3: string spec                  // 每盒规格，如 "0.25g*24粒/盒"
    4: i64 unit_price_cents         // 单盒价格（分）
    5: i32 stock                    // 当前可售盒数
    6: i32 status                   // 1=可售, 0=停售
}

struct QueryDrugSpecsReq {
    1: list<string> drug_names      // 最多 20 个标准通用名或搜索词
    2: optional bool fuzzy          // 仅选药搜索启用，省略时按完整通用名精确匹配
}

struct QueryDrugSpecsResp {
    1: base.BaseResp base           // Redis不可用/未预热必须返回 code=50301
    2: list<DrugSpecInfo> drugs     // 凡命中 name_idx 的记录（含 stock==0 或 status==0）均原样返回
}

struct DispenseItem {
    1: i64 drug_id
    2: i32 boxes                    // 购买盒数 >= 1
}

struct DispenseOrderItem {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
    5: i64 unit_price_cents
    6: string dosage
    7: string frequency
    8: string duration
}

struct DispenseDrugsReq {
    1: string order_no              // 必填非空，幂等键（事务首句先 INSERT dispense_orders 抢唯一键锁）
    2: string prescription_id       // 必填非空
    3: list<DispenseItem> items     // 非空无重复 drug_id；按 drug_id ASC 排序扣减防死锁
    4: optional string source       // ONLINE / OUTPATIENT / INPATIENT；省略按 ONLINE 处理
    5: optional i64 paid_at_ms      // 付款时间戳（毫秒）；省略或 <=0 按发药时间处理
    6: optional list<DispenseOrderItem> item_details // 可选处方快照，省略时由药房在发药事务内回填药名与规格
}

struct DispenseDrugsResp {
    1: base.BaseResp base           // 库存不足返 40902；停售/不存在/参数非法返 40001
    2: string pickup_code           // 如 "PICK-8A9K2M"（初始状态 READY）
}

struct CancelDispenseReq {
    1: string order_no              // 幂等键（已 CANCELLED 重入返 code=0）
}

struct CancelDispenseResp {
    1: base.BaseResp base           // 不存在返 40401；已取药 PICKED_UP 返 40001 禁退
}

struct ConfirmPickupReq {
    1: string order_no
    2: string pickup_code
}

struct ConfirmPickupResp {
    1: base.BaseResp base           // 已 PICKED_UP 重入幂等返 code=0；已 CANCELLED 返 40001
    2: list<DispenseItem> items
}

struct UpdateDrugStockReq {
    1: i64 drug_id
    2: i32 stock
    3: i32 status
    4: optional i64 data_version     // 医生库存管理必填，版本不符返 40901；原管理接口省略时保留兼容行为
}

struct UpdateDrugStockResp {
    1: base.BaseResp base           // drug_id 不存在返 40401
    2: i64 data_version
}

struct AdminDrugInfo {
    1: i64 drug_id
    2: string name
    3: string spec
    4: i64 unit_price_cents
    5: i32 stock
    6: i32 status                   // 1=可售, 0=停售
    7: i64 data_version
    8: i64 updated_at_ms
}

struct ListDrugsReq {
    1: i32 limit                    // 0 默认 20；超过 100 按 100 处理
    2: i32 offset                   // 必须 >= 0
}

struct ListDrugsResp {
    1: base.BaseResp base
    2: list<AdminDrugInfo> drugs     // 直查 MySQL，按 drug_id 升序；仅供管理端展示
}

struct CreateDrugReq {
    1: i64 drug_id                   // 可选：0 自动分配 MAX(drug_id)+1；>0 指定编号
    2: string name                   // 必填，标准通用名，全库唯一
    3: string spec                   // 必填，规格描述
    4: i64 unit_price_cents          // 必填，单盒价格（人民币分 > 0）
    5: i32 stock                     // 初始库存 >= 0
    6: i32 status                    // 1=可售, 0=停售
}

struct CreateDrugResp {
    1: base.BaseResp base            // 名称或编号冲突返 40901；参数非法返 40001
    2: AdminDrugInfo drug
}

struct UpdateDrugReq {
    1: i64 drug_id                   // 路径参数 > 0
    2: optional string name          // 可选，修改名称时通过 Lua CAS 原子清理旧 name_idx
    3: optional string spec          // 可选，非空规格
    4: optional i64 unit_price_cents // 可选，> 0
    5: optional i32 stock            // 可选，>= 0
    6: optional i32 status           // 可选，0 或 1
    7: optional i64 data_version     // 可选乐观锁版本号，不符返 40901
}

struct UpdateDrugResp {
    1: base.BaseResp base            // 不存在返 40401；重名或版本冲突返 40901
    2: AdminDrugInfo drug
}

struct RedeemPickupReq {
    1: string pickup_code
    2: bool confirm                  // false 仅预览，true 确认取药
    3: optional string order_no      // 药房人工核销须同时核对订单号与取药码，重复核销返 40901
}

struct PickupItem {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
}

struct RedeemPickupResp {
    1: base.BaseResp base
    2: string status                 // READY / PICKED_UP
    3: list<PickupItem> items        // 仅含分发所需药品信息
    4: string order_no               // 对应总账订单号，供网关异步同步 billing 总账状态
    5: bool newly_picked             // true=本次请求完成了 READY->PICKED_UP 转换
}

struct ListPickupQueueReq {
    1: i32 limit                     // 0 默认 20，最多 100
    2: i32 offset                    // 从 0 开始
}

struct PickupQueueEntry {
    1: string order_no
    2: string source                 // ONLINE / OUTPATIENT；INPATIENT 不进患者取药队列
    3: i64 paid_at_ms
    4: list<DispenseOrderItem> items
}

struct ListPickupQueueResp {
    1: base.BaseResp base
    2: list<PickupQueueEntry> items  // 仅 READY，按付款时间、单号升序，禁止含取药码及患者标识
    3: i64 total
}

struct TriggerWarmupReq {}

struct TriggerWarmupResp {
    1: base.BaseResp base
    2: i32 loaded_count
}

service PharmacyService {
    QueryDrugSpecsResp QueryDrugSpecs(1: QueryDrugSpecsReq req)
    DispenseDrugsResp DispenseDrugs(1: DispenseDrugsReq req)
    CancelDispenseResp CancelDispense(1: CancelDispenseReq req)
    ConfirmPickupResp ConfirmPickup(1: ConfirmPickupReq req)
    RedeemPickupResp RedeemPickup(1: RedeemPickupReq req)
    ListPickupQueueResp ListPickupQueue(1: ListPickupQueueReq req)
    UpdateDrugStockResp UpdateDrugStock(1: UpdateDrugStockReq req)
    TriggerWarmupResp TriggerWarmup(1: TriggerWarmupReq req)
    ListDrugsResp ListDrugs(1: ListDrugsReq req)
    CreateDrugResp CreateDrug(1: CreateDrugReq req)
    UpdateDrugResp UpdateDrug(1: UpdateDrugReq req)
}
