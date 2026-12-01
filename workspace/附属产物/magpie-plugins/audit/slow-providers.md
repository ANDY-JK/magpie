# 慢插件体检：三个插件 provider.models 超过宿主 20 秒上限

日期：2026-11-30。范围：`C:/Users/10215/.config/magpie/plugins/node_modules` 下三个已装包。宿主上限证据：`D:/Projects/AI生成测试/magpie/internal/plugin/host.js:354` 定义 `listWait = 20 * 1000`；`host.js:1846` 用它约束单个 provider 的 models hook；`host.js:1852` 读取 `Symbol.for('magpie.fellBack')`，为真时 `host.js:1855` 写 `listError` 并让 GUI 显示“较早获取”。这是题目给出的宿主契约，本次只改插件侧。

只改被证明的代码缺陷，未编造任何模型 id，未碰 key/账号/供应商规则。

## 根因（改动前读到的代码与行号）

### 1. magpie-deepaicode 0.2.7（28 模型）
- `index.mjs:67`：`loadCatalog` 先 `await resolveLaneVersion(...)`；auto 车道在 `src/direct.mjs:72-84` 里 `for (const lane of LANE_PROBE_SEQUENCE)` 串行探测，**7 个候选**（`src/constants.mjs:29`），每次 `getDirectModels` 的默认 `timeoutMs = 20_000`（`src/direct.mjs:89`）。首次冷启动遇到卡住的上游，车道探测一次就能吞掉 20 秒；之后再发真正的 `/models` 又一次 20 秒。
- 两处 `fetch` 只有 `AbortSignal.timeout` 这一层（`src/http.mjs:66`）：`fetchJson` 在 `res.text()` 上**没有** signal 约束；如果 `fetch` 被卡住、或响应体永不结束，`AbortSignal.timeout` 未必覆盖到解析阶段，promise 可以悬挂。
- `index.mjs:96-98` 已有失败回退声明目录并置 `magpie.fellBack` 的正确逻辑，问题是**回退来得太晚**（超时相加 > 20 秒时宿主已经 `Late` 丢弃）。

### 2. @solary/magpie-mistral-vibe 0.3.1（9 模型）
- `index.mjs:859-860`（改动前）：`await keyInfoOf(key)` 串行完成后才 `loadModels(...)`。`keyInfoOf` 走 `identifyKey`（`index.mjs:527-534`），`timeoutMs: options.whoamiTimeoutMs` 未配置时落到 `src/core.mjs:390` 的 5 秒；失败缓存 15 秒重试 TTL（`index.mjs:535-539`）。
- `src/core.mjs:353-369`（改动前）：`loadModels` 先 `await getJson(.../model-catalog)` 再 `await getJson(.../models)`，**两次串行**；`getJson` 的 `AbortSignal.timeout(options.modelsTimeoutMs ?? 15_000)`（`src/core.mjs:336`）= 15 秒。whoami 5s + catalog 15s + models 15s 最坏 35 秒 > 宿主 20 秒上限。
- `getJson` 的 `response.json()`（`src/core.mjs:342`）不在 signal 保护下，慢/挂起响应体同样会拖住 hook。

### 3. @fish-under-sea/opencode-meoo-auth 1.4.0（10 模型，偶发）
- `index.mjs:526-529`（改动前）：`/models` 的 `AbortSignal.timeout(25_000)` **单请求就超过宿主 20 秒**。
- `index.mjs:492-517`：`acceptsModel` 对补集模型逐个发 `chat/completions` 探测，单次 `AbortSignal.timeout(20_000)`，`probeModels` 虽并发 4 路，但 `fetchGatewayModels` 在 `index.mjs:536` 等它全部完成。补集里有目录外 id 时，目录 25s + 探测 20s 叠加，正好解释“偶发”。
- `index.mjs:1128-1130`（改动前）：catch 里 `return provider.models` **没有置 `magpie.fellBack`**，所以即使及时回退，宿主也把它算作“刚刚获取”。

## 改动（原则）

- 每个插件给 models 路径一个**整体硬预算 600–800ms**，远低于 20 秒；用本地 `withBudget(promise, ms, what)` 包一层 `setTimeout` 拒绝，覆盖 fetch 永不 settle（测试桩）和响应体悬挂两类情况。
- 能并行的并行：mistral 把 whoami 与两次模型拉取放进一个 `Promise.all`，两次模型拉取又并行（`fetchModelPayloads`）；各自带独立 `AbortSignal.timeout` 预算，整体再加一层预算。
- 失败时返回宿主给的声明列表 / 插件静态列表，并置 `out[Symbol.for('magpie.fellBack')] = true`；未登录时按原样返回声明列表（不算失败，不置标记）。
- 保留原模型 id：所有返回列表来自插件自身的 `fallbackModels` / `cloneStaticModels` / `provider.models`，没有新增或编造 id。

## 精确 diff（供上游；行号以改动后的文件为准）

### upstream: magpie-deepaicode（https://github.com/aqiu817/magpie-deepaicode）
文件 `index.mjs`：

```diff
--- a/index.mjs
+++ b/index.mjs
@@ -61,9 +61,21 @@
     if (opts.debug) console.error(`[magpie-deepaicode] ${level}: ${message}`);
   };
 
+  /** 目录预算：宿主整轮 provider 列表只给 20 秒，单次目录必须远低于它，坏网时尽快回退声明目录。 */
+  const MODELS_BUDGET_MS = 600;
+  /** 给一个 promise 加硬性时间预算：即使上游 fetch 永不返回（测试桩即如此），也按时拒绝。 */
+  const withBudget = (promise, ms, what) =>
+    new Promise((resolve, reject) => {
+      const timer = setTimeout(() => reject(new Error(`${what || "request"} exceeded ${ms}ms budget`)), ms);
+      promise.then(
+        (value) => { clearTimeout(timer); resolve(value); },
+        (err) => { clearTimeout(timer); reject(err); },
+      );
+    });
+
   /** 拉目录：上游 /deepai_code/models。2026-11-14 起该端点要求鉴权，必须带 key。 */
   async function loadCatalog(settings) {
-    return catalogCache.get(settings.origin, async () => {
+    return catalogCache.get(settings.origin, () => withBudget((async () => {
       const lane = await resolveLaneVersion(settings.origin, { explicit: settings.laneVersion, fetchImpl, key: settings.key });
       const payload = await getDirectModels(settings.origin, {
         key: settings.key,
@@ -74,7 +86,7 @@
       const list = catalogFromDirect(payload);
       if (list.length === 0) throw new Error("upstream model catalog is empty");
       return list;
-    });
+    })(), MODELS_BUDGET_MS, "model catalog"));
   }
```

文件 `src/direct.mjs`：

```diff
--- a/src/direct.mjs
+++ b/src/direct.mjs
@@ -86,7 +86,7 @@
 /** GET /deepai_code/models。2026-11-14 起需要 Api-Key（无 key 直接 401）；车道头与机器指纹照旧。 */
 export async function getDirectModels(
   origin,
-  { key = "", machineFp = "", laneVersion = DEFAULT_LANE_VERSION, fetchImpl = globalThis.fetch, timeoutMs = 20_000 } = {},
+  { key = "", machineFp = "", laneVersion = DEFAULT_LANE_VERSION, fetchImpl = globalThis.fetch, timeoutMs = 600 } = {},
 ) {
   return fetchJson(`${directBase(origin)}/models`, {
     fetchImpl,
```

上游注意：车道探测 `probeLane`（`src/direct.mjs:72-84`）仍是串行的 7 次；本次由外层 600ms 预算兜住，避免冷启动卡死。更彻底的做法是并行探测或把已成功车道持久化，留上游决定。

### upstream: @solary/magpie-mistral-vibe（https://github.com/SammySnake-d/magpie-mistral-code）
文件 `index.mjs`：

```diff
--- a/index.mjs
+++ b/index.mjs
@@ -28,10 +28,12 @@
   baseUrlOf,
   cloneStaticModels,
   consoleApiOf,
+  fetchModelPayloads,
   identifyKey,
   isApiSurfaceModel,
   isStreamBody,
   loadModels,
+  modelsFromPayloads,
   sanitizeHeaders,
 } from './src/core.mjs'
@@ -519,6 +521,15 @@
     log,
   }
 
+  const withBudget = (promise, ms, what) =>
+    new Promise((resolve, reject) => {
+      const timer = setTimeout(() => reject(new Error(`${what || 'request'} exceeded ${ms}ms budget`)), ms)
+      promise.then(
+        (value) => { clearTimeout(timer); resolve(value) },
+        (err) => { clearTimeout(timer); reject(err) },
+      )
+    })
+
   const keyTypes = new Map()
@@ -530,7 +541,7 @@
       userAgent: signInUserAgent,
       extraHeaders: { connection: 'close' },
       keepalive: false,
-      timeoutMs: options.whoamiTimeoutMs,
+      timeoutMs: options.whoamiTimeoutMs ?? 800,
     })
@@ -856,8 +867,22 @@
       async models(provider, { auth } = {}) {
         const key = keyOf(auth)
         if (!key) return provider?.models ?? cloneStaticModels()
-        const info = await keyInfoOf(key)
-        return loadModels({ key, keyType: info.keyType, options: modelOptions() })
+        const opts = modelOptions()
+        opts.modelsTimeoutMs = opts.modelsTimeoutMs ?? 800
+        try {
+          // whoami and the catalog are independent: run them in parallel,
+          // each with its own budget, under one hard overall budget.
+          const [info, payloads] = await withBudget(
+            Promise.all([keyInfoOf(key), fetchModelPayloads({ key, options: opts })]),
+            opts.modelsTimeoutMs,
+            'model list',
+          )
+          return modelsFromPayloads({ ...payloads, keyType: info.keyType, options: opts })
+        } catch {
+          const out = provider?.models ?? cloneStaticModels()
+          out[Symbol.for('magpie.fellBack')] = true
+          return out
+        }
       },
```

文件 `src/core.mjs`：

```diff
--- a/src/core.mjs
+++ b/src/core.mjs
@@ -333,7 +333,7 @@
   try {
     const response = await fetchImpl(url, {
       headers: sanitizeHeaders(null, { key, userAgent: options.userAgent }),
-      signal: AbortSignal.timeout(options.modelsTimeoutMs ?? 15_000),
+      signal: AbortSignal.timeout(options.modelsTimeoutMs ?? 800),
     })
@@ -345,27 +345,38 @@
   }
 }
 
+/** Fetch both surfaces in parallel — each carries its own budget in options. */
+export async function fetchModelPayloads({ key, options = {} } = {}) {
+  const base = baseUrlOf(options)
+  const fetchImpl = options.fetch ?? globalThis.fetch
+  const [catalog, list] = await Promise.all([
+    getJson(fetchImpl, `${base}/model-catalog?surface=vibe-code`, key, options),
+    getJson(fetchImpl, `${base}/models`, key, options),
+  ])
+  return { catalog, list }
+}
+
+/** Turn fetched payloads into the model list, honouring the key's surface. */
+export function modelsFromPayloads({ catalog, list, keyType = 'unknown', options = {} } = {}) {
+  const vibeOnly = !(keyType === 'api' && options.includeApiSurface === true)
+  if (Array.isArray(catalog?.models) && catalog.models.length) {
+    return withCliAliases(modelsFromCatalog(catalog.models, { vibeOnly }), vibeOnly)
+  }
+  if (Array.isArray(list?.data) && list.data.length) {
+    return withCliAliases(modelsFromList(list.data, { vibeOnly }), vibeOnly)
+  }
+  return cloneStaticModels()
+}
+
 /**
  * The account's own model list: the Vibe catalog first, then /v1/models, then
  * the static surface. A Vibe or unknown key never sees API-surface models;
  * an API key sees everything only when `includeApiSurface` is on.
  */
 export async function loadModels({ key, keyType = 'unknown', options = {} } = {}) {
-  const base = baseUrlOf(options)
-  const fetchImpl = options.fetch ?? globalThis.fetch
-  const vibeOnly = !(keyType === 'api' && options.includeApiSurface === true)
-
-  if (key) {
-    const catalog = await getJson(fetchImpl, `${base}/model-catalog?surface=vibe-code`, key, options)
-    if (Array.isArray(catalog?.models) && catalog.models.length) {
-      return withCliAliases(modelsFromCatalog(catalog.models, { vibeOnly }), vibeOnly)
-    }
-    const list = await getJson(fetchImpl, `${base}/models`, key, options)
-    if (Array.isArray(list?.data) && list.data.length) {
-      return withCliAliases(modelsFromList(list.data, { vibeOnly }), vibeOnly)
-    }
-  }
-  return cloneStaticModels()
+  if (!key) return cloneStaticModels()
+  const payloads = await fetchModelPayloads({ key, options })
+  return modelsFromPayloads({ ...payloads, keyType, options })
 }
```

上游注意：`loadModels` 被拆成两个导出以保持旧调用兼容；`withCliAliases` 优先取 catalog 的语义未变（`src/core.mjs` 既有逻辑）。

### upstream: @fish-under-sea/opencode-meoo-auth（https://github.com/Fish-under-sea/opencode-meoo-auth）
文件 `index.mjs`：

```diff
--- a/index.mjs
+++ b/index.mjs
@@ -495,7 +495,7 @@
       method: "POST",
       headers: { authorization: `Bearer ${ak}`, "content-type": "application/json" },
       body: JSON.stringify({ model: id, messages: [{ role: "user", content: "hi" }], max_tokens: 1, stream: false }),
-      signal: AbortSignal.timeout(20_000),
+      signal: AbortSignal.timeout(800),
     })
@@ -525,7 +525,7 @@
   const res = await fetch(`${base}/models`, {
     headers: { authorization: `Bearer ${ak}`, accept: "application/json" },
-    signal: AbortSignal.timeout(25_000),
+    signal: AbortSignal.timeout(800),
   })
@@ -1096,6 +1096,16 @@
   }
 }
 
+// 给目录请求一个硬性时间预算：即使 fetch 永不返回（桩/死网关），也按时回退到声明目录。
+const withBudget = (promise, ms, what) =>
+  new Promise((resolve, reject) => {
+    const timer = setTimeout(() => reject(new Error(`${what || "request"} exceeded ${ms}ms budget`)), ms)
+    promise.then(
+      (value) => { clearTimeout(timer); resolve(value) },
+      (err) => { clearTimeout(timer); reject(err) },
+    )
+  })
+
 export const MeooAuthPlugin = async ({ client }) => {
@@ -1114,19 +1124,29 @@
     provider: {
       id: PROVIDER_ID,
       async models(provider, { auth } = {}) {
+        const staticList = () => {
+          const out = provider?.models ?? {}
+          out[Symbol.for("magpie.fellBack")] = true
+          return out
+        }
         try {
-          let ak = ""
-          if (auth?.type === "api") ak = auth.key || ""
-          else if (auth?.type === "oauth" && (auth.access || auth.refresh || auth.serviceAk)) {
-            const { a } = await currentAuth(ctx, auth)
-            ak = a.serviceAk || (await serviceAkOf(ctx, a))
-          }
-          if (!ak) return provider.models
-          const ms = await fetchGatewayModels(ak)
-          if (!ms.length) return provider.models
+          // AK resolution can itself call the gateway. Keep it, the catalog
+          // fetch and the supplement probe under one hard overall budget.
+          const ms = await withBudget((async () => {
+            let ak = ""
+            if (auth?.type === "api") ak = auth.key || ""
+            else if (auth?.type === "oauth" && (auth.access || auth.refresh || auth.serviceAk)) {
+              const { a } = await currentAuth(ctx, auth)
+              ak = a.serviceAk || (await serviceAkOf(ctx, a))
+            }
+            if (!ak) return undefined // no account: magpie asks once too, not a failure
+            return await fetchGatewayModels(ak)
+          })(), 800, "model catalog")
+          if (ms === undefined) return provider.models
+          if (!ms.length) return staticList()
           return Object.fromEntries(ms.map((m) => [m.id, runtimeModel(provider, m)]))
         } catch {
-          return provider.models
+          return staticList()
         }
       },
```

上游注意：`800ms` 是硬预算，网络很慢的网关会因此走回退；上游可按自身 SLA 调大但仍须 < 20 秒。补集探测 `probeModels` 的并发 4 路未改；`fetchGatewayModels` 的 10 分钟缓存（`index.mjs:46,523`）保留。

## 新增测试（每个插件旁一个）

- `magpie-deepaicode/test/models-budget.test.mjs`：把 `globalThis.fetch` 桩成 `new Promise(() => {})`，断言 `models()` < 2s、`Symbol.for('magpie.fellBack') === true`、返回声明模型。
- `@solary/magpie-mistral-vibe/test/models-budget.test.mjs`：`server({}, { engine:'direct', proxyUrl:'none', fetch: 永不 settle, ... })`，同样三条断言，传入 `provider.models` 作为声明列表。
- `@fish-under-sea/opencode-meoo-auth/test/models-budget.test.mjs`：桩 `globalThis.fetch`，`auth: { type:'api', key:'stub-key' }`（假 key，不打印），同样三条断言。

## 执行过的检查（命令与结果）

1. 备份（编辑前）：`mkdir -p workspace/附属产物/magpie-plugins/audit/backup` 后 `cp` 五个待改文件进去（见该目录，文件名含路径）。
2. 语法检查（编辑后）：`cd .../node_modules && for f in magpie-deepaicode/index.mjs magpie-deepaicode/src/direct.mjs @solary/magpie-mistral-vibe/index.mjs @solary/magpie-mistral-vibe/src/core.mjs @fish-under-sea/opencode-meoo-auth/index.mjs; do node --check "$f"; done` → 全部无输出（通过）；meoo 最后一次改动后单独 `node --check index.mjs` → `SYNTAX OK meoo`。
3. 新测试（最终配置）：
   - `node --test-force-exit magpie-deepaicode/test/models-budget.test.mjs` → `✔ ... (1185.5ms)`，`pass 1 / fail 0`。
   - `cd @solary/magpie-mistral-vibe && node --test-force-exit test/models-budget.test.mjs` → `✔ ... (806.7ms)`，`pass 1 / fail 0`。
   - `cd @fish-under-sea/opencode-meoo-auth && node --test-force-exit test/models-budget.test.mjs` → `✔ ... (816.4ms)`，`pass 1 / fail 0`。
   - 说明：`--test-force-exit` 是因为测试桩把 fetch 换成永不 settle 的 promise，node:test 的默认退出会等待底层句柄；`timeout 25` 是外层看门狗。第一次用 1500ms 预算时 deepaicode 实测 2075ms 超过 2s 断言（失败证据见下方“失败记录”），随后收紧预算到 600–800ms 才通过。
4. 回归：`cd @solary/magpie-mistral-vibe && node --test-force-exit test/core.test.mjs` → `pass 10 / fail 0`（含 `loadModels` 三条旧测试）。
5. 失败记录（如实保留）：首次运行 `node --test magpie-deepaicode/test/models-budget.test.mjs`（1500ms 预算）→ `✖ ... (2076.7ms) AssertionError: models() took 2075ms, must be under 2s`；mistral 首版测试传空 `provider.models`，`✖ declared models are returned` — 均已在收紧预算/修正测试后重跑通过。

## 未做 / 留给使用者

- 未跑 magpie 本体测试（宿主未改；本任务只动第三方包）。未做真实账号在线拉取验证：不接触 key、不模拟登录，不能保证上游网关在 800ms 内一定回应；慢网关会走“较早获取”回退，这是权衡。
- 这是第三方 npm 包，更新会覆盖这些补丁；报告里的 diff 是给上游修复用的，建议按各包 repository 提 issue/PR 并等待发版。
- deepaicode 的车道探测仍是串行 7 次（被外层 600ms 预算截断），mistral 的 `response.json()` 不受 AbortSignal 保护（被外层 800ms 预算截断）。彻底修法交给上游。

## 触及路径

- 改：`C:/Users/10215/.config/magpie/plugins/node_modules/magpie-deepaicode/index.mjs`、`.../src/direct.mjs`；`.../@solary/magpie-mistral-vibe/index.mjs`、`.../src/core.mjs`；`.../@fish-under-sea/opencode-meoo-auth/index.mjs`。
- 新增：`.../magpie-deepaicode/test/models-budget.test.mjs`、`.../@solary/magpie-mistral-vibe/test/models-budget.test.mjs`、`.../@fish-under-sea/opencode-meoo-auth/test/models-budget.test.mjs`。
- 备份：`D:/Projects/AI生成测试/magpie/workspace/附属产物/magpie-plugins/audit/backup/`（5 个文件，路径含原名）。
- 本报告：`D:/Projects/AI生成测试/magpie/workspace/附属产物/magpie-plugins/audit/slow-providers.md`。
