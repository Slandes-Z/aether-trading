<p align="center">
  <img src="docs/assets/aether.svg" alt="AETHER-V10 · 面向 AI Agent 的量化交易系统" width="100%">
</p>

<h2 align="center">面向 AI Agent 的量化交易系统</h2>

<p align="center">
  在 <strong>Codex</strong>、<strong>Claude Code</strong> 或 <strong>Google Antigravity</strong> 中，用 <code>/goal</code> 检查环境、运行回测、监控交易。
</p>

<p align="center">
  <a href="https://github.com/Slandes-Z/aether-trading/actions/workflows/ci.yml"><img alt="GitHub Actions 离线检查" src="https://github.com/Slandes-Z/aether-trading/actions/workflows/ci.yml/badge.svg?branch=main"></a>
  &nbsp; <a href="https://github.com/Slandes-Z/aether-trading/releases/tag/v10.0.0-beta.2" title="v10.0.0-beta.2"><code>v10 Beta 2</code></a>
  &nbsp; <a href="LICENSE">仅限个人使用</a>
</p>

<p align="center">
  <a href="#用-ai-agent-启动"><strong>无密钥试跑</strong></a> ·
  <a href="docs/AI_AGENT_GUIDE.md">Agent 指南</a> ·
  <a href="#监控看板">看板预览</a> ·
  <a href="#风险提示与免责声明">免责声明</a>
</p>

> [!CAUTION]
> **默认暂停交易。启用实盘后，程序可在无人值守时下单，你可能损失全部投入资金。**
>
> 本项目不提供投资建议、代客交易或收益保证。作者、维护者及贡献者不会替你盯盘、撤单、补止损或平仓，也不承诺赔偿交易损失。请先阅读[风险声明](#风险提示与免责声明)及[许可协议第五至七条](LICENSE)。

**[Beta 2 更新](CHANGELOG.md)** · 扫描原有 24 个品种之外的活跃合约，显示行情异动和相关新闻。动态品种默认仅观察。订单结果不明时，系统会阻止新增风险。[升级步骤](docs/SETUP_AND_OKX_KEY_GUIDE.md#升级到-beta-2) · [订单核对](docs/AI_AGENT_GUIDE.md#5-暂停和紧急处置)

## 用 AI Agent 启动

**首次试跑无需 OKX 账户或 API Key。** [克隆仓库](#1-无密钥试跑)后，在 AI 工具里打开项目根目录。把下面的提示词发到 **AI 对话框**。若客户端没有 `/goal`，去掉前缀即可。

```text
/goal 完成 AETHER-V10 无密钥试跑。
阅读 AGENTS.md 和 docs/AI_AGENT_GUIDE.md，
按指南第 1 节构建和验收。
不读凭据，不查私人账户，不修改交易配置，
不启动实盘，不解除任何暂停。
报告风控哈希、构建和离线验收结果后结束。
```

看到风控校验 `ok: true`、三个程序就绪和 `16/16`，就完成了本地模拟验收。这一步不会启动常驻交易。

下一步可以[用公开行情回测](#2-使用公开行情回测)，或按指南让 AI [只读检查账户](docs/AI_AGENT_GUIDE.md#2-只读检查)和[监控事件](docs/AI_AGENT_GUIDE.md#4-事件巡航)。

## 监控看板

AETHER-V10 在本机展示净值、回撤、风险敞口和交易明细。守护进程运行后访问 [127.0.0.1:3888](http://127.0.0.1:3888/)，可切换米黄、白底和深色主题。

[![深色监控看板，使用合成数据展示净值曲线、风险指标及交易分布](docs/assets/dashboard-simulation.png)](docs/assets/dashboard-simulation.png)

<p align="center"><em>模拟界面 · 图中全部数字均为合成数据，不代表实盘或回测表现。</em></p>

## 系统如何运行

| 组件 | 职责 |
|---|---|
| **AI Agent** | 读取[操作手册](PLAYBOOK_V10.md)，检查环境，执行获准的任务，按事件汇报。启动实盘需要账户本人明确授权。 |
| **Rust 内核** · `v9-kernel` | 分析 24 个核心永续品种和动态候选，识别突破、延续与反转信号，检查仓位风险并滚动优化参数。 |
| **Go 守护进程** · `v9-daemon` | 按流动性和价差筛选动态品种，处理行情与订单，巡检持仓、同步止损、对账记账并提供本地看板。 |
| **命令行** · `v9` | 查询状态、刷新行情、扫描机会和等待事件，供操作者与 AI 调用。 |

**即使关闭 AI 对话，独立运行的守护进程也可能继续交易。** 出现异常时请按[暂停和紧急处置](docs/AI_AGENT_GUIDE.md#5-暂停和紧急处置)处理，并直接在交易所核对持仓及挂单。

<details>
<summary><strong>展开策略、仓位限制、熔断与参数优化细节</strong></summary>

1. **三类机会全覆盖与透明拒绝理由**
   - 默认交易范围包括 24 个核心永续品种（`BTC/ETH/SOL/DOGE`、`XAU/XAG` 及 `QQQ/SPY/NVDA/TSLA/AAPL/MSFT/...` 等 18 个美股映射永续），多空双向对称。
   - 同时识别 **趋势突破（`BREAKOUT`）**、**多周期强势延续（`CONTINUATION`）** 与 **极端洗盘超跌反转（`REVERSAL`）**；每次扫盘输出全部候选排名及未开仓的具体原因（`skipReason`）。
2. **双层风险检查与四步仓位计算**
   - **主约束（权益风险）**：常规单笔止损亏损 `<= 3.0%` 权益（默认 `2.0%–2.2%`），高把握 A+ 机会 `<= 4.5%`。
   - **辅约束（单笔保证金亏损）**：单笔止损亏损 `<= 该笔保证金的 20%`，按“结构定止损距离 → 风险倒推名义价值 → 在 `1x–5x` 逐仓与强平安全比 `>= 2.2x` 下自动选杠杆 → 校验组合额度”固定顺序求解（窄止损自动 `5x`，宽止损自动降为 `2x–4x`）。
   - **组合上限与分级熔断**：同时持仓 `<= 6`（加密 `<= 2`、美股 `<= 4`、贵金属 `<= 2`），总保证金 `<= 70%`，总敞口风险 `<= 12%`，加密同向 `<= 9%`；内置 `8% / 12% / 15% / 20%` 四档回撤降档与全平锁死，以及 `36h` 内连续 `2` 笔止损自动暂停熔断。
   - 核心风控边界固化于 [scripts/immutable_floors.mjs](scripts/immutable_floors.mjs)，每次内核与网关调用前强制校验 SHA-256。
3. **零中途减仓 + 多子单止损同步 + 主动认错离场**
   - 盈利单严禁中途部分止盈减仓，`100%` 全仓通过单调上移止损（保本 `BE+` → 分级锁利 → 小时 ATR 吊灯与 MFE 回吐护盾 + 美股收盘前保护）吃完整波段；遇到多张拆分子单持仓时自动同步更新全部止损子单。
   - 入场后若关键结构跌破、核心信号大幅反转或持仓超过 `N` 根 4H K 线停滞不前，主动 `100%` 平仓认错，不盲目死扛到底。
4. **每 4H / 每日 / 状态切换高频因果自进化**
   - 每根 `4H` 收盘滚动优化、每日 `00:00 UTC` 全量优化、剧烈波动或连损时额外触发优化。
   - 内置**单步参数变化上限、周均最低出手频率下限（`>= 5` 笔/周，杜绝退化为长期空仓）、`MaxDD <= 20%` 硬淘汰、`CSCV` 过拟合概率（PBO）检验、24 品种留一检验（LOSO）、三阶段影子跟跑验证与实盘劣化自动回滚**，每轮参数变更完整落盘至 `state/v9/param_history.jsonl`。
5. **无对话全自主闭环与三色极简看板**
   - 后台守护进程按“美股常规盘 `60s` 高频、其余时段整点、盘口异动 `2s` 即时唤醒、持仓期 `1s` 哨兵”独立运行，成交即时对账并写入 `journal/trades.md`。
   - 内置 `http://127.0.0.1:3888/` 极简监控看板（支持米黄纸色 / 白底 / 黑底三套主题、净值与回撤曲线、结构占比、盈亏柱图及可点击检索成交明细的流转图）。

</details>

## 终端快速上手

### 1. 无密钥试跑

先安装 Git、Node.js 20+、Rust 稳定版、Go 1.24+ 和 Python 3（Go 测试使用）。详见[安装指南](docs/SETUP_AND_OKX_KEY_GUIDE.md)。在终端执行以下命令。验收需要 Git 元数据，请使用 `git clone`，不要下载 ZIP。

```bash
git clone https://github.com/Slandes-Z/aether-trading.git
cd aether-trading
npm ci --ignore-scripts --no-audit --no-fund
npm run build
npm test
npm run verify:offline
```

安装依赖需要网络或已有 npm 缓存。后面的检查使用本地合成行情与模拟账户，不需要 API Key、历史数据或单独启动守护进程。`verify:offline` 运行第 5–7 项中的 16 项离线检查，覆盖回撤熔断、模拟开平仓、移动止损、账本和公开配置。GitHub Actions 在 Linux 和 macOS 上执行同一组命令。

### 2. 使用公开行情回测

以下步骤仅访问公开行情。完整验收包含策略收益条件，未达到条件时退出码为 1。

```bash
npm run history
npm run history -- --check
npm run verify
```

> [!IMPORTANT]
> **离线验收 16/16 · 固定窗口公开行情验收 39/41。** 滚动优化收益低于冻结初值 2.91 个百分点，缺失的历史资金费率按零估算。该窗口未通过完整策略验收。回测仅覆盖 24 个核心品种，未验证动态品种的表现。详见[回测对照与限制](docs/V10_ACCEPTANCE_REPORT.md)。

<details>
<summary>数据范围、断点续传与校验方法</summary>

- `history` 访问 OKX 公开行情接口，按最新已收盘的 UTC 4H 边界准备 24 个品种的数据。可用 `npm run history -- --end 2026-12-19T00:00:00Z` 固定截止时间。下载中断后以日志中相同的 `--end` 继续。
- `--check` 离线核对 `data/history/v10/manifest.json` 和 96 个文件的 SHA-256。预热长度随上市时间而异，资金费率历史不全时会明确提示。回测按 8 小时结算，缺失费率且没有对应缓存时按零计。
- `verify` 每次重新回测并检查第 1–7 项，跳过私有账户查询。单独运行 `npm run backtest` 可保留 `state/v9/backtest_v10_report.json`。历史收益门槛会真实影响退出码，不同窗口、预热数据和资金费率可能产生不同结论。参阅[验收记录与限制](docs/V10_ACCEPTANCE_REPORT.md)。
- `npm run sync` 仅刷新运行期行情缓存，首次每周期最多 100 根，不能替代 `history`。已运行的守护进程独立调度交易。

</details>

### 3. 可选的账户接入

交易权限与品种范围分别控制。默认 `executionMode: "paused"`，并且 `autonomous.allowDynamicEntries` 为 `false`。即使旧配置没有这个字段，额外品种也只供观察。启用实盘前请先读[动态雷达与范围限制](PLAYBOOK_V10.md#动态雷达与范围限制)。


> [!WARNING]
> **只有本人可以决定是否启用实盘。** 使用独立子账户，禁用提现权限。不要把自己的账户、资金或 API 凭据交给项目维护者或第三方。停掉程序后已有持仓和委托仍可能存在，请直接在交易所核对。

仓库配置默认 `paused`。只有显式设置 `live`、配置指定的隔离子账户 UID 并通过身份检查后，网关才允许向交易所写单。名称 `sandbox` 只是 profile，是否连接真实资金取决于该 profile 的环境。操作前阅读[账户配置与急停](docs/SETUP_AND_OKX_KEY_GUIDE.md)和[操作手册](PLAYBOOK_V10.md)。

**升级时请同步重编 CLI 和守护进程，核对配置后再重启。** 编辑 JSON 不会改变已运行进程的模式。需要阻止网关后续写入时使用 `touch state/KILL_SWITCH`，它也会阻止自动平仓和移止损，不会撤销已发出的委托。

### 4. 更新与反馈

如果出现 `ORDER_STATUS_UNKNOWN`，先核实交易所的订单、持仓和保护单。**不要重复下单、清空标记或用新目录绕过暂停。** 见[核对步骤](docs/AI_AGENT_GUIDE.md#5-暂停和紧急处置)。


- 更新前先检查 `git status --short`。如已运行策略，`state/v9/active_genome.json` 可能包含个人演化参数。请先在仓库外私下备份，勿上传或强制覆盖。首次共享的文件仅含第 1 代起始参数。
- 在没有本地改动的副本中用 `git pull --ff-only` 获取更新，再重新安装依赖、构建和离线验证。需要隔离旧运行状态时，另建干净克隆。切勿同时运行两个接入同一账户的守护进程。
- [Issues](https://github.com/Slandes-Z/aether-trading/issues) 和 Pull Request 对所有人可见。请只提交脱敏的复现步骤，不要发送密钥、UID、余额、订单、完整日志、个人配置或持仓截图。安全问题请按[安全报告说明](SECURITY.md)私下提交。

<details>
<summary>仓库目录与文件说明</summary>

```text
.
├── rust-core/                  # 纯标准库 Rust 量化信号、离场、双层风控、18 核滚动 WFO 与 UDS RPC 内核
│   └── src/                    # types / alphas / regime / exits / risk / wfo / storage / sha256 / rpc / main
├── go-gateway/                 # 纯标准库 Go 实时行情网关、1s 自主哨兵、OKX 执行适配器、对账账本与 Web 服务
│   ├── cmd/v9-daemon/          # 7×24 无对话自主交易守护进程 + :3888 监控面板服务
│   ├── cmd/v9/                 # 操作员与 AI 交易员命令行工具
│   └── pkg/                    # contracts / market / okxexec / riskcheck / sentinel / ledger / kernelclient / web
├── dashboard/                  # 极简三色（米黄/白底/黑底）实时监控面板前端与独立只读服务
├── config/
│   ├── v9.json                 # 默认公共配置模板（默认 paused 零下单安全态）
│   └── v9.local.example.json   # 本地账户覆盖模板（复制为 config/v9.local.json 使用，已被 gitignore 忽略）
├── scripts/
│   ├── immutable_floors.mjs    # 不可篡改风控底线定义与 SHA-256 校验器
│   ├── build.mjs               # 跨平台（macOS / Linux / WSL）一键编译与测试脚本
│   ├── prepare_history.mjs     # 分页准备独立历史数据与文件校验清单
│   ├── okx_readonly.mjs        # 带风控前置校验与环境净化的只读 OKX CLI / MCP 包装器
│   └── v10_acceptance_verify.mjs # 第 4 节 1–7 项自动化端到端验收套件
├── backtest/
│   └── v10_acceptance_backtest.mjs # 独立 180 天样本外（含手续费/滑点/资金费率/同 K 线止损优先/每 4H 进化）回测器
├── state/
│   ├── governance.json         # 风控底线哈希清单
│   └── v9/active_genome.json   # V10 初始进化参数版本（其余运行态快照与个人账本自动 gitignore）
├── docs/
│   ├── AI_AGENT_GUIDE.md         # 可复制的 AI 任务、启动验收与停机边界
│   ├── SETUP_AND_OKX_KEY_GUIDE.md # 从零安装软件与 OKX 子账户 API Key 准备指南
│   ├── V10_REQUIREMENTS.md     # 系统需求与验收标准
│   └── V10_ACCEPTANCE_REPORT.md # 验收实测报告
├── PLAYBOOK_V10.md             # 实战交易规则与命令速查手册
└── LICENSE                     # 个人使用许可协议
```

</details>

## 风险提示与免责声明

1. **独立决策，自负盈亏。** 代码、默认参数、信号排名、回测曲线和技术答复均不构成投资建议、交易推荐或募集邀请。是否启用实盘、投入多少资金、何时退出均由你决定。本项目不接收资金或交易授权，不提供托管、跟单或救单服务。
2. **回测有明确局限。** 本版离线验收通过 16/16，固定窗口的公开行情验收通过 **39/41**。滚动优化收益比冻结初始参数低 2.91 个百分点。部分历史资金费率缺失，回测按零估算。结果未验证真实账户成交，也不能预测未来收益。详见[版本对照与验收结果](docs/V10_ACCEPTANCE_REPORT.md)。
3. **风控阈值不保证损失上限。** 例如，20% 回撤会触发程序尝试平仓。遇到跳空、滑点、流动性不足、拒单、断网或程序故障时，订单可能无法及时成交，实际亏损可能超过 20%。杠杆会放大损失。请同时阅读 [OKX 风险披露](https://www.okx.com/help/risk-compliance-disclosure)。
4. **账户和应急处置由你负责。** 请独立审核源码及参数，核实当地法规、交易资格和平台规则。自行保管密钥、监控持仓与委托，并保留可直接登录交易所的应急渠道。任何人以项目名义索要私钥、API Key、验证码、转账或远程控制权限，请勿提供。
5. **软件按现状提供。** 在适用法律允许的最大范围内，作者、授权方、维护者及贡献者不保证软件准确、安全、持续可用或适合特定用途，不承担持续支持、修复、风险告警或紧急干预义务，亦不对使用或无法使用软件引起的交易亏损、强平、资金或数据损失及其他损害承担赔偿责任。**不保本、不承诺收益、不垫付、不兜底。** 依法不得免除或限制的责任仍按法律规定处理。

完整条件见 [LICENSE](LICENSE)。不同意时，请勿行使本协议授予的使用权。请先在不接入账户的环境中验证。

## 许可与数据来源

本项目公开源码，按[个人使用许可协议](LICENSE)提供。**这是一份限制再分发和商业服务的许可。**

| 允许 | 需要另行取得书面授权 |
|---|---|
| 个人学习、研究、修改、编译、部署、回测和模拟交易 | 另建镜像、转载源码、分发修改版、二进制或容器镜像 |
| 使用本人账户和本人资金自行交易 | 代管资金、代客交易、收费信号、跟单、托管或商业化服务 |
| 分享原仓库链接、按 GitHub 条款查看和 Fork、向本仓库贡献补丁 | 将软件用于企业或其他组织的经营活动 |

[GitHub 服务条款](https://docs.github.com/en/site-policy/github-terms/github-terms-of-service)及适用法律另行赋予的权利不受影响。第三方依赖遵循各自许可，版本和许可标识见 [package-lock.json](package-lock.json)。行情和资金费率来自 [OKX](https://www.okx.com/docs-v5/en/)，恐惧与贪婪指数来自 [Alternative.me](https://alternative.me/crypto/fear-and-greed-index/)。本仓库不附带历史行情数据。
