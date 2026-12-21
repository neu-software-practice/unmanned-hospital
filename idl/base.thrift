namespace go base

struct BaseResp {
    1: required i32 code      // 0=成功，非0见第 6 节错误码表
    2: required string msg
}
