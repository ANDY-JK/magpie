# 插件体检补丁索引（2026-11-30 工作流产出）

已装插件是第三方包，`magpie plugin update` 会覆盖本地补丁。这里的 diff 可以重新应用：
`patch -p0 -d <插件目录> < 补丁文件`（备份在 `backup/`）。

| 补丁 | 目标 | 改了什么 |
| --- | --- | --- |
| [magpie-deepaicode-direct.patch](patches/magpie-deepaicode-direct.patch) | `magpie-deepaicode/src/direct.mjs` | 车道探测预算截断（11 行） |
| [magpie-deepaicode-index.patch](patches/magpie-deepaicode-index.patch) | `magpie-deepaicode/index.mjs` | models 路径加整体预算与 fellBack 标志（34 行） |
| [magpie-meoo-index.patch](patches/magpie-meoo-index.patch) | `@fish-under-sea/opencode-meoo-auth/index.mjs` | 目录 25s 超限改预算内回退 + fellBack（77 行） |
| [magpie-mistral-vibe-core.patch](patches/magpie-mistral-vibe-core.patch) | `@solary/magpie-mistral-vibe/src/core.mjs` | 目录请求预算与回退标记（65 行） |
| [magpie-mistral-vibe-index.patch](patches/magpie-mistral-vibe-index.patch) | `@solary/magpie-mistral-vibe/index.mjs` | whoami 与目录拉取并行、各带超时（65 行） |
| [magpie-qwenwork-index.patch](patches/magpie-qwenwork-index.patch) | `opencode-qwenwork-auth/index.mjs` | quota.total=null 时改报 walletPools 余额，不再误报无 credits（57 行） |

测试：每包旁新增 `test/models-budget.test.mjs`（fetch 永不返回，断言 2 秒内回退并带标志），
实测 1186/807/816ms，`pass 1 / fail 0`；mistral 旧 `core.test.mjs` 回归 10/10。

详细证据见 [off-providers.md](off-providers.md)、[登录与额度.md](%E7%99%BB%E5%BD%95%E4%B8%8E%E9%A2%9D%E5%BA%A6.md)、[slow-providers.md](slow-providers.md)。
