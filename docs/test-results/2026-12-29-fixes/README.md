# 患者端最终回归通过记录（2026-12-29）

范围：患者端导航 mock 连通性、类型检查、地点说明重试及地图家具避让修复。本报告记录最终已通过的检查，源码位于配套前端仓库 `yunnao-medical-v2`。

## 修复

1. **导航测试路网与发布数据对齐。** `mock/routing.ts` 取消旧的手写图和缺失入口兜底，使用发布 SQL 导出的完整快照，先注册节点再添加启用的有向边。保留原本的成本计算与测试用寻路接口。新增 `scripts/sync-navigation-mock.mjs` 和 `mock/navigation-graph.json`，不引入运行时跨仓库依赖，正式页面不导入快照。
2. **使用可通行入口作为演示地点终点。** 模型标注中心不一定可步行抵达，使用发布数据中的地点→入口映射。相应测试改为核对发布入口的 ID、楼层和坐标，保留全部地点可达、墙体/家具避障、真实门中心、电梯/楼梯与访问顺序断言。
3. **消除重复 id。** 移除 `{ id: entry, ...room }` 这一错误兜底，不再构造覆盖入口 ID 的伪节点，TS2783 已消除。
4. **地点说明可在失败后恢复。** `usePlaceKnowledge.ts` 分别缓存成功的地点说明、服务时间和地点知识；切换或重新打开地点时仅重试失败请求，全部成功才标记加载完成。保留成功数据与组件卸载保护。新增两个页面行为测试，验证说明请求失败→恢复，以及单一知识类别失败时不重复加载或丢失已成功内容。
5. **修正三楼家具遮挡。** 新路网回归发现三楼装饰病床与已发布的诊疗室→地点入口连线相交。在 `floor-model.ts` 调整病床位置；原有含 0.12 米余量的家具/路线和墙体碰撞检查通过，未放宽断言或改写业务路线。

## 验证

| 检查 | 结果 | 日志 |
| --- | --- | --- |
| 导航及地点说明回归 | 51/51 通过 | navigation-test.txt |
| 患者端类型检查 | 通过，退出码 0 | patient-type.txt |
| 快照独立核对 | 与发布 SQL 完全一致：579 节点、1876 条启用边、122 个地点映射 | snapshot-check.txt |
| Vue 行数 | 204 个组件全部 ≤500 行，最大 500 行 | vue-lines.txt |
| git diff --check | 通过 | 命令检查 |
| 患者端全量测试 | 52 个测试文件、601/601 项通过，退出码 0 | patient-test-retry.txt |
| 患者端 H5 生产构建 | 通过，退出码 0 | patient-build-h5.txt |
| 微信小程序构建 | 通过，退出码 0；产物 dist/dev/mp-weixin | patient-build-weixin.txt |

上述测试、类型检查和构建全部通过。构建仅提示已有的 Browserslist 数据过旧、uni-app 有新版本，不影响构建成功；本轮未升级依赖。

## 复验命令

```powershell
cd C:\D\projects\yunnao-medical-v2\patient-frontend
npm.cmd test -- --maxWorkers=1
npm.cmd run type-check
npm.cmd run build:h5
$env:UNI_OUTPUT_DIR = Join-Path (Get-Location) 'dist/dev/mp-weixin'
npm.cmd run build:mp-weixin
Remove-Item Env:UNI_OUTPUT_DIR
cd ..
node scripts/check-component-lines.mjs
```

验证范围不包含微信真机或真实后端业务全链路验收。
