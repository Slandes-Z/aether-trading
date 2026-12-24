# AETHER-V10 Beta 2 验收记录

2026-12-24 · `v10.0.0-beta.2` · 公开源码预发布

**离线工程验收通过 16/16，固定窗口历史验收通过 39/41。** 滚动优化落后于冻结初值 2.91 个百分点。动态品种没有同口径历史数据，默认仅观察。本次未连接私有账户，未发送真实订单。结果不代表实盘表现或未来收益。

## 从干净的 Git 工作区开始

使用仓库自带的暂停模板和公开初始参数，无需交易凭据。构建和测试需要 Node、Rust、Go 与 Python 3，详见[安装指南](SETUP_AND_OKX_KEY_GUIDE.md)。

```bash
npm ci --ignore-scripts --no-audit --no-fund
npm run build
npm test
npm run verify:offline
```

| 检查 | 覆盖范围 |
|---|---|
| 构建与自动化测试 | Rust 内核、Go 守护进程和 CLI，Node 发布与数据检查 |
| 离线验收 | 模拟执行、拆单止损、熔断、对账、暂停模板、动态开仓默认关闭和风控哈希 |
| 动态合约 | 缺失的规格、失效的目录、空名单和过期名单不能授权开仓。缺少 K 线时其余合约的波动率仍与各自合约对应 |
| 模拟委托 | 微小报价精度、撤单失败、部分成交、保护数量不足、平仓未确认与未知订单阻止重试 |
| Go 补充检查 | 在 `go-gateway` 执行 `go vet ./...` 和 `go test -race -count=1 ./...` |

本地验证使用 macOS arm64、Node 26、Go 1.27 和 Rust 1.99。Linux 和 macOS 的自动构建结果见 [GitHub Actions](https://github.com/Slandes-Z/aether-trading/actions/workflows/ci.yml)。持续集成仅执行离线检查，完整历史验收需要另行准备行情。

风控底线 SHA-256 为 `0556452dab9cab0b6a0e6a2993675950b6a4b5caa1cb4ab6703ce1f9833b2670`。本版加入动态品种的流动性和名单上限。升级需一并更新风控清单、内核、守护进程及 CLI，原有仓位风险上限和回测通过标准保持不变。

## 同一批公开行情上的版本对照

使用原先从 OKX 公开接口获取并保存的 96 个文件。两版均重新执行回放，未复用旧报告。窗口为 UTC 2026-06-22 00:00 至 2026-12-19 00:00，共 180 天、4,320 小时，仅覆盖核心 24 个品种。

| 版本 | 冻结初值净收益 | 滚动净收益 | 滚动最大回撤 | 滚动 PF | 滚动成交 | 完整验收 |
|---|---:|---:|---:|---:|---:|---:|
| [上版公开主分支](https://github.com/Slandes-Z/aether-trading/tree/3654a0bf5e7147df76037ea2e1b29c7617a2a0cb) | +37.67% | +34.76% | 14.38% | 1.385 | 213 | 39/41 |
| Beta 2 | +37.67% | +34.76% | 14.38% | 1.385 | 213 | 39/41 |

两项失败来自同一个未达标条件。滚动结果没有达到[需求第 4 节](V10_REQUIREMENTS.md)规定的冻结初值，因此 `EVO_ROLLING_GE_FROZEN_INITIAL` 失败，汇总检查 `BT_FRESH_REPLAY` 随之失败。`npm run verify` 保留退出码 1。

### 复核方法

在新克隆中完成构建后，可使用以下命令准备公开数据。已有相同历史文件的用户可从第二条命令开始。

```bash
npm run history -- --end 2026-12-19T00:00:00Z
npm run history -- --check
npm run verify
```

- 本次 `data/history/v10/manifest.json` 的 SHA-256 为 `b2b46be31a990fa142a7f321cc42bbf345ae07e39658eee35a82330792221734`。公开仓库不含行情文件。固定结束时间无法保证日后下载的内容完全相同。请保存原始文件及清单用于对照。
- 使用单边手续费 0.05%、滑点 3 个基点、价差 3 个基点和 8 小时资金费模型。缺失的资金费率按零估算。回测假设暂停满 36 小时后已完成复查，实际网关需要人工确认。
- 历史回放无法验证动态名单、新闻时序、真实交易所的撮合或保护单延迟。模拟委托使用本地替身。遇到未确认的交易结果，按[人工核对步骤](AI_AGENT_GUIDE.md#5-暂停和紧急处置)处理。

[上次验收记录](https://github.com/Slandes-Z/aether-trading/blob/3654a0bf5e7147df76037ea2e1b29c7617a2a0cb/docs/V10_ACCEPTANCE_REPORT.md) · [更新记录](../CHANGELOG.md)
