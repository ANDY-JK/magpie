# 关掉的六个供应商 + 一个 0 模型（somark）体检

日期：2026-11-30 · 机器：Windows · magpie：`D:/Projects/AI生成测试/magpie/magpie.exe`
范围：speed11-toter（肖恩）、fox-kkqwq（狐狸-文玩）、scnet（超算互联网）、nova-ai、our-free-model、orcaterm、somark

## 结论摘要

| 供应商 | 现状 | 关掉的原因（证据） | 原因还成立？ | 插件代码缺陷？ |
|---|---|---|---|---|
| speed11-toter | 关 | 日志无失败记录；探测通过 | 查不清 | 无插件代码 |
| fox-kkqwq | 关 | 日志无任何记录 | 查不清 | 无插件代码 |
| scnet | 关 | 433 资金上限 → 431 账号停用 | 是（欠费/停用） | 未发现 |
| nova-ai | 关 | 502 本机代理、400 invalid_request、探测 20s 无应答 | 是（探测仍失败） | 无插件代码 |
| our-free-model | 关 | 11-26 模型列表 20s 超时；现目录已能取到 24/24 | 部分不再成立 | 未发现 |
| orcaterm | 关 | 200 但把工具调用写成文本，18s–12m | 是（设计如此） | 不是缺陷，是设计；保持关 |
| somark | 0 模型 | 目录请求 404，不是 key 被拒 | 是（路径/配置） | 无插件代码 |

**本次没有改任何文件。** 七个里没有一个能被证明是插件代码缺陷：三个根本没有插件代码（speed11-toter、fox-kkqwq、nova-ai、somark 是普通自定义供应商），三个有插件（scnet、our-free-model、orcaterm）读下来代码与日志现象对得上，没有错 URL、未处理响应、缺超时或崩溃。

---

## 1. speed11-toter（肖恩）

- `magpie.exe providers`：
  `肖恩 custom  speed11-toter  speed11.toter.me  ○ switched off  1 of 8 models · fetched 35h ago`
- 日志（`C:/Users/10215/AppData/Local/magpie/logs/app.log`）：
  - `6446: 2026/11/30 00:47:35 cap probe: speed11-toter/deepseek-v4.1-flash settled T✓ V✓ S✓; asked again in 24h0m0s`
  - `10623: 2026/11/30 18:34:18 gateway: zcode's call to group/never-stuck on speed11-toter failed: 499 after 134ms: the agent canceled the request`
- 两次记录都不是供应商错误：一次探测全过，一次 134ms 内被 agent 主动取消（499）。
- 目录：`plugin-providers.json` 里没有 speed11-toter；`plugins/node_modules`、`plugin-local` 里没有对应目录 → 没有插件代码可查、可改。
- 判断：**查不清为什么被关**。日志没有留下关闭动作或失败依据，我不填猜测。保持现状。

## 2. fox-kkqwq（狐狸-文玩）

- `providers`：`狐狸-文玩 custom  fox-kkqwq  fox.kkqwq.xyz  ○ switched off  1 models`
- 日志：`grep -i kkqwq app.log app.old.log` **零命中**（两条日志合计 6.7MB）。`served.json` 里只有 2026-11-16、11-17 两次「已服务」时间戳，没有失败原因。
- 仍在路由组里但被标注不服务：`group` 输出 `auto/deepseek-v4.1-flash … fox-kkqwq/deepseek-v4.1-flash (not served: 狐狸-文玩 is off)`。
- 无插件代码（同 §1 的目录检查）。
- 判断：**查不清**。没有任何失败证据说明是「死了」还是「手动关的」。保持关闭，不伪造可用。

## 3. scnet（超算互联网）

- 代码：`C:/Users/10215/.config/magpie/plugins/node_modules/scnet-auth/index.mjs`
  - `10: const BASE = "https://api.scnet.cn/api/llm/v1"` —— URL 正确，与报错里的 `api.scnet.cn` 一致。
  - `84-98`：只放行 `/api/llm/v1/chat/completions`，剥掉客户端 Authorization 再换上 key，`redirect: "error"`，不缓冲响应。没有发现漏处理。
- 日志（`app.old.log`）：
  - `21711: 2026/11/26 15:20:27 … on scnet failed: 433 … 超算互联网: The team's funding limit has reached the maximum`
  - 21712、21776、21780、21782、21783 同 433。
  - `27278: 2026/11/28 19:31:03 … on scnet failed: 431 … 超算互联网: Account Suspension`
- 状态文件 `rests.json`：`"scnet#7df90438c7": {"why":"credit","status":433,…"error":"超算互联网: The team's funding limit has reached the maximum…"}`。
- `providers`：`超算互联网 custom scnet api.scnet.cn ○ switched off  1 of 32 models · fetched Nov 26`。
- 路由组：`group/auto-glm-5-3` 与 `auto/glm-5.3-flash` 里仍有 `scnet/GLM-5.3-Flash (not served: 超算互联网 is off)`。
- 判断：**原因成立**——团队资金上限 + 账号停用，属于欠费/停用，不是代码问题。按规则保持关闭，不动 key、不充值。
- 附带事实（不算缺陷）：插件注册的 provider id 是 `scnet-token-plan`（`index.mjs:7`），而账号行挂在 `scnet` 下，说明账号来自旧版插件。旧账号在新版里能否被读到，我没有验证；这是配置/版本问题，不是本次可改的代码 bug。

## 4. nova-ai（Nova ai）

- `providers`：`Nova ai custom nova-ai once.novai.su ○ switched off 8 models`。无插件代码（目录检查同 §1）。
- 日志：
  - `app.old.log:2452: 2026/11/20 18:23:13 … on nova-ai failed: 502 … Post "https://once.novai.su/v1/chat/completions": proxyconnect tcp: dial tcp 127.0.0.1:1: connectex: … refused`（本机代理环境变量指向 127.0.0.1:1，是环境问题，不是上游）
  - `27046: 2026/11/28 18:15:10 … on nova-ai failed: 400 … Nova ai: invalid_request`（27046/27209/27246 三处）
  - 探测：`23134-23177` 多条 `cap probe: nova-ai/[free]… failed: no answer in 20s`；`23191: nova-ai/[free]kimi-k3.1-pro settled T✗`
- 路由组：`group/auto-glm-5-3` 里 `nova-ai/[free]glm-5.3 (not served: Nova ai is off)`。
- 判断：**原因部分成立**——代理 502 是本机环境（可修），但 11-27/11-28 的探测 20s 无应答和 400 invalid_request 是上游行为。没有代码可改；保持关闭。

## 5. our-free-model（Our Free Model）

- 插件：`plugins/node_modules/magpie-our-free-model/index.mjs:1-6` → `src/managed.mjs`。
  - `managed.mjs:55-81 discover()`：取模型失败时 `fallback(cache ?? previous)`，并区分 `busy` 与 `signIn: expired`；`143-146` 把它接到 `provider.models`。没有未处理异常。
  - `managed.mjs:50-54 checkAuth` 校验 `key === 'managed'` 与 dataDir，不会把别人的 key 当自己的。
- 日志：`app.old.log:21363 / 21367: 2026/11/26 14:24:14 plugin [error]: github:mu-zi-lee/magpie-our-free-model: provider.models: the plugin's model list didn't finish in 20s`。那是 magpie 给的 20s 上限，不是插件抛错。
- 现状：`providers` 显示 `○ switched off  24 of 24 models · fetched 22m ago` —— 目录现在能取到全部 24 个，说明 11-26 的超时已不成立。
- 路由组：多个 `auto/...` 里仍是 `our-free-model/… (not served: Our Free Model is off)`。
- 判断：**「列表挂了」这个原因已不成立**；为什么仍然关着，日志没有记录（可能是手动关）。没有代码缺陷证据，不改。

## 6. orcaterm（OrcaTerm）——保持关，不进 agent 路由

- 现象（`app.log`，全部今天）：
  - `7724: 2026/11/30 11:38:05 … on orcaterm failed: 200 after 32.052s: OrcaTerm: the model wrote a tool call as text; OrcaTerm was sent no tools, so it can't be run…`
  - 同类 200 至少 25 条，耗时从 `18.805s`（10148）到 `12m4.255s`（10648）不等；另有 `ECONNRESET`（9293）、`plugin host quit`（10648）、`write |1: file already closed`（11340）。
- 代码：`@magpie-community/opencode-orcaterm-auth/index.mjs`
  - `1050-1052`：这条错误文本是插件自己写的常量，即**有意**把「模型把工具调用写成文本」判成失败，而不是当答案转发（`1744-1746` 注释：否则会变成夹着 DSML 的散文）。
  - 所有模型 `tool_call: false`（`87`–`242`、`2195`），插件从不给上游发工具定义——所以上游只能把调用写成文本。
  - `2103: signal: AbortSignal.timeout(15000)` 只覆盖账号接口；对话请求靠 magpie 传下来的 signal。
- 判断：**不是代码缺陷，是设计约束**：上游返回 200，magpie 无法凭状态码换人，只能整条失败；耗时 18s–12m 也超出 agent 路由能接受的范围。按任务要求保持关。当前 `magpie groups` 输出里已找不到 orcaterm 字样（只剩今天 20:16 之前的日志），说明已不在任何组里——这是组配置现状，不是我改的。

## 7. somark（SoMark 文本）——0 模型

- `providers`：`SoMark文本 custom  somark  somark.cn  ● sk-r…G55Q  0 models`（key 已存在，未打印）。
- 实测目录请求（我跑的命令）：
  ```
  $ ./magpie.exe provider models somark
  magpie: no model list: https://somark.cn/api/v1/models: 404 Not Found — type its model ids in by hand, or give the URL its list is at
  ```
- 判断：**是目录请求失败，不是 key 死了**。证据是 HTTP 404（路径不存在/清单地址不对），不是 401/403（凭据被拒）。
- 未验证：key 能否用于对话。验证要发一次真实请求，可能计费，且属于「花钱」档，我没有发。所以「key 活着」我不能断言，只能说「没有被拒的记录」。
- 无插件代码（目录检查同 §1）；`magpie groups` 里没有 somark。

---

## 检查与命令清单（本次实际执行）

1. `ls` 插件目录：`plugins/node_modules`、`plugin-local`、`plugins`
2. `find` 七个名字对应的目录 → 只有 orcaterm、scnet-auth、magpie-our-free-model、opencode-sensenova-auth
3. `grep` `plugins.json` → 4 个 spec（sensenova、scnet-auth、our-free-model、orcaterm-auth）
4. `./magpie.exe groups`（及对其 grep）→ scnet/nova-ai/fox-kkqwq/our-free-model 标 not served；无 toter/somark/orcaterm
5. `./magpie.exe log --path` → `C:\Users\10215\AppData\Local\magpie\logs\app.log`
6. `grep` app.log / app.old.log（分别按七个名字）
7. `python -I` 读 `plugin-providers.json`、`served.json`、`rests.json`
8. `./magpie.exe providers`
9. `./magpie.exe provider models somark`
10. `Read`：scnet-auth/index.mjs、magpie-our-free-model/index.mjs、src/managed.mjs、opencode-orcaterm-auth/index.mjs（前 120 行）+ grep 关键行

未执行：`magpie provider test <id>`（会发真实对话请求，可能计费）；任何 `plugin update`；任何 key/账号操作。

## 留给用户的事

- speed11-toter、fox-kkqwq：日志无因，要么手动开回来观察，要么继续关；我这边没有依据判断死活。
- scnet：需要充值或解停才能恢复（团队资金上限 / Account Suspension）；是否续费由你定。
- nova-ai：先查本机代理环境（`127.0.0.1:1`），再看 400 invalid_request 是否是上游不支持该请求形状。
- our-free-model：目录已恢复 24/24，是否开回由你定。
- somark：补正确的模型清单地址，或手填模型 id；key 是否可用需一次真实请求才能确认（可能计费，未做）。
- orcaterm：保持关，不进 agent 路由（200 + 工具调用文本 + 分钟级延迟，magpie 无法换人）。
