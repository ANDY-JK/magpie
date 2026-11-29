/* magpie · 资源库 › 服务器 · 原型（贴合 magpie 页面语言）
   数据来自 data-all.js，交互照 magpie 的列表 + 行内展开/详情。 */
(() => {
  "use strict";
  const D = window.__data;
  const { KIND, BILLS, RECIPES, KEEP, AXES, AXIS_NOTE, STATUS_LABEL, STATUS_TONE,
          MX, CALLS, FLOWS, FIELDS, API, CHECKS, EXAMPLE, ASSETS } = D;
  const ASSET = ASSETS.map((a) => ({ ...a })); // mutable copy for the prototype

  // ---------- tiny helpers ----------
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
  const esc = (v) => String(v == null ? "" : v).replace(/[&<>"']/g, (c) => ESC[c]);
  const reduced = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  const G = {
    back: "m10 4-6 6 6 6",
    chev: "m7.5 5 5 5-5 5",
    more: "M3.5 8h.01M8 8h.01M12.5 8h.01",
    search: "M7 3a4 4 0 1 0 0 8 4 4 0 0 0 0-8z M10 10l3 3",
    close: "M4.5 4.5l7 7M11.5 4.5l-7 7",
    camera: "M3 6h3l1-2h4l1 2h3v8H3z M8 10a2 2 0 1 0 0 4 2 2 0 0 0 0-4z",
    clock: "M8 2.2a5.8 5.8 0 1 0 0 11.6A5.8 5.8 0 0 0 8 2.2z M8 4.8V8l2.2 1.4",
    alert: "M8 2 15 14H1z M8 6v3.5 M8 11.2h.01",
    cpu: "M5.5 5.5h5v5h-5z M7 2.5v3 M9 2.5v3 M7 10.5v3 M9 10.5v3 M2.5 7h3 M2.5 9h3 M10.5 7h3 M10.5 9h3",
    mem: "M2.5 5.5h11v6h-11z M4.5 11.5v2 M6.5 11.5v2 M8.5 11.5v2 M10.5 11.5v2",
    disk: "M2.5 4.5a5.5 2.5 0 1 0 11 0 5.5 2.5 0 0 0-11 0z M2.5 4.5v7c0 1.4 2.5 2.5 5.5 2.5s5.5-1.1 5.5-2.5v-7",
    gpu: "M2.5 4.5h11v7h-11z M5 7a1.8 1.8 0 1 0 0 3.6A1.8 1.8 0 0 0 5 7z M9 6.5h3 M9 9.5h3 M5 11.5v2 M10 11.5v2",
    gauge: "M2.5 11a5.5 5.5 0 0 1 11 0 M8 10l2.5-3.5 M8 10a1 1 0 1 0 0 2 1 1 0 0 0 0-2z",
    plug: "M5.5 2.5v3h5v-3 M3.5 5.5v3a4.5 4.5 0 0 0 9 0v-3 M8 13v2.5",
    coins: "M3 5.5a5 2.5 0 1 0 10 0 5 2.5 0 0 0-10 0z M3 5.5v5c0 1.4 2.2 2.5 5 2.5s5-1.1 5-2.5v-5",
    key: "M6 5.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5z M8.5 8H14 M11.5 8v2.5 M13.5 8v1.8",
    link: "M6.5 9.5 9.5 6.5 M6.8 5.2l1.4-1.4a2.3 2.3 0 0 1 3.2 3.2L10 8.4 M9.2 10.8 7.8 12.2a2.3 2.3 0 0 1-3.2-3.2L6 7.6",
    shield: "M8 2 13 4v4c0 3-2.1 5.5-5 6.5C5 13.5 3 11 3 8V4z",
    filter: "M2 3h12l-5 5.5v4.5L5 14V8.5z",
    edit: "M10 2.5 13.5 6 5.5 14H2v-3.5z",
    trash: "M2.5 4h11 M5 4V2.5h6V4 M3.5 4l.8 10h7.4l.8-10 M6 6.5v5 M10 6.5v5",
    info: "M8 2.2a5.8 5.8 0 1 0 0 11.6A5.8 5.8 0 0 0 8 2.2z M8 7v4.2 M8 4.8h.01",
    check: "m3.5 8.3 3 3 6-7",
    refresh: "M13 8a5 5 0 1 1-1.5-3.6 M13 2.5V5h-2.5",
    download: "M8 2v8 M5 7.5 8 10.5 11 7.5 M3 13h10",
  };
  function ic(n, size = 14) {
    return '<svg class="ic" viewBox="0 0 16 16" width="' + size + '" height="' + size +
      '" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
      (G[n] || G.info) + "</svg>";
  }

  // ---------- state ----------
  const qs = new URLSearchParams(location.search);
  const S = {
    view: ["list", "detail", "matrix", "flows", "fields"].includes(qs.get("view")) ? qs.get("view") : "list",
    size: qs.get("size") === "roomy" ? "roomy" : "compact",
    theme: qs.get("theme") === "dark" ? "dark" : "light",
    annot: qs.get("annot") === "1",
    type: KIND[qs.get("type")] ? qs.get("type") : "all",
    bill: BILLS.includes(qs.get("bill")) ? qs.get("bill") : "all",
    q: qs.get("q") || "",
    sort: ["default", "expiry", "status"].includes(qs.get("sort")) ? qs.get("sort") : "default",
    attention: false,
    alertsOpen: false,
    showArchived: false,
    openRow: null,          // 列表里原地展开的那一行（id）
    keepaliveOn: true,      // 自动保活总开关
    keepAliveLog: [],       // 本次原型会话里跑过的保活动作
    selected: ASSET.some((a) => a.id === qs.get("id")) ? qs.get("id") : "altare",
    listTop: 0,
  };
  const stage = $("#stage");
  const annPanel = $("#annpanel");
  const modal = $("#modal");

  function byId(id) { return ASSET.find((a) => a.id === id) || null; }
  function tone(s) { return STATUS_TONE[s] || "dim"; }
  function label(s) { return STATUS_LABEL[s] || s; }
  function active(list) { return list.filter((a) => a.status === "active").length; }
  function issues(list) { return list.filter((a) => a.issue).length; }
  function countBill(tag) { return (S.type === "all" ? ASSET : ASSET.filter((a) => a.kind === S.type)).filter((a) => a.tags.includes(tag)).length; }
  function visible() {
    let list = S.type === "all" ? ASSET.slice() : ASSET.filter((a) => a.kind === S.type);
    if (!S.showArchived) list = list.filter((a) => a.status !== "archived");
    if (S.bill !== "all") list = list.filter((a) => a.tags.includes(S.bill));
    if (S.attention) list = list.filter((a) => a.issue || a.reminder);
    const q = S.q.trim().toLowerCase();
    if (q) list = list.filter((a) => [a.name, a.vendor, a.os, a.region, a.desc, a.recipe, a.billing.line,
      a.billing.expiry, a.billing.balance, a.access.api, a.access.console, a.access.keyRef, a.links.mcp,
      ...a.links.models, ...a.links.agents, ...a.tags].join(" ").toLowerCase().includes(q));
    if (S.sort === "expiry") list.sort((a, b) => a.expiryRank - b.expiryRank || a.order - b.order);
    else if (S.sort === "status") list.sort((a, b) => (a.status === "active" ? 0 : a.issue ? 1 : 2) - (b.status === "active" ? 0 : b.issue ? 1 : 2) || a.order - b.order);
    else list.sort((a, b) => a.order - b.order);
    return list;
  }
  function recipeOf(id) { return RECIPES.find((r) => r.id === id) || RECIPES[0]; }
  function now() { const d = new Date(); return (d.getMonth()+1)+"/"+d.getDate()+" "+String(d.getHours()).padStart(2,"0")+":"+String(d.getMinutes()).padStart(2,"0"); }
  function toast(msg) {
    const t = $("#toast"); if (!t) return;
    t.textContent = msg; t.classList.add("on");
    clearTimeout(toast._t); toast._t = setTimeout(() => t.classList.remove("on"), 2600);
  }

  // ---------- shell ----------
  const GROUPS = [["使用", "agents"], ["模型", "providers"], ["观测", "usage"], ["扩展", "plugins"]];
  const PAGES = [
    ["智能体", "agents"], ["会话", "sessions"], ["资源库", "library"],
    ["供应商", "providers"], ["路由", "routing"], ["网关", "gateway"],
    ["用量", "usage"], ["诊断", "doctor"], ["插件", "plugins"],
  ];
  const LIBTABS = [
    ["instructions", "指令"], ["mcp", "MCP"], ["skills", "技能"], ["hooks", "钩子"],
    ["subagents", "子代理"], ["servers", "服务器", ASSET.length],
    ["plugins", "插件库"], ["rtk", "RTK"],
  ];

  function syncProto() {
    $$("#viewSeg button").forEach((b) => b.classList.toggle("on", b.dataset.act === "view:" + S.view));
    $$("#sizeSeg button").forEach((b) => b.classList.toggle("on", b.dataset.act === "size:" + S.size));
    const ab = $("#annotBtn"), tb = $("#themeBtn");
    if (ab) ab.textContent = "标注 " + (S.annot ? "开" : "关");
    if (tb) tb.textContent = S.theme === "dark" ? "亮色" : "暗色";
  }

  function paint(top = 0) {
    document.documentElement.dataset.theme = S.theme;
    stage.classList.toggle("annot", S.annot);
    stage.innerHTML = shell();
    syncProto();
    requestAnimationFrame(() => {
      const sc = $(".scrollable"); if (sc) sc.scrollTop = top;
      if (S.annot) buildAnnot(); else hideAnnot();
    });
  }
  function shell() {
    const crumb = { list: "服务器", detail: "服务器 / 详情", matrix: "服务器 / 分类矩阵", flows: "服务器 / 变更场景", fields: "服务器 / 字段" }[S.view];
    const body = S.view === "list" ? listPage() : S.view === "detail" ? detailPage() : annexPage();
    return '<div class="win ' + S.size + '">' +
      '<div class="wtop"><span class="lights"><i></i><i></i><i></i></span>' +
      '<span class="brand"><span class="mark">m</span>magpie</span>' +
      '<span class="crumb">资源库 <i>/</i> ' + esc(crumb) + '</span><span class="spacer"></span>' +
      '<button class="upd" data-act="about">原型说明</button>' +
      '<button class="iconbtn" data-act="theme" aria-label="明暗">' + ic("refresh", 14) + '</button></div>' +
      '<div class="groups">' + GROUPS.map(([n, id]) => '<button class="' + (id === "library" ? "on" : "") + '" data-act="toast:' + n + '区（原型只做资源库）">' + n + '</button>').join("") + '</div>' +
      '<div class="pages">' +
        PAGES.map(([n, id]) => {
          const on = id === "library";
          return '<button class="' + (on ? "on" : "") + '" data-act="' + (on ? "none" : "toast:" + n + "（原型只做资源库）") + '">' + n + '</button>';
        }).join("") +
      '</div>' +
      pagesStrip() +
      '<main class="scrollable"><div class="content">' + body + '</div></main>' +
      '</div>';
  }
  function pagesStrip() {
    return '<div class="pages" aria-label="资源库页内标签">' + LIBTABS.map(([id, name, n]) => {
      const on = id === "servers";
      return '<button class="' + (on ? "on" : "") + '" data-act="' + (on ? "none" : "toast:" + name + "（原型只做服务器）") + '">' +
        esc(name) + (n != null ? '<span class="c">' + n + '</span>' : "") + '</button>';
    }).join("") + '</div>';
  }

  // ---------- list ----------
  function listPage() {
    const list = visible();
    return '<div data-a="2" data-an="页面头|一句定位、两个关键统计、安静的快照元信息；不把说明文字堆在首屏。">' + head() + '</div>' +
      '<div class="toolbar toolbar-main" data-a="4" data-an="主工具栏|搜索 + 添加是主操作；筛选和更多收起来，低频操作不占主行。">' + mainToolbar() + '</div>' +
      '<div class="toolbar toolbar-sub" data-a="5" data-an="形态筛选|单独一行、权重低于搜索；计费/排序等二次筛选进筛选面板。">' + typeToolbar() + '</div>' +
      alertsHTML() +
      '<div class="list" id="assetlist" data-a="7" data-an="列表|一行一个主信号：名称/用途在左，一个关键状态或数字在右；点行原地展开。">' +
      (list.length ? list.map(cardHTML).join("") : emptyHTML()) + '</div>';
  }
  function head() {
    const a = active(ASSET), is = issues(ASSET), rem = ASSET.filter((x) => x.reminder || x.alert).length;
    const keepDue = keepaliveDue().length;
    return '<div class="pagehead">' +
      '<div class="htext">' +
        '<div class="lede">' + ASSET.length + ' 台资源 · ' + a + ' 台活跃' +
          (is ? ' · <span class="warn">' + is + ' 台需处理</span>' : '') +
          (rem ? ' · <span class="warn">' + rem + ' 条提醒</span>' : '') +
        '</div>' +
      '</div>' +
      '<div class="head-meta">' +
        '<span class="meta-quiet" title="每日 12:00 自动快照，快照不覆盖手工状态">快照 11/28 12:00</span>' +
        '<button class="meta-link" data-act="snapshot:all">记录快照</button>' +
        '<span class="meta-sep"></span>' +
        '<button class="meta-link' + (S.keepaliveOn ? ' on' : '') + '" data-act="toggle-keepalive" title="按每台保活要求做只读保活，不扣费、不绕验证">' +
          ic("refresh", 12) + '自动保活 ' + (S.keepaliveOn ? '开' : '关') +
          (keepDue ? '<span class="meta-count">' + keepDue + '</span>' : '') +
        '</button>' +
      '</div>' +
      '</div>';
  }
  function summary(list) {
    const bits = [list.length + " 个"];
    const is = list.filter((a) => a.issue).length;
    if (is) bits.push(is + " 个需处理");
    return bits.join(" · ");
  }
  function mainToolbar() {
    const hasFilter = S.bill !== "all" || S.sort !== "default" || S.attention || S.showArchived;
    return '<label class="field search">' + ic("search", 13) +
      '<input id="q" autocomplete="off" spellcheck="false" placeholder="搜索名称、供应商、域名、标签" value="' + esc(S.q) + '">' +
      '<button class="clear" data-act="clear-q" aria-label="清空" ' + (S.q ? '' : 'hidden') + '>×</button>' +
      '</label>' +
      '<button class="text action primary" data-act="add">+ 添加</button>' +
      '<button class="text action' + (hasFilter ? ' active' : '') + '" data-act="filters">' + ic("filter", 12) + '筛选' + (hasFilter ? '<i class="dot"></i>' : '') + '</button>' +
      '<button class="iconbtn" data-act="more-menu" aria-label="更多" title="更多">' + ic("more", 14) + '</button>';
  }
  function typeToolbar() {
    const types = [["all", "全部", ASSET.length]].concat(Object.keys(KIND).map((id) => [id, KIND[id].name, ASSET.filter((a) => a.kind === id).length]));
    return '<div class="segs type-segs" role="tablist" aria-label="形态">' + types.map(([id, n, c]) =>
      '<button class="opt ' + (S.type === id ? "on" : "") + '" data-act="type:' + id + '" role="tab" aria-selected="' + (S.type === id) + '">' +
      esc(n) + '<span class="n">' + c + '</span></button>').join("") + '</div>' +
      '<span class="toolbar-note">' + esc(summary(visible())) + '</span>';
  }
  function alertsHTML() {
    const alerts = ASSET.filter((a) => a.alert).sort((a, b) => (a.alertTone === "bad" ? 0 : 1) - (b.alertTone === "bad" ? 0 : 1));
    if (!alerts.length) return "";
    const show = S.alertsOpen ? alerts : alerts.slice(0, 1);
    const rest = alerts.length - show.length;
    return '<div class="notice" data-a="6" data-an="提醒|默认只露出一条，避免彩色横幅抢列表；严重项优先。">' +
      '<div class="notice-head">' +
        '<span class="notice-title">' + ic("alert", 12) + '需要关注 <span class="notice-n">' + alerts.length + '</span></span>' +
        (rest > 0 ? '<button class="meta-link" data-act="alerts-toggle">展开剩余 ' + rest + ' 条</button>' :
          alerts.length > 1 ? '<button class="meta-link" data-act="alerts-toggle">收起</button>' : '') +
      '</div>' +
      '<div class="notice-list">' + show.map((a) =>
        '<button class="notice-item ' + esc(a.alertTone || "warn") + '" data-act="open:' + a.id + '">' +
          '<span class="notice-dot"></span>' +
          '<b>' + esc(a.name) + '</b>' +
          '<span class="notice-msg">' + esc(a.alert) + '</span>' +
          '<span class="notice-go">查看</span>' +
        '</button>').join("") + '</div></div>';
  }
  function emptyHTML() { return '<div class="empty"><b>没有符合条件的资源</b><span>换个形态、清空搜索，或调整筛选条件。</span><div><button data-act="reset">清除筛选</button></div></div>'; }

  // 保活：需要保活的资源、下一次到点、以及本次原型会话里跑过的动作
  function keepaliveDue() { return ASSET.filter((a) => a.billing.keepalive !== "无" && a.status !== "archived" && a.status !== "expired"); }
  function keepMethod(k) {
    return { "定时 ping": "定时 ping 只读探针", "定期登录": "提醒登录控制台", "月度活跃": "月度活动检查", "定期请求": "发一次只读请求" }[k] || "无";
  }
  function runKeepalive(id) {
    const a = byId(id); if (!a) return;
    if (a.billing.keepalive === "无") { toast("这台不需要保活"); return; }
    if (a.status === "archived") { toast("已归档，停止保活"); return; }
    const t = now(), method = keepMethod(a.billing.keepalive);
    a.keepLast = t;
    a.billing.keepaliveLast = t;
    if (a.alert && /保活/.test(a.alert)) { a.alert = ""; a.reminder = false; a.healthTone = "ok"; a.healthLabel = "可达"; a.next = "12/29 12:00"; a.nextNote = "下次保活"; }
    if (a.nextNote && /保活/.test(a.nextNote)) { a.next = "12/29 12:00"; a.nextNote = "下次保活"; }
    a.history.unshift({ d: t, f: "保活", from: "待保活", to: method + " · 完成", why: "自动保活防回收；只做只读动作，不扣费、不绕验证", by: S.keepaliveOn ? "自动" : "你", kind: "auto" });
    S.keepAliveLog.unshift({ id: a.id, name: a.name, t, method });
    paint($(".scrollable")?.scrollTop || 0);
    toast(a.name + " · " + method + " 已完成（原型）");
  }
  function toggleKeepalive() {
    S.keepaliveOn = !S.keepaliveOn;
    paint($(".scrollable")?.scrollTop || 0);
    toast(S.keepaliveOn ? "自动保活已开：按时 ping / 登录 / 请求，防回收" : "自动保活已关：只记录，不再自动跑");
  }
  function keepaliveBar(a) {
    if (a.status === "archived") return "";
    if (a.billing.keepalive === "无") return '<div class="exp-keep none">' + ic("shield", 12) + '无保活要求 · 不会被回收</div>';
    const due = /保活/.test(a.nextNote || "") || /保活/.test(a.alert || "");
    return '<div class="exp-keep' + (due ? " due" : "") + '">' + ic("refresh", 12) +
      '<span>保活：<b>' + esc(a.billing.keepalive) + '</b> · ' + esc(keepMethod(a.billing.keepalive)) +
      ' · 下次 ' + esc(a.next || "待定") + '</span>' +
      '<button class="minibtn" data-act="keepalive:' + a.id + '">立即保活</button></div>';
  }

  function logoHTML(a) { return '<span class="logo" style="--c:' + a.c1 + '">' + esc(a.letter) + '<i class="sdot ' + a.healthTone + '"></i></span>'; }
  function miniSpecs(a) {
    return a.specs.slice(0, 4).map((s) =>
      '<span class="esp' + (s.warn ? " warn" : "") + '">' + esc(s.l) + ' <b>' + esc(s.v) + '</b></span>').join("");
  }
  function expandedCard(a) {
    const k = KIND[a.kind];
    const keep = a.billing.keepalive;
    const links = [a.links.provider !== "—" ? "网关 " + a.links.provider : "", ...a.links.models.map((m) => "模型 " + m),
      ...a.links.agents.map((x) => "Agent " + x), ...a.links.plugins.map((x) => "插件 " + x),
      a.links.mcp !== "—" ? "MCP " + a.links.mcp : ""].filter(Boolean);
    const billLine = [a.billing.charge, a.billing.term, keep === "无" ? "无需保活" : keep, a.billing.idle]
      .filter((x) => x && x !== "—").join(" · ");
    return '<div class="row asset-edit">' +
      '<div class="ebill"><span class="ebill-k">计费</span><b>' + esc(billLine) + '</b>' +
        '<span class="ebill-note">' + esc(a.recipe) + (a.billing.expiry !== "—" ? " · 到期 " + esc(a.billing.expiry) : "") + '</span></div>' +
      '<div class="ecol">' +
      '<div class="efact"><span class="ek">形态 / 供应商</span><span class="ev">' + k.name + ' · ' + esc(a.vendor) + ' · ' + esc(a.region) + '</span></div>' +
      '<div class="efact"><span class="ek">规格</span><span class="ev">' + miniSpecs(a) + '</span></div>' +
      '<div class="efact"><span class="ek">用途</span><span class="ev">' + esc(a.purposes.join(" · ") || "—") + '</span></div>' +
      '<div class="efact"><span class="ek">凭据</span><span class="ev mono">' + esc(a.access.keyRef || "—") + ' · ' + esc(a.auth.kind) + ' · 不显示值</span></div>' +
      '</div><div class="ecol">' +
      '<div class="efact"><span class="ek">余额 / 到期</span><span class="ev">' + esc(a.billing.balance) + ' · ' + esc(a.billing.expiry) + ' · ' + esc(a.billing.reset) + '</span></div>' +
      keepaliveBar(a) +
      '</div><div class="ecol">' +
      '<div class="efact"><span class="ek">状态 / 检查</span><span class="ev"><span class="badge ' + tone(a.status) + '">' + esc(a.statusLabel) + '</span> · 快照 ' + esc(a.snap) + ' ' + esc(a.healthLabel) + ' · 下次 ' + esc(a.next) + ' ' + esc(a.nextNote) + '</span></div>' +
      '<div class="efact"><span class="ek">关联 ' + links.length + ' 处</span><span class="ev">' + (links.length ? links.map((x) => '<span class="cap">' + esc(x) + '</span>').join("") : '<span class="snote">未关联</span>') + '</span></div>' +
      '<div class="efact"><span class="ek">最近变更</span><span class="ev">' + esc(a.history[0] ? a.history[0].d + " · " + a.history[0].f + " " + a.history[0].from + " → " + a.history[0].to : "—") + '</span></div>' +
      '</div>' +
      '<div class="eacts">' +
      '<button class="minibtn primary" data-act="open:' + a.id + '">完整详情 →</button>' +
      '<button class="minibtn" data-act="snapshot:' + a.id + '">记录快照</button>' +
      (a.billing.keepalive !== "无" ? '<button class="minibtn" data-act="keepalive:' + a.id + '">立即保活</button>' : "") +
      '<button class="minibtn" data-act="edit:' + a.id + '">编辑</button>' +
      '</div></div>';
  }
  function cardHTML(a) {
    const archived = a.status === "archived";
    const isOpen = S.openRow === a.id;
    const keep = a.billing.keepalive !== "无" && !archived;
    const keepDue = /保活/.test(a.nextNote || "") || /保活/.test(a.alert || "");
    const statusText = archived ? "已归档" : a.issue ? label(a.status) : ""; // 只在非正常态显示文字
    const tagTone = /到期|封禁|停用/.test(statusText) ? "bad" : "warn";
    let right;
    if (archived) right = '<span class="subtle">已归档 · 停止巡检</span>';
    else if (keep) right = '<span class="keep' + (keepDue ? " due" : "") + '">' + ic("refresh", 11) + esc(a.billing.keepalive) + '</span>' +
      (keepDue ? '<span class="subtle">下次 ' + esc(a.next || "待定") + '</span>' : '');
    else right = '<span class="bill">' + esc(a.billing.line) + '</span>';
    const head = '<div class="row asset' + (archived ? " archived" : "") + (isOpen ? " selected" : "") + '" data-act="row:' + a.id + '" aria-label="' + esc(a.name) + '">' +
      logoHTML(a) +
      '<span class="who"><span class="name">' + esc(a.name) +
      (statusText ? '<span class="status-tag ' + tagTone + '">' + statusText + '</span>' : '') +
      '</span><span class="sub">' + esc(a.vendor) + ' · ' + esc(a.os) + ' · ' + esc(a.desc) + '</span>' +
      '</span>' +
      '<span class="rightmeta">' + right + '</span>' +
      '<span class="chev">' + ic("chev", 12) + '</span></div>';
    return head + (isOpen ? expandedCard(a) : "");
  }

  // ---------- detail ----------
  function detailPage() {
    const a = byId(S.selected) || ASSET[0];
    if (!a) return '<div class="empty">没有资源。</div>';
    const archived = a.status === "archived";
    const drift = a.drift && !a.driftDismissed && !archived;
    return '<button class="backlink" data-act="back">' + ic("back", 12) + '服务器</button>' +
      '<div class="dtop" data-a="2" data-an="详情头|名称、类型、手工状态；快照不改状态。">' +
      '<div class="dhero">' + logoHTML(a) + '<div class="dmain">' +
      '<div class="dname">' + esc(a.name) + '<span class="badge ' + tone(a.status) + '">' + esc(a.statusLabel) + '</span>' +
      '<span class="badge accent">' + KIND[a.kind].name + '</span>' + (a.local ? '<span class="badge">本机 · 不同步</span>' : "") + '</div>' +
      '<div class="sub">' + esc(a.vendor) + ' · ' + esc(a.os) + ' · ' + esc(a.region) + ' · ' + esc(a.privacy) + '</div>' +
      '</div><div class="dacts">' +
      '<button class="text action" data-act="snapshot:' + a.id + '">' + ic("camera", 12) + '快照</button>' +
      '<button class="text action primary" data-act="edit:' + a.id + '">' + ic("edit", 12) + '编辑</button>' +
      '<button class="iconbtn" data-act="menu:' + a.id + '">' + ic("more", 14) + '</button>' +
      '</div></div>' +
      '<div class="kpis">' +
      kpi("计费画像", a.recipe, a.billing.charge + " · " + a.billing.term) +
      kpi("余额 / 配额", a.kpi.balance, a.kpi.balanceSub) +
      kpi("下次检查", a.kpi.next, a.kpi.nextSub) +
      kpi("关联", a.kpi.links, a.kpi.linksSub) +
      '</div></div>' +
      '<div class="dgrid"><div class="dcolL">' +
      billingSect(a, 4) + accessSect(a, 5) + specsSect(a, 6) + linksSect(a, 7) +
      '</div><div class="dcolR">' +
      snapsSect(a, 8, drift) + historySect(a, 9) + dangerSect(a, 10) +
      '</div></div>';
  }
  function kpi(k, v, sub, cls = "") { return '<div class="kpi ' + cls + '"><small>' + esc(k) + '</small><b>' + esc(v) + '</b><span>' + esc(sub) + '</span></div>'; }
  function sect(n, title, note, body, ann) {
    return '<section class="sect"' + (ann || ">") + '<div class="secth"><span class="snum">' + n + '</span><h3>' + title + '</h3><span class="snote">' + esc(note) + '</span></div><div class="sbody">' + body + '</div></section>';
  }
  function billingSect(a, n) {
    const axes = AXES.map((ax) => {
      const v = a.billing[ax.key] || "—";
      const warn = (ax.key === "term" && /固定到期|余额用尽/.test(v)) || (ax.key === "keepalive" && v !== "无") ||
        (ax.key === "idle" && /休眠|停机|回收|释放/.test(v)) || (ax.key === "supply" && v !== "承诺");
      return '<div class="axis' + (warn ? " warn" : "") + '"><small>' + ax.name + '</small><b>' + esc(v) + '</b><span>' + esc(AXIS_NOTE[v] || "") + '</span></div>';
    }).join("");
    const risks = [];
    if (a.billing.expiry !== "—") risks.push('<span class="risk">到期 ' + esc(a.billing.expiry) + '</span>');
    if (a.billing.keepalive !== "无") risks.push('<span class="risk">需' + esc(a.billing.keepalive) + '</span>');
    if (a.billing.card !== "无需绑卡") risks.push('<span class="risk">' + esc(a.billing.card) + '</span>');
    if (a.billing.supply !== "承诺") risks.push('<span class="risk bad">供给 ' + esc(a.billing.supply) + '</span>');
    return sect(n, "计费画像", "手工 · 更新于 " + a.updated,
      '<div class="recipe"><b>' + esc(a.billing.charge) + '</b><i>+</i><b>' + esc(a.billing.term) + '</b><i>+</i><b>' + esc(a.billing.keepalive) + '</b><i>+</i><b>' + esc(a.billing.idle) + '</b><i>→</i><b>' + esc(a.recipe) + '</b></div>' +
      '<div class="axes">' + axes + '</div><p class="ruletext">' + esc(a.billing.note) + '</p>' +
      (risks.length ? '<div class="risks">' + risks.join("") + '</div>' : "") +
      '<div class="callout">' + ic("shield", 13) + '<div><b>计费不是分类。</b>永久、保活、积分、订阅、按量可同时出现在一台资源上；换计费只追加一条变更，不覆盖旧账。</div></div>',
      ' data-a="4" data-an="计费画像|六条轴：付费方式/有效期/保活/闲置/配额/供给。任意组合都能表达。">');
  }
  function accessSect(a, n) {
    const acct = a.auth.toggleable && !a.showLogin ? "登录信息不展示" : (a.auth.account || "—");
    const rows = [
      ["控制台", a.access.console], ["API Base", a.access.api], ["SSH", a.access.ssh],
      ["协议", a.access.protocols.join(" · ")], ["认证", a.auth.kind], ["凭据引用", a.access.keyRef],
      ["账号", acct], ["上次验证", a.access.verified],
    ];
    return sect(n, "访问与凭据", "只存引用，不存值",
      '<div class="rows">' + rows.map(([k, v]) => '<div class="kvrow"><span class="kvk">' + k + '</span><span class="kvv mono">' + esc(v || "—") + '</span></div>').join("") + '</div>' +
      '<div class="minirow"><button class="minibtn" data-act="toast:只读 HEAD 探测（原型）">验证连通</button>' +
      '<button class="minibtn" data-act="toast:已复制引用名（原型）">复制引用</button></div>' +
      '<div class="callout warn">' + ic("shield", 13) + '<div>这里只有 <span class="mono">' + esc(a.access.keyRef || "—") + '</span> 这样的引用名；密钥值不进页面、快照、导出与备份。</div></div>',
      ' data-a="5" data-an="访问与凭据|控制台/API/SSH/协议/认证/引用名/脱敏账号；只存引用名。">');
  }
  function specsSect(a, n) {
    const specs = a.specs.map((s) => '<div class="spec' + (s.warn ? " warn" : "") + '"><div class="top">' + ic(s.i === "gauge" ? "gauge" : s.i, 11) + '<span>' + esc(s.l) + '</span></div>' +
      '<div class="v">' + esc(s.v) + '</div>' + (!s.plain && s.pct != null ? '<div class="bar"><i style="width:' + Math.max(2, Math.min(100, s.pct)) + '%"></i></div>' : "") + '</div>').join("");
    return sect(n, "能力与规格", "来自最后一次快照 / 手工确认", '<div class="specs">' + specs + '</div>' +
      '<div class="caps">' + a.tags.concat(a.purposes).map((t) => '<span class="cap">' + esc(t) + '</span>').join("") + '</div>',
      ' data-a="6" data-an="能力与规格|CPU/内存/磁盘/GPU；数字是快照，不是实时计费。">');
  }
  function linksSect(a, n) {
    const chips = (arr) => arr.length ? arr.map((x) => '<span class="cap">' + esc(x) + '</span>').join("") : '<span class="snote">未关联</span>';
    const rows = [
      ["网关供应商", a.links.provider === "—" ? "未关联" : '<span class="pill ok">' + esc(a.links.provider) + '</span>'],
      ["模型", chips(a.links.models)], ["Agent", chips(a.links.agents)], ["插件", chips(a.links.plugins)],
      ["MCP", a.links.mcp === "—" ? "未关联" : '<span class="pill ok">' + esc(a.links.mcp) + '</span>'],
      ["最近调用", '<span class="mono">' + esc(a.lastCall) + '</span>'],
    ];
    return sect(n, "用途与关联", "改 endpoint 会影响这些地方",
      '<div class="rows">' + rows.map(([k, v]) => '<div class="kvrow"><span class="kvk">' + k + '</span><span class="kvv">' + v + '</span></div>').join("") + '</div>' +
      '<div class="callout warn">' + ic("alert", 13) + '<div>这张台账有 ' + (a.links.models.length + a.links.agents.length + a.links.plugins.length + (a.links.provider !== "—" ? 1 : 0) + (a.links.mcp !== "—" ? 1 : 0)) + ' 处关联。' +
      '<button class="minibtn" style="margin-left:6px" data-act="impact:' + a.id + '">查看影响</button></div></div>',
      ' data-a="7" data-an="用途与关联|网关供应商/模型/Agent/插件/MCP 五条边；改 endpoint 前先看。">');
  }
  function snapsSect(a, n, drift) {
    const bars = a.snaps.slice(-7).map((s) => {
      const h = s.t === "ok" ? 30 : s.t === "warn" ? 20 : s.t === "fail" ? 10 : 14;
      return '<div class="sday"><i class="sbar ' + s.t + '" style="height:' + h + 'px"></i><small>' + esc(s.d.split("/").pop()) + '</small></div>';
    }).join("");
    const archived = a.status === "archived";
    return sect(n, "快照", "自动 · 每日 12:00 · 仅本机",
      '<div class="week">' + bars + '</div>' +
      '<div class="compare ' + (drift ? "warn" : "") + '"><div><small>你的手工状态</small><b>' + esc(a.statusLabel) + '</b><span>手工维护，快照不改</span></div>' +
      '<div class="vs">' + (drift ? "≠" : "=") + '</div><div><small>最近快照</small><b>' + esc(archived ? "已停止" : a.healthLabel) + '</b><span>' + esc(archived ? "归档后不再探测" : a.healthNote) + '</span></div></div>' +
      (drift ? '<p class="driftwhy">' + esc(a.drift) + '</p><div class="minirow"><button class="minibtn primary" data-act="adopt:' + a.id + '">采纳快照</button><button class="minibtn" data-act="keep:' + a.id + '">保留手工</button></div>' :
        '<p class="agree">' + (archived ? "已归档：停止巡检，历史保留。" : "一致。快照只记录，不自动改状态。") + '</p>') +
      '<div class="minirow"><button class="minibtn" data-act="snapshot:' + a.id + '">记录今日快照</button><span class="snote" style="margin-left:auto">保留 400 天 · 仅本机</span></div>',
      ' data-a="8" data-an="快照时间线|手工状态与快照不一致时显示≠，给采纳/保留；探测失败标 unknown。">');
  }
  function historySect(a, n) {
    return sect(n, "变更记录", "只追加，不覆盖",
      '<div class="hlist">' + a.history.slice(0, 6).map((h) =>
        '<div class="hitem ' + h.kind + '"><div class="hd">' + esc(h.d) + ' · ' + esc(h.by) + '</div>' +
        '<div class="hb"><b>' + esc(h.f) + '</b> ' + esc(h.from) + ' → ' + esc(h.to) + '<br><span>' + esc(h.why) + '</span></div></div>').join("") + '</div>' +
      '<div class="minirow"><button class="minibtn" data-act="allhistory:' + a.id + '">全部 ' + a.history.length + ' 条</button><span class="snote" style="margin-left:auto">只显示当前计费 · 旧账在历史里</span></div>',
      ' data-a="9" data-an="变更记录|规格、endpoint、密钥引用、计费版本、状态都进时间线；旧值不删。">');
  }
  function dangerSect(a, n) {
    const archived = a.status === "archived";
    return sect(n, "危险区", "不会撤销供应商账号或密钥",
      '<p>' + (archived ? "恢复后重新开始巡检和快照；关联都还在。" : "归档：停止保活/探测/快照，保留变更 12 个月；删除只移除这份台账，不会取消订阅或撤销密钥。") + '</p>' +
      '<div class="minirow">' + (archived ? '<button class="text action" data-act="restore:' + a.id + '">恢复资源</button>' : '<button class="text action" data-act="archive:' + a.id + '">归档资源</button>') +
      '<button class="text danger" data-act="del:' + a.id + '">删除记录</button></div>',
      ' data-a="10" data-an="危险区|归档可恢复；删除只删台账，先解绑网关/Agent/MCP/插件。">');
  }

  // ---------- annex ----------
  function annexPage() {
    return '<button class="backlink" data-act="back">' + ic("back", 12) + '服务器</button>' +
      (S.view === "matrix" ? matrixPage() : S.view === "flows" ? flowsPage() : fieldsPage());
  }
  function annexHead(title, sub) {
    return '<div class="annexhead"><div class="kicker">资源库 · 设计稿 · 只读</div><h2>' + esc(title) + '</h2><p>' + esc(sub) + '</p></div>';
  }
  function matrixPage() {
    return annexHead("服务器分类矩阵", "分类只回答「你拿到什么」。计费是属性：付费方式、有效期、保活、闲置、配额、供给，六条轴互相正交。") +
      '<div class="three" data-a="3" data-an="三层|形态（拿什么）/计费原型（钱怎么走）/生命周期（什么时候失效）。">' +
      '<div class="layer"><div class="n">01 · 形态</div><h3>你拿到什么</h3><p>交互桌面、Notebook、GPU 租用、VM、PaaS、API、余额。形态决定能力格子，不决定钱。</p><div class="tags">' + Object.values(KIND).map((k) => '<span class="cap">' + k.name + '</span>').join("") + '</div></div>' +
      '<div class="layer"><div class="n">02 · 计费原型</div><h3>钱怎么走</h3><p>免费、买断、订阅、按量、预付、积分、试用是常见组合；底层仍是六条轴。</p><div class="tags">' + RECIPES.slice(0, 7).map((r) => '<span class="cap">' + r.name + '</span>').join("") + '</div></div>' +
      '<div class="layer"><div class="n">03 · 生命周期</div><h3>什么时候失效</h3><p>永久、周期重置、固定到期、余额用尽、随会话；再叠加保活、闲置、配额、供给。</p><div class="tags">' + ["永久", "周期重置", "固定到期", "余额用尽", "随会话"].map((t) => '<span class="cap">' + t + '</span>').join("") + '</div></div></div>' +
      '<div class="panel" data-a="4" data-an="形态×计费|同一形态可有多种计费；格子里的例子只是讨论用，不代表当前条款。"><h2>形态 × 计费原型</h2><p class="sub">示例不是条款：价格、免费层和回收规则都会变，台账记录的是你确认过的那一版。</p>' +
      '<div class="scrollhint">表格可横向滑动 →</div><div class="mxwrap"><table class="mx"><thead><tr><th>形态</th>' +
      ["永久免费", "自有/买断", "周期免费层", "预付额度", "订阅", "按量", "试用", "休眠/保活"].map((h) => '<th>' + h + '</th>').join("") + '</tr></thead><tbody>' +
      Object.keys(KIND).map((id, ri) => '<tr><td>' + KIND[id].name + '</td>' + MX[ri].map((cell) => '<td>' + (cell === "—" ? '<span class="none">—</span>' : cell.split(" / ").map((x) => '<span class="ex">' + esc(x) + '</span>').join("")) + '</td>').join("") + '</tr>').join("") +
      '</tbody></table></div></div>' +
      '<div class="panel" data-a="5" data-an="计费原型|11 个常用配方，不是硬枚举；对不上就改轴。"><h2>' + RECIPES.length + ' 个计费原型</h2><p class="sub">配方是标签，底层是六条轴。</p><div class="archgrid">' +
      RECIPES.map((r) => '<div class="arch"><b><i style="background:' + (r.tone === "bad" ? "var(--red)" : r.tone === "warn" ? "var(--amber)" : r.tone === "dim" ? "var(--faint)" : "var(--accent)") + '"></i>' + esc(r.name) + '</b><span>' + esc(r.charge + " + " + r.term + " + " + r.keepalive + " + " + r.idle) + '</span></div>').join("") + '</div></div>' +
      '<div class="panel" data-a="6" data-an="六条轴|付费方式/有效期/保活/闲置/配额/供给。永久和保活不是一回事。"><h2>六轴画像</h2><div class="axdefs">' +
      AXES.map((ax) => '<div class="axdef"><b>' + ax.name + '</b><p>' + ax.desc + '</p><div class="vals">' + ax.vals.map((v) => '<span>' + v + '</span>').join("") + '</div></div>').join("") + '</div>' +
      '<div class="callout warn">' + ic("info", 13) + '<div><b>命名：</b>界面叫「服务器」，代码用 <span class="mono">Asset</span>，避开 <span class="mono">library.Server</span>（MCP）与 <span class="mono">provider.Provider</span>（网关）。</div></div></div>';
  }
  function flowsPage() {
    return annexHead("调用与变更场景", "接入、巡检、扣费、迁移、下线都会改它；每次变更都留下「谁改、改了什么、为什么、影响到谁」。") +
      '<div class="panel" data-a="3" data-an="状态机|手工状态一条主线；快照是旁证，探测失败不改状态，只标 unknown。"><h2>状态机</h2><p class="sub">状态是手工的；快照是旁证。失败不改状态，转入 unknown。</p>' +
      '<div class="stateflow">' + [["候选","dim"],["验证中","warn"],["活跃","ok"],["受限","warn"],["休眠","dim"],["到期","bad"],["归档","dim"],["删除","bad"]].map((x, i) => '<span class="state ' + x[1] + '">' + x[0] + '</span>' + (i < 7 ? '<span class="arrow">→</span>' : "")).join("") + '</div>' +
      '<div class="flowbranches"><div><b>活跃 → 受限</b> · 额度用尽 / 429 / 402；重置或加额度回活跃</div><div><b>活跃 → 休眠</b> · 闲置策略；访问或手动唤醒回活跃</div><div><b>受限 / 休眠 → 到期</b> · 到期日过了或余额归零</div><div><b>探测失败</b> · 不是状态迁移，快照标 unknown，连续三次才升级提醒</div></div></div>' +
      '<div class="panel" data-a="4" data-an="调用后变更矩阵|同一个改动，网关/Agent/MCP/插件/用户看到的时间不同。"><h2>调用以后，变更怎么传</h2><p class="sub">改 endpoint 不是改一行字：谁在飞、谁下次读、谁要重启，先分清。</p>' +
      '<div class="scrollhint">表格可横向滑动 →</div><div class="tblwrap"><table class="tbl"><thead><tr><th>变更</th><th>资产层</th><th>网关</th><th>Agent / MCP</th><th>插件</th><th>用户看到</th></tr></thead><tbody>' +
      CALLS.map((r) => '<tr>' + r.map((c, i) => '<td' + (i === 0 ? ' class="g"' : "") + '>' + esc(c) + '</td>').join("") + '</tr>').join("") + '</tbody></table></div></div>' +
      '<div data-a="5" data-an="场景组|接入/日常/钱/变更/退出/未来，每条写触发、系统动作、影响、护栏。">' + flowGroups() + '</div>';
  }
  function flowGroups() {
    const groups = ["接入", "日常", "钱", "变更", "退出", "未来"];
    const titles = { 接入: "接入", 日常: "日常", 钱: "钱与额度", 变更: "变更与调用", 退出: "退出", 未来: "未来业务（不承诺落地）" };
    return groups.map((g) => {
      const list = FLOWS.filter((f) => f.g === g);
      return '<div class="flowgrp"><div class="fgh"><b>' + titles[g] + '</b><span>' + list.length + ' 条</span><span class="line"></span></div>' +
        list.map((f, i) => {
          const open = g === "接入" && i === 0 ? " open" : "";
          return '<details class="flow"' + open + '><summary><span class="fid">' + f.id + '</span><b>' + esc(f.t) + '</b><span class="ftrig">' + esc(f.trig) + '</span></summary>' +
            '<div class="fbody"><p><b>触发：</b>' + esc(f.trig) + '</p><ul>' + f.steps.map((s) => '<li>' + esc(s) + '</li>').join("") + '</ul>' +
            '<p class="fimpact"><b>影响：</b>' + esc(f.impact) + '</p><p class="fguard"><b>护栏：</b>' + esc(f.guard) + '</p></div></details>';
        }).join("") + '</div>';
    }).join("");
  }
  function fieldsPage() {
    return annexHead("数据模型与落点", "新分类要落地，先钉四件事：一条资源长什么样、存哪里、谁改它、失败时算什么。下面是建议，不是已实现代码。") +
      '<div class="panel" data-a="3" data-an="JSON 形态|只存引用名，不存密钥值；金额用十进制字符串，时间带时区。"><h2>一条资源长什么样</h2><p class="sub">以 Oracle Always Free 为例；密钥只到 keyRef。</p><pre class="code">' + jsonHTML(EXAMPLE) + '</pre></div>' +
      '<div class="panel" data-a="4" data-an="字段表|每个字段类型、必填、说明、变更影响。派生字段不落盘。"><h2>字段表</h2>' +
      '<div class="scrollhint">表格可横向滑动 →</div><div class="tblwrap"><table class="tbl"><thead><tr><th>字段</th><th>类型</th><th>必填</th><th>说明</th><th>变更时影响</th></tr></thead><tbody>' +
      FIELDS.map((r) => '<tr><td><code>' + esc(r[0]) + '</code></td>' + r.slice(1).map((c) => '<td>' + c + '</td>').join("") + '</tr>').join("") + '</tbody></table></div></div>' +
      '<div class="panel" data-a="5" data-an="存储|assets.json 与 library.json 同目录但独立锁；快照另存 JSONL；不进 Library.change 的 sync。"><h2>存哪里，为什么</h2>' +
      '<dl class="kv"><dt>assets.json</dt><dd>与 library.json 同目录，自己的锁；资源和最近 100 条变更。</dd>' +
      '<dt>snapshots/</dt><dd>每资源一份 &lt;id&gt;.jsonl，按天追加，保留 400 天，仅本机。</dd>' +
      '<dt>为什么不进 library.json</dt><dd>Library.change 会 sync() 重写每个 Agent 的文件；快照绝不触发这件事。</dd>' +
      '<dt>同步 / 备份</dt><dd>Local 资源不带走；keyRef 带走但值不带；缺凭据标「凭据缺失」而不是「空」。</dd>' +
      '<dt>删除</dt><dd>默认归档（可同步、可恢复）；硬删除只对本机资源。</dd></dl></div>' +
      '<div class="panel" data-a="6" data-an="API|建议 /api/assets 独立，不塞进 /api/library。"><h2>API 草案</h2>' +
      '<div class="tblwrap"><table class="tbl"><thead><tr><th>方法 / 路径</th><th>做什么</th><th>注意</th></tr></thead><tbody>' +
      API.map((r) => '<tr><td><code>' + esc(r[0]) + '</code></td><td>' + esc(r[1]) + '</td><td>' + esc(r[2]) + '</td></tr>').join("") + '</tbody></table></div></div>' +
      '<div class="panel" data-a="7" data-an="验收|测试先红后绿；不碰真实 HOME；GUI 双引擎五语言。"><h2>验收清单</h2><ul class="checks">' + CHECKS.map((c) => '<li>' + c + '</li>').join("") + '</ul></div>';
  }
  function jsonHTML(obj) {
    const raw = JSON.stringify(obj, null, 2);
    return esc(raw)
      .replace(/&quot;([^&]*?)&quot;(\s*:)/g, '<span class="k">&quot;$1&quot;</span>$2')
      .replace(/: &quot;([^&]*?)&quot;/g, ': <span class="s">&quot;$1&quot;</span>')
      .replace(/: (-?\d+(?:\.\d+)?)/g, ': <span class="n">$1</span>');
  }

  // ---------- annotations ----------
  function buildAnnot() {
    if (!S.annot) return hideAnnot();
    const seen = new Map();
    for (const el of $$("#stage [data-a]")) {
      const n = el.getAttribute("data-a");
      if (!n || seen.has(n)) continue;
      const [name, note] = String(el.getAttribute("data-an") || "").split("|");
      seen.set(n, { n, name: name || "区域 " + n, note: note || "" });
    }
    const items = [...seen.values()].sort((a, b) => parseInt(a.n, 10) - parseInt(b.n, 10));
    if (!items.length) return hideAnnot();
    annPanel.hidden = false;
    annPanel.innerHTML = '<div class="annhead"><b>标注</b><span>' + items.length + ' 处 · 点一项定位</span><button class="minibtn" data-act="annot">关闭</button></div>' +
      items.map((it) => '<button class="annitem" data-act="ann:' + it.n + '"><span class="n">' + it.n + '</span><span class="t"><b>' + esc(it.name) + '</b><span>' + esc(it.note) + '</span></span></button>').join("");
  }
  function hideAnnot() { annPanel.hidden = true; annPanel.innerHTML = ""; }
  function jumpAnn(n) {
    const el = $('#stage [data-a="' + n + '"]'); if (!el) return;
    el.scrollIntoView({ behavior: reduced ? "auto" : "smooth", block: "center" });
    el.classList.remove("annflash"); void el.offsetWidth; el.classList.add("annflash");
    setTimeout(() => el.classList.remove("annflash"), 1100);
  }

  // ---------- add: probe before adding, then auto-keepalive ----------
  function openAdd() {
    openModal(sheetHead("添加服务器 · 先探测", "贴一个控制台地址或 API Base；先只读探测，把类型和保活要求弄清楚，再决定要不要加入。") +
      '<div class="form">' +
      '<div class="field2"><label>地址 / 名称</label><input id="add-url" placeholder="如 https://xxx.runpod.io 或 Oracle Always Free" value=""></div>' +
      '<div class="field2"><label>或选一个内置类型试探测</label><select id="add-kind">' +
      Object.keys(KIND).map((k) => '<option value="' + k + '">' + KIND[k].name + '</option>').join("") + '</select></div>' +
      '</div>' +
      '<div class="callout warn">' + ic("shield", 13) + '<div><b>只读探测。</b>不发送密钥值、不代登录、不扣费；探测失败只说「未知」，绝不猜成「空 / 0」。</div></div>' +
      '<div class="sheetacts"><button class="text action" data-act="modal-close">取消</button>' +
      '<button class="text action primary" data-act="probe">开始探测 →</button></div>');
  }
  function probeAdd() {
    const url = ($("#add-url")?.value || "").trim();
    const kind = $("#add-kind")?.value || "vm";
    const k = KIND[kind];
    const text = url.toLowerCase();
    // 原型里的“探测”：按地址/类型匹配到一套已知画像；真实实现会打只读端点
    let profile = {
      name: url ? url.replace(/^https?:\/\//, "").split("/")[0] : k.name + " 新资源",
      vendor: k.name, os: "待确认", region: "待确认",
      protocol: "https", charge: "免费", term: "永久", keepalive: "无", idle: "常驻",
      supply: "尽力而为", quota: "待确认", card: "待确认", balance: "—", expiry: "—", reset: "—",
      evidence: ["连通：HTTP 200（只读）", "协议：OpenAI 兼容 /v1/models", "无鉴权端点可达"],
    };
    if (/oracle|always.?free/.test(text) || kind === "vm") {
      profile = { name: profile.name || "Oracle Always Free", vendor: "Oracle Cloud", os: "Ubuntu 24.04 · ARM", region: "ap-tokyo-1", protocol: "SSH + HTTP", charge: "免费", term: "永久", keepalive: "月度活跃", idle: "回收", supply: "承诺但可回收", quota: "Always Free 额度", card: "需绑卡验证", balance: "—", expiry: "—", reset: "月度", evidence: ["连通：控制台 200（只读）", "SSH 22 可达（未登录）", "Always Free 条款：长期闲置可回收"] };
    } else if (/colab|kaggle|notebook/.test(text) || kind === "ai-pc") {
      profile = { name: profile.name || "Notebook 新资源", vendor: "Notebook 宿主", os: "Ubuntu · Notebook", region: "待确认", protocol: "HTTP", charge: "免费", term: "周期重置", keepalive: "无", idle: "释放", supply: "尽力而为", quota: "每日/每周动态", card: "无需绑卡", balance: "动态额度", expiry: "—", reset: "每日/每周", evidence: ["连通：Notebook API 200", "GPU 空闲会释放", "配额按周期重置"] };
    } else if (/runpod|gpu|modal|vast|lambda/.test(text) || kind === "compute") {
      profile = { name: profile.name || "GPU 新算力", vendor: "GPU 租用", os: "CUDA", region: "待确认", protocol: "REST + SSH", charge: "按量", term: "余额用尽", keepalive: "无", idle: "停机", supply: "承诺", quota: "按秒计费", card: "需绑定支付", balance: "待确认", expiry: "—", reset: "—", evidence: ["连通：API 200（只读）", "定价端点：按秒计费", "闲置策略：15 秒停机"] };
    } else if (/cloudflare|worker|hf|space|ollama/.test(text) || kind === "service" || kind === "cloud") {
      profile = { name: profile.name || "托管服务", vendor: "托管服务", os: "Runtime", region: "全球", protocol: "HTTP", charge: "免费", term: "周期重置", keepalive: "无", idle: "休眠", supply: "尽力而为", quota: "每日额度", card: "无需绑卡", balance: "—", expiry: "—", reset: "每日", evidence: ["连通：HTTP 200", "免费层每日额度", "闲置会休眠，可唤醒"] };
    } else if (/credit|积分|试用/.test(text) || kind === "credit") {
      profile = { name: profile.name || "积分新资源", vendor: "额度/积分", os: "API", region: "待确认", protocol: "OpenAI 兼容", charge: "积分", term: "固定到期", keepalive: "无", idle: "常驻", supply: "承诺", quota: "按 token 扣减", card: "待确认", balance: "待确认", expiry: "待确认", reset: "不复位", evidence: ["连通：API 200（只读）", "余额端点可读", "有固定到期日"] };
    }
    const rec = RECIPES.find((r) => r.charge === profile.charge && r.term === profile.term && r.keepalive === profile.keepalive) || RECIPES[0];
    window.__probe = { profile, rec, kind, url };
    openModal(sheetHead("探测结果 · " + profile.name, "以下为只读探测到的证据；带「待确认」的项需要你补，原型不会替你猜。") +
      '<div class="impactlist">' +
      '<div class="impactrow">' + ic("check", 14) + '<div><b>类型</b><span>' + k.name + ' · ' + esc(profile.protocol) + '</span></div></div>' +
      '<div class="impactrow">' + ic("gauge", 14) + '<div><b>计费</b><span>' + esc(profile.charge) + ' · ' + esc(profile.term) + ' · ' + esc(profile.quota) + ' · ' + esc(profile.card) + '</span></div></div>' +
      '<div class="impactrow">' + ic("refresh", 14) + '<div><b>保活（防回收）</b><span>' + esc(profile.keepalive) + ' · ' + esc(keepMethod(profile.keepalive)) + ' · 闲置 ' + esc(profile.idle) + '</span></div></div>' +
      '<div class="impactrow">' + ic("clock", 14) + '<div><b>到期 / 余额</b><span>' + esc(profile.expiry) + ' · ' + esc(profile.balance) + ' · 重置 ' + esc(profile.reset) + '</span></div></div>' +
      '<div class="impactrow">' + ic("info", 14) + '<div><b>探测证据</b><span>' + profile.evidence.map(esc).join(" · ") + '</span></div></div>' +
      '</div>' +
      '<div class="callout' + (profile.keepalive !== "无" ? " warn" : "") + '">' + ic("shield", 13) + '<div>' +
      (profile.keepalive !== "无" ? '<b>加入后纳入自动保活。</b>按「' + esc(profile.keepalive) + '」定时只读 ping / 提醒登录，避免被回收；' + (S.keepaliveOn ? "总开关已开。" : "总开关当前关，加入后需打开。") : '无需保活。') + '</div></div>' +
      '<div class="sheetacts"><button class="text action" data-act="modal-close">取消</button>' +
      '<button class="text action primary" data-act="confirm-add">确认加入</button></div>');
  }
  function confirmAdd() {
    const p = window.__probe; if (!p) return closeModal();
    const { profile, rec, kind, url } = p;
    const id = "new-" + Date.now().toString(36);
    const a = {
      id, name: profile.name, letter: "＋", c1: "#4f46e5", c2: "#312e81",
      kind, vendor: profile.vendor, vletter: "?", vcolor: "#4f46e5",
      os: profile.os, region: profile.region,
      status: "verifying", statusLabel: "验证中", tone: "warn", issue: false, reminder: false,
      desc: "新加入 · 探测建档", privacy: "认证方式待确认 · 不显示密码/密钥",
      auth: { kind: "待确认", label: "认证方式待确认", account: "—", verified: now(), toggleable: false },
      showLogin: false,
      specs: [{ i: "cpu", l: "CPU", v: "待确认", plain: true }, { i: "mem", l: "内存", v: "待确认", plain: true },
        { i: "disk", l: "磁盘", v: "待确认", plain: true }, { i: "gpu", l: "GPU", v: "待确认", plain: true }],
      tags: rec.tags.slice(), recipeId: rec.id, recipe: rec.name,
      billing: { charge: profile.charge, term: profile.term, keepalive: profile.keepalive, idle: profile.idle, quota: profile.quota,
        supply: profile.supply, card: profile.card, line: profile.evidence[0], icon: rec.icon, tone: rec.tone,
        price: "—", expiry: profile.expiry, balance: profile.balance, reset: profile.reset, note: "探测建档：带「待确认」的项请人工补。" },
      access: { console: url || "—", api: "—", ssh: "—", protocols: [profile.protocol], keyRef: "待确认", account: "—", verified: now() },
      purposes: ["新加入"], links: { provider: "—", models: [], agents: [], plugins: [], mcp: "—" },
      lastCall: now() + " · 探测 · 200", updated: now(), snap: now(), healthTone: "warn", healthLabel: "待确认",
      healthNote: profile.evidence.join(" · "), drift: "", next: now(), nextNote: profile.keepalive !== "无" ? "首次保活" : "配置确认",
      kpi: { balance: profile.balance, balanceSub: "探测值", next: now(), nextSub: "配置确认", links: "0 处", linksSub: "未关联" },
      order: 99, expiryRank: 5000, snaps: [{ d: now().slice(0, 5), t: "warn" }],
      history: [{ d: now(), f: "探测建档", from: "—", to: "只读探测通过", why: profile.evidence.join(" · "), by: "探测", kind: "auto" }],
    };
    ASSET.push(a);
    S.openRow = id; S.selected = id; S.type = "all"; S.bill = "all"; S.q = ""; S.attention = false;
    closeModal(); S.view = "list"; paint(0);
    requestAnimationFrame(() => {
      const row = $('.asset[data-act="row:' + id + '"]');
      if (row) row.scrollIntoView({ block: "center" });
    });
    toast(a.name + " 已加入 · " + (profile.keepalive !== "无" ? "按「" + profile.keepalive + "」纳入自动保活" : "无需保活"));
  }

  // ---------- modal ----------
  function openModal(body) { modal.innerHTML = '<div class="sheet" role="dialog" aria-modal="true">' + body + '</div>'; modal.hidden = false; }
  function closeModal() { modal.hidden = true; modal.innerHTML = ""; }
  function sheetHead(title, sub) {
    return '<div class="sheethead"><h2>' + esc(title) + '</h2><button class="iconbtn" data-act="modal-close">' + ic("close", 14) + '</button></div>' +
      (sub ? '<p class="sub">' + esc(sub) + '</p>' : "");
  }
  function openAbout() {
    openModal(sheetHead("资源库 › 服务器 · 原型", "静态原型，示意数据；不读写 ~/.config/magpie，不连接任何供应商。") +
      '<div class="impactlist">' +
      '<div class="impactrow">' + ic("info", 14) + '<div><b>贴合 magpie 页面</b><span>用 magpie 的颜色 token、一像素分隔列表、分段控件、细线卡片；不是手机 App 的仿制。</span></div></div>' +
      '<div class="impactrow">' + ic("gauge", 14) + '<div><b>分类只按形态</b><span>6 种形态回答「拿到什么」；计费拆成付费方式/有效期/保活/闲置/配额/供给六条轴。</span></div></div>' +
      '<div class="impactrow">' + ic("clock", 14) + '<div><b>状态手工，快照自动</b><span>快照不覆盖状态；不一致显示 ≠，采纳/保留由你选。</span></div></div>' +
      '<div class="impactrow">' + ic("shield", 14) + '<div><b>只存引用</b><span>密钥只到 keyRef；页面、快照、导出、备份都不带值。</span></div></div>' +
      '</div><div class="sheetacts"><a class="text action" href="README.md" target="_blank">README</a><a class="text action" href="设计说明.md" target="_blank">设计说明</a><button class="text action primary" data-act="modal-close">知道了</button></div>');
  }
  function openEdit(id) {
    const a = byId(id); if (!a) return;
    const kindOpts = Object.keys(KIND).map((k) => '<option value="' + k + '"' + (a.kind === k ? " selected" : "") + '>' + KIND[k].name + '</option>').join("");
    const recipeOpts = RECIPES.map((r) => '<option value="' + r.id + '"' + (a.recipeId === r.id ? " selected" : "") + '>' + esc(r.name) + '</option>').join("");
    const keepOpts = KEEP.map((k) => '<option' + (a.billing.keepalive === k ? " selected" : "") + '>' + esc(k) + '</option>').join("");
    openModal(sheetHead("编辑「" + a.name + "」", "只改元数据；密钥值不在这里，也不会被保存。") +
      '<div class="form" id="editform" data-id="' + a.id + '">' +
      '<div class="field2"><label>名称</label><input id="ed-name" value="' + esc(a.name) + '"></div>' +
      '<div class="formgrid"><div class="field2"><label>形态</label><select id="ed-kind">' + kindOpts + '</select></div>' +
      '<div class="field2"><label>计费原型</label><select id="ed-recipe">' + recipeOpts + '</select></div></div>' +
      '<div class="formgrid"><div class="field2"><label>到期</label><input id="ed-exp" value="' + esc(a.billing.expiry) + '"><span class="hint">日期按供应商时区；没有写 —</span></div>' +
      '<div class="field2"><label>保活要求</label><select id="ed-keep">' + keepOpts + '</select></div></div>' +
      '<label class="check"><input id="ed-login" type="checkbox"' + (a.showLogin ? " checked" : "") + '> 显示账号标识（永不显示密码/密钥值）</label>' +
      '</div><div class="sheetacts"><button class="text action" data-act="modal-close">取消</button><button class="text action primary" data-act="save-edit">保存变更</button></div>');
  }
  function saveEdit() {
    const a = byId($("#editform")?.dataset.id); if (!a) return closeModal();
    const name = $("#ed-name").value.trim(); if (!name) { toast("名称不能空"); return; }
    const kind = $("#ed-kind").value, rid = $("#ed-recipe").value, exp = $("#ed-exp").value.trim() || "—", keep = $("#ed-keep").value, login = $("#ed-login").checked;
    const r = recipeOf(rid), changes = [];
    if (a.name !== name) changes.push("名称");
    if (a.kind !== kind) changes.push("形态");
    if (a.recipeId !== rid) changes.push("计费");
    if (a.billing.expiry !== exp) changes.push("到期");
    if (a.billing.keepalive !== keep) changes.push("保活");
    a.name = name; a.kind = kind; a.recipeId = rid; a.recipe = r.name;
    a.billing.charge = r.charge; a.billing.term = r.term; a.billing.keepalive = keep; a.billing.idle = r.idle;
    a.billing.supply = r.supply; a.billing.line = r.line; a.billing.expiry = exp; a.tags = r.tags.slice();
    a.showLogin = login; a.updated = now();
    a.history.unshift({ d: now(), f: "手工编辑", from: changes.length + " 项", to: changes.join("、") || "无变化", why: "用户改的", by: "你", kind: "user" });
    closeModal(); paint(0); toast(changes.length ? "已保存 " + changes.length + " 项变更" : "没有变化");
  }
  function openDelete(id) {
    const a = byId(id); if (!a) return;
    const links = [];
    if (a.links.provider !== "—") links.push("网关 " + a.links.provider);
    if (a.links.models.length) links.push("模型 " + a.links.models.join("、"));
    if (a.links.agents.length) links.push("Agent " + a.links.agents.join("、"));
    if (a.links.mcp !== "—") links.push("MCP " + a.links.mcp);
    openModal(sheetHead("移除「" + a.name + "」？", "不会撤销供应商账号或密钥；只处理这份台账。") +
      '<div class="impactlist"><div class="impactrow">' + ic("link", 14) + '<div><b>还会被这些地方引用</b><span>' + esc(links.length ? links.join(" · ") : "没有关联") + '</span></div></div>' +
      '<div class="impactrow">' + ic("info", 14) + '<div><b>归档（推荐）</b><span>停止保活/探测/快照；保留变更 12 个月；随时可恢复。</span></div></div></div>' +
      '<div class="sheetacts"><button class="text action" data-act="modal-close">取消</button><button class="text action primary" data-act="confirm-archive:' + a.id + '">归档</button><button class="text danger" data-act="confirm-delete:' + a.id + '">删除记录</button></div>');
  }
  function openImpact(id) {
    const a = byId(id); if (!a) return;
    const rows = [
      ["网关供应商", a.links.provider === "—" ? "未关联" : a.links.provider, "下一次请求生效；进行中的不迁移。"],
      ["模型", a.links.models.join("、") || "未关联", "路由里命名这些模型的规则会跟着改。"],
      ["Agent", a.links.agents.join("、") || "未关联", "下次启动/重连读到新地址。"],
      ["插件", a.links.plugins.join("、") || "未关联", "插件宿主下一次调用读取。"],
      ["MCP", a.links.mcp === "—" ? "未关联" : a.links.mcp, "下一次重连 MCP 才读到新 URL。"],
    ];
    openModal(sheetHead("「" + a.name + "」的影响面", "按「下一次谁读到」排序。") +
      '<div class="impactlist">' + rows.map(([k, v, why]) => '<div class="impactrow">' + ic("link", 14) + '<div><b>' + k + '：' + esc(v) + '</b><span>' + esc(why) + '</span></div></div>').join("") + '</div>' +
      '<div class="callout warn">' + ic("alert", 13) + '<div>删除不会撤销供应商侧。先解绑网关/Agent/MCP/插件，再去供应商控制台取消订阅或撤销密钥。</div></div>' +
      '<div class="sheetacts"><button class="text action primary" data-act="modal-close">关闭</button></div>');
  }
  function openAllHistory(id) {
    const a = byId(id); if (!a) return;
    openModal(sheetHead(a.name + " · " + a.history.length + " 条", "只追加，不覆盖；计费旧版本保留。") +
      '<div class="impactlist">' + a.history.map((h) => '<div class="impactrow">' + ic(h.kind === "auto" ? "clock" : "edit", 14) +
        '<div><b>' + esc(h.d) + ' · ' + esc(h.f) + ' · ' + esc(h.by) + '</b><span>' + esc(h.from) + ' → ' + esc(h.to) + '<br>' + esc(h.why) + '</span></div></div>').join("") + '</div>' +
      '<div class="sheetacts"><button class="text action primary" data-act="modal-close">关闭</button></div>');
  }
  function openMenu(id) {
    const a = byId(id); if (!a) return;
    openModal(sheetHead(a.name, "原型里的更多动作；不会外发。") +
      '<div class="impactlist">' +
      '<button class="impactrow" data-act="impact:' + a.id + '">' + ic("gauge", 14) + '<div><b>查看影响面</b><span>下一次谁读到新值</span></div></button>' +
      '<button class="impactrow" data-act="allhistory:' + a.id + '">' + ic("clock", 14) + '<div><b>全部变更</b><span>' + a.history.length + ' 条</span></div></button>' +
      '<button class="impactrow" data-act="toast:已复制脱敏 JSON（原型）">' + ic("download", 14) + '<div><b>导出脱敏 JSON</b><span>不含密钥值，账号掩码</span></div></button>' +
      '<button class="impactrow" data-act="archive:' + a.id + '">' + ic("info", 14) + '<div><b>归档</b><span>可恢复，停止巡检</span></div></button>' +
      '<button class="impactrow" data-act="del:' + a.id + '">' + ic("trash", 14) + '<div><b>删除记录</b><span>不撤销供应商账号或密钥</span></div></button>' +
      '</div><div class="sheetacts"><button class="text action" data-act="modal-close">关闭</button></div>');
  }

  function openFilters() {
    const base = S.type === "all" ? ASSET : ASSET.filter((a) => a.kind === S.type);
    const f = window.__filters = window.__filters && window.__filters.type === S.type
      ? window.__filters
      : { type: S.type, bill: S.bill, sort: S.sort, attention: S.attention, showArchived: S.showArchived };
    openModal(sheetHead("筛选与排序", "把低频条件收在这里；主工具栏只留搜索和添加。") +
      '<div class="form">' +
      '<div class="field2"><label>计费标签</label><div class="chipset" id="f-bill">' +
        '<button class="chip' + (f.bill === "all" ? " on" : "") + '" data-act="f-bill:all">全部</button>' +
        BILLS.map((b) => {
          const n = base.filter((a) => a.tags.includes(b)).length;
          if (!n && f.bill !== b) return "";
          return '<button class="chip' + (f.bill === b ? " on" : "") + '" data-act="f-bill:' + b + '">' + esc(b) + ' <i>' + n + '</i></button>';
        }).join("") + '</div></div>' +
      '<div class="formgrid"><div class="field2"><label>排序</label><select id="f-sort">' +
        [["default", "默认"], ["expiry", "到期优先"], ["status", "状态优先"]].map(([id, n]) =>
          '<option value="' + id + '"' + (f.sort === id ? " selected" : "") + '>' + n + '</option>').join("") + '</select></div>' +
      '<div class="field2"><label>范围</label><label class="check" style="height:28px"><input id="f-attention" type="checkbox"' + (f.attention ? " checked" : "") + '> 只看需留意</label></div></div>' +
      '<label class="check"><input id="f-archived" type="checkbox"' + (f.showArchived ? " checked" : "") + '> 显示已归档</label>' +
      '</div><div class="sheetacts"><button class="text action" data-act="modal-close">取消</button>' +
      '<button class="text action primary" data-act="apply-filters">应用</button></div>');
  }
  function applyFilters() {
    S.bill = window.__filters?.bill ?? S.bill;
    S.sort = $("#f-sort")?.value || "default";
    S.attention = !!$("#f-attention")?.checked;
    S.showArchived = !!$("#f-archived")?.checked;
    window.__filters = null;
    closeModal(); paint(0);
  }
  function openMoreMenu() {
    openModal(sheetHead("更多", "低频操作放在这里，主工具栏保持安静。") +
      '<div class="impactlist">' +
      '<button class="impactrow" data-act="view:matrix">' + ic("gauge", 14) + '<div><b>分类矩阵</b><span>形态 × 计费 × 生命周期</span></div></button>' +
      '<button class="impactrow" data-act="view:flows">' + ic("link", 14) + '<div><b>变更场景</b><span>调用以后谁读到了新值</span></div></button>' +
      '<button class="impactrow" data-act="view:fields">' + ic("info", 14) + '<div><b>字段与落点</b><span>数据模型 / 存储 / API</span></div></button>' +
      '<button class="impactrow" data-act="snapshot:all">' + ic("camera", 14) + '<div><b>记录今日快照</b><span>只记录，不改变手工状态</span></div></button>' +
      '<button class="impactrow" data-act="toggle-archived">' + ic("clock", 14) + '<div><b>' + (S.showArchived ? "隐藏" : "显示") + '已归档</b><span>归档资源默认不占列表</span></div></button>' +
      '<button class="impactrow" data-act="toast:已导出脱敏 JSON（原型）">' + ic("download", 14) + '<div><b>导出脱敏 JSON</b><span>不含密钥值，账号掩码</span></div></button>' +
      '</div><div class="sheetacts"><button class="text action" data-act="modal-close">关闭</button></div>');
  }

  // ---------- actions ----------
  function paintList() {
    if (S.view !== "list") return;
    const list = visible();
    const el = $("#assetlist");
    if (el) el.innerHTML = list.length ? list.map(cardHTML).join("") : emptyHTML();
    const note = $(".toolbar-note");
    if (note) note.textContent = summary(list);
    const oldNotice = $(".notice");
    const newNotice = alertsHTML();
    if (oldNotice) {
      if (newNotice) oldNotice.outerHTML = newNotice;
      else oldNotice.remove();
    } else if (newNotice) {
      const listEl = $("#assetlist");
      if (listEl) listEl.insertAdjacentHTML("beforebegin", newNotice);
    }
    if (S.annot) buildAnnot();
  }
  function setType(id) { S.type = id; if (S.bill !== "all" && countBill(S.bill) === 0) S.bill = "all"; S.view = "list"; paint(0); }
  function setBill(tag) { S.bill = (tag !== "all" && S.bill === tag) ? "all" : tag; paint(0); }
  function doSnapshot(ids) {
    const list = ids.map(byId).filter(Boolean); if (!list.length) { toast("没有可记录的资源"); return; }
    const t = now(), day = t.slice(0, 5);
    for (const a of list) {
      const tone = a.status === "archived" ? "dim" : a.healthTone === "bad" ? "fail" : a.healthTone === "warn" ? "warn" : a.healthTone === "dim" ? "dim" : "ok";
      a.snaps = [...a.snaps.filter((s) => s.d !== day), { d: day, t: tone }].slice(-7);
      a.snap = t; a.updated = t;
      a.history.unshift({ d: t, f: "快照", from: "—", to: a.healthLabel + " · 手工记录", why: "用户点了记录今日快照", by: "你", kind: "user" });
    }
    paint($(".scrollable")?.scrollTop || 0);
    toast(list.length === 1 ? "已记录「" + list[0].name + "」的快照" : "已记录 " + list.length + " 个资源的今日快照");
  }
  function adopt(id) {
    const a = byId(id); if (!a || !a.driftTo) return;
    const from = a.statusLabel;
    a.status = a.driftTo.status; a.statusLabel = a.driftTo.statusLabel; a.tone = "warn";
    a.issue = a.status === "limited" || a.status === "sleeping"; a.alert = ""; a.drift = "";
    a.history.unshift({ d: now(), f: "状态", from, to: a.statusLabel, why: "用户采纳了快照差异", by: "你", kind: "user" });
    paint(0); toast("已采纳快照：状态改为「" + a.statusLabel + "」");
  }
  function keep(id) {
    const a = byId(id); if (!a) return;
    a.driftDismissed = true;
    a.history.unshift({ d: now(), f: "快照差异", from: a.drift, to: "已保留手工状态", why: "用户选择保留手工；差异仍记录", by: "你", kind: "user" });
    paint(0); toast("已保留手工状态");
  }
  function toggleLogin(id) {
    const a = byId(id); if (!a || !a.auth.toggleable) return;
    a.showLogin = !a.showLogin;
    a.privacy = a.auth.label + (a.showLogin ? " · 只显示账号标识，不显示密码/密钥" : " · 登录信息不展示");
    a.history.unshift({ d: now(), f: "账号展示", from: a.showLogin ? "隐藏" : "显示", to: a.showLogin ? "显示" : "隐藏", why: "只改页面展示，不改凭据", by: "你", kind: "user" });
    paint($(".scrollable")?.scrollTop || 0); toast(a.showLogin ? "已显示脱敏账号标识" : "已隐藏账号标识");
  }
  function archive(id) {
    const a = byId(id); if (!a) return;
    a.archivedFrom = a.status; a.status = "archived"; a.statusLabel = "已归档"; a.tone = "archived";
    a.issue = false; a.reminder = false; a.alert = ""; a.next = "—"; a.nextNote = "停止巡检";
    a.history.unshift({ d: now(), f: "状态", from: "活跃 / 受限", to: "已归档", why: "停止保活、探测和快照；历史保留", by: "你", kind: "user" });
    closeModal(); S.view = "detail"; paint(0); toast("已归档；可随时恢复");
  }
  function restore(id) {
    const a = byId(id); if (!a) return;
    a.status = a.archivedFrom || "active"; a.statusLabel = label(a.status); a.tone = tone(a.status);
    a.issue = a.status === "limited" || a.status === "sleeping" || a.status === "expired";
    a.next = a.archivedNext || "12/01 12:00"; a.nextNote = a.archivedNextNote || "自动快照";
    a.history.unshift({ d: now(), f: "状态", from: "已归档", to: a.statusLabel, why: "用户恢复资源；巡检重新开始", by: "你", kind: "user" });
    paint(0); toast("已恢复「" + a.name + "」");
  }
  function remove(id) {
    const i = ASSET.findIndex((a) => a.id === id); if (i < 0) return;
    const name = ASSET[i].name; ASSET.splice(i, 1);
    if (S.selected === id) S.selected = ASSET[0]?.id || "";
    closeModal(); S.view = "list"; paint(0); toast("已从原型移除「" + name + "」；刷新可恢复");
  }

  // ---------- events ----------
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-act]"); if (!b) return;
    const act = b.getAttribute("data-act"); if (act === "none") return;
    const [verb, ...rest] = act.split(":"); const arg = rest.join(":");
    switch (verb) {
      case "view": S.view = arg; paint(0); break;
      case "size": S.size = arg === "roomy" ? "roomy" : "compact"; paint($(".scrollable")?.scrollTop || 0); break;
      case "theme": S.theme = S.theme === "dark" ? "light" : "dark"; paint($(".scrollable")?.scrollTop || 0); break;
      case "annot": S.annot = !S.annot; stage.classList.toggle("annot", S.annot); syncProto(); if (S.annot) buildAnnot(); else hideAnnot(); break;
      case "type": setType(arg); break;
      case "bill": setBill(arg); break;
      case "sort": S.sort = arg; paint(0); break;
      case "attention": S.attention = !S.attention; paint(0); break;
      case "filters": openFilters(); break;
      case "f-bill": if (window.__filters) { window.__filters.bill = arg; openFilters(); } break;
      case "more-menu": openMoreMenu(); break;
      case "alerts-toggle": S.alertsOpen = !S.alertsOpen; paintList(); break;
      case "toggle-archived": S.showArchived = !S.showArchived; closeModal(); paint(0); break;
      case "reset": S.type = "all"; S.bill = "all"; S.q = ""; S.attention = false; S.sort = "default"; S.showArchived = false; S.alertsOpen = false; paint(0); break;
      case "clear-q": S.q = ""; { const qi = $("#q"); if (qi) qi.value = ""; const c = $(".field.search .clear"); if (c) c.hidden = true; } paintList(); break;
      case "open": S.listTop = $(".scrollable")?.scrollTop || 0; S.selected = arg; S.view = "detail"; paint(0); break;
      case "row": {
        S.openRow = S.openRow === arg ? null : arg; S.selected = arg;
        const top = $(".scrollable")?.scrollTop || 0;
        paint(top);
        // keep the row just opened in view: an expanded row is taller than before
        if (S.openRow) requestAnimationFrame(() => {
          const row = $('.asset[data-act="row:' + arg + '"]');
          if (row && row.getBoundingClientRect().bottom > window.innerHeight - 150) row.scrollIntoView({ block: "center" });
        });
        break;
      }
      case "keepalive": runKeepalive(arg); break;
      case "toggle-keepalive": toggleKeepalive(); break;
      case "back": S.view = "list"; paint(S.listTop); break;
      case "snapshot": doSnapshot(arg === "all" ? visible().map((a) => a.id) : [arg]); break;
      case "adopt": adopt(arg); break;
      case "keep": keep(arg); break;
      case "toggle-login": toggleLogin(arg); break;
      case "archive": openDelete(arg); break;
      case "confirm-archive": archive(arg); break;
      case "restore": restore(arg); break;
      case "del": openDelete(arg); break;
      case "confirm-delete": remove(arg); break;
      case "edit": openEdit(arg); break;
      case "save-edit": saveEdit(); break;
      case "apply-filters": applyFilters(); break;
      case "menu": openMenu(arg); break;
      case "impact": openImpact(arg); break;
      case "allhistory": openAllHistory(arg); break;
      case "add": openAdd(); break;
      case "probe": probeAdd(); break;
      case "confirm-add": confirmAdd(); break;
      case "about": openAbout(); break;
      case "modal-close": closeModal(); break;
      case "ann": jumpAnn(arg); break;
      case "toast": toast(arg); break;
      default: break;
    }
  });
  document.addEventListener("input", (e) => {
    if (e.target.id !== "q") return;
    S.q = e.target.value;
    const c = $("#q")?.parentElement?.querySelector(".clear"); if (c) c.hidden = !S.q;
    paintList();
  });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && !modal.hidden) closeModal(); });
  modal.addEventListener("click", (e) => { if (e.target === modal) closeModal(); });

  document.documentElement.dataset.theme = S.theme;
  paint(0);
  window.__proto = { S, ASSET, KIND, RECIPES, AXES, FIELDS, FLOWS, CALLS, visible };
})();
