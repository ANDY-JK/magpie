// The Doctor page: one place for the gateway's safety, performance and load,
// plus this machine's own load and the models' health. It is a report, not a
// control panel: every number here is read, and every change is made in the
// page that owns it (Providers, Settings, Plugins, Usage, Metrics).
//
// Five second-level tabs, one job each:
//   verdict     — is the gateway usable now, and what is worth doing first
//   security    — who can reach the gateway, which keys are resting, what
//                 sensitive data is masked, what plugins are installed
//   performance — success rate, latency, failure causes, congestion
//   host        — this process's memory, CPU and goroutines, this machine
//   models      — each model's capabilities, speed and stability
//
// The page reads itself again every 45 seconds while it is in sight, and the
// window coming back reads it again quietly. Its words live in i18n.js beside
// this file.
magpie.plugin("doctor", (ctx) => {
  let page = null, reading = null;
  let lastProviders = [], lastCatalogs = [], lastGateway = null, lastUnmoved = [];
  // what the last read kept, so a tab switched to after its read draws
  const seen = {
    settings: null, busy: null, proc: null, rank: null, rows: [], total: 0,
    hourly: null, mask: null, keys: null, plugs: null, speeds: null,
  };
  // the period the performance and verdict tabs read; the ledger's month is
  // what "lately" meant before, and stays the default
  const DR_PERIODS = [["today", "Today"], ["7d", "7 days"], ["30d", "30 days"]];
  let period = "30d";

  ctx.slots.add("page", {
    key: "doctor",
    title: "Doctor",
    html: `
  <div class="dr-tabs segs" id="drTabs" role="tablist" aria-label="Doctor">
    <button type="button" role="tab" class="opt on" data-dr="verdict"></button>
    <button type="button" role="tab" class="opt" data-dr="security"></button>
    <button type="button" role="tab" class="opt" data-dr="performance"></button>
    <button type="button" role="tab" class="opt" data-dr="host"></button>
    <button type="button" role="tab" class="opt" data-dr="models"></button>
  </div>

  <div class="dr-part" id="drPart-verdict" data-dr-part="verdict">
    <div class="dr-head">
      <div class="dr-title"><b id="drVerdictTitle"></b><span class="hint" id="drVerdictSub"></span></div>
      <span class="grow"></span>
      <span class="dr-read" id="drRead"></span>
      <button class="text action" id="drCopyDiag" type="button"></button>
      <button class="text action" id="drReload" type="button"></button>
    </div>
    <div class="dr-cards" id="drCards"></div>
    <p class="hint dr-health" id="drHealth" hidden></p>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drTopHead"></span></div>
      <div class="list" id="drTop"></div>
      <p class="hint dr-none" id="drNoTop" hidden></p>
    </section>
    <p class="hint dr-note" id="drVerdictNote"></p>
  </div>

  <div class="dr-part" id="drPart-security" data-dr-part="security" hidden>
    <div class="dr-head">
      <div class="dr-title"><b id="drSecTitle"></b><span class="hint" id="drSecSub"></span></div>
      <span class="grow"></span>
      <button class="text action" id="drSecReload" type="button"></button>
    </div>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drEntryHead"></span></div>
      <div class="list" id="drEntry"></div>
    </section>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drRestHead"></span><span class="grow"></span><span class="dr-count" id="drRestCount"></span></div>
      <div class="list" id="drRests"></div>
      <p class="hint dr-none" id="drNoRests" hidden></p>
    </section>
    <section class="dr-sec" id="drIdleSec">
      <div class="dr-sec-head"><span class="label" id="drIdleHead"></span><span class="grow"></span><span class="dr-count" id="drIdleCount"></span></div>
      <div class="list" id="drIdle"></div>
    </section>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drMaskHead"></span><span class="grow"></span></div>
      <div class="list" id="drMask"></div>
    </section>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drPlugHead"></span><span class="grow"></span></div>
      <div class="list" id="drPlug"></div>
    </section>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drKeysHead"></span><span class="grow"></span></div>
      <div class="list" id="drKeys"></div>
    </section>
    <p class="hint dr-note" id="drSecNote"></p>
    <div id="drMaskHost"></div>
  </div>

  <div class="dr-part" id="drPart-performance" data-dr-part="performance" hidden>
    <div class="dr-head">
      <div class="dr-title"><b id="drPerfTitle"></b><span class="hint" id="drPerfSub"></span></div>
      <span class="grow"></span>
      <button class="text action" id="drPerfReload" type="button"></button>
    </div>
    <div class="dr-per segs" id="drPeriod" role="tablist"></div>
    <div class="dr-stats" id="drPerfStats"></div>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drBusyHead"></span></div>
      <div class="list" id="drBusy"></div>
    </section>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drFailHead"></span><span class="grow"></span><span class="dr-count" id="drFailCount"></span></div>
      <div class="list" id="drFails"></div>
      <p class="hint dr-none" id="drNoFails" hidden></p>
    </section>
    <p class="hint dr-note" id="drPerfNote"></p>
  </div>

  <div class="dr-part" id="drPart-host" data-dr-part="host" hidden>
    <div class="dr-head">
      <div class="dr-title"><b id="drHostTitle"></b><span class="hint" id="drHostSub"></span></div>
      <span class="grow"></span>
      <button class="text action" id="drHostReload" type="button"></button>
    </div>
    <div class="dr-stats" id="drHostStats"></div>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drProcHead"></span></div>
      <div class="list" id="drProc"></div>
    </section>
    <div class="dr-sec-head"><span class="label" id="drHostNote"></span></div>
    <div id="drMetricsHost"></div>
  </div>

  <div class="dr-part" id="drPart-models" data-dr-part="models" hidden>
    <div class="dr-head">
      <div class="dr-title"><b id="drModelTitle"></b><span class="hint" id="drModelSub"></span></div>
      <span class="grow"></span>
      <input class="dr-model-search" id="drModelSearch" type="search" hidden />
      <button class="text action" id="drModelReload" type="button"></button>
    </div>
    <p class="hint dr-legend" id="drModelLegend"></p>
    <div class="dr-model-list" id="drModelList"></div>
    <p class="hint dr-none" id="drNoProviders" hidden></p>
    <p class="hint dr-none" id="drNoModelMatch" hidden></p>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drQuotaHead"></span><span class="grow"></span></div>
      <div class="list" id="drQuota"></div>
    </section>
  </div>

  <div class="plugin-slot" data-slot="doctor" hidden></div>`,
    mount(main) {
      page = main;
      const tabNames = {
        verdict: "Doctor tab: Verdict", security: "Doctor tab: Security", performance: "Doctor tab: Performance",
        host: "Doctor tab: This machine", models: "Doctor tab: Models",
      };
      for (const b of main.querySelectorAll("#drTabs button")) b.textContent = t(tabNames[b.dataset.dr]);
      main.querySelector("#drVerdictTitle").textContent = t("Doctor tab: Verdict");
      main.querySelector("#drVerdictSub").textContent = t("Is the gateway usable now, and what is worth doing first");
      main.querySelector("#drTopHead").textContent = t("Worth doing first");
      main.querySelector("#drNoTop").textContent = t("Nothing needs doing right now.");
      main.querySelector("#drVerdictNote").textContent = t("This page only reports. Every change is made in the page that owns it.");
      main.querySelector("#drSecTitle").textContent = t("Doctor tab: Security");
      main.querySelector("#drSecSub").textContent = t("Who can reach the gateway, which keys rest, what is masked, which plugins are installed");
      main.querySelector("#drEntryHead").textContent = t("Entry points");
      main.querySelector("#drRestHead").textContent = t("Resting now");
      main.querySelector("#drIdleHead").textContent = t("Not in use");
      main.querySelector("#drMaskHead").textContent = t("Sensitive data and masking");
      main.querySelector("#drPlugHead").textContent = t("Plugin safety");
      main.querySelector("#drKeysHead").textContent = t("Allow list and callers");
      main.querySelector("#drNoRests").textContent = t("Nothing is resting now.");
      main.querySelector("#drSecNote").textContent = t("A resting key or account is asked again by the gateway on its own; nothing here changes it.");
      main.querySelector("#drPerfTitle").textContent = t("Doctor tab: Performance");
      main.querySelector("#drPerfSub").textContent = t("Did the requests succeed, how fast, and whose fault the failures are");
      main.querySelector("#drBusyHead").textContent = t("At this moment");
      main.querySelector("#drFailHead").textContent = t("Failed lately");
      main.querySelector("#drNoFails").textContent = t("Nothing failed lately.");
      main.querySelector("#drPerfNote").textContent = t("The full ledger lives in Usage; this page names the causes.");
      main.querySelector("#drHostTitle").textContent = t("Doctor tab: This machine");
      main.querySelector("#drHostSub").textContent = t("What magpie holds and spends on this computer");
      main.querySelector("#drProcHead").textContent = t("What is not collected");
      main.querySelector("#drHostNote").textContent = t("The Metrics page has the same numbers and the per-request detail.");
      main.querySelector("#drModelTitle").textContent = t("Doctor tab: Models");
      main.querySelector("#drModelSub").textContent = t("Each provider's models, their answers and capabilities; test buttons send real requests.");
      main.querySelector("#drModelLegend").textContent = t("T tools · V vision · S streaming; the first token and the output speed come from this week's streamed replies");
      main.querySelector("#drModelReload").textContent = t("Read again");
      main.querySelector("#drNoProviders").textContent = t("No provider has models to show.");
      main.querySelector("#drQuotaHead").textContent = t("Quotas and balances");
      main.querySelector("#drReload").textContent = t("Read again");
      main.querySelector("#drSecReload").textContent = t("Read again");
      main.querySelector("#drPerfReload").textContent = t("Read again");
      main.querySelector("#drHostReload").textContent = t("Read again");
      main.querySelector("#drCopyDiag").textContent = t("Copy diagnosis");
      main.querySelector("#drModelSearch").placeholder = t("Search models");
      main.querySelector("#drReload").onclick = () => load(true);
      main.querySelector("#drSecReload").onclick = () => load(true);
      main.querySelector("#drPerfReload").onclick = () => load(true);
      main.querySelector("#drHostReload").onclick = () => load(true);
      main.querySelector("#drModelReload").onclick = () => load(true);
      main.querySelector("#drCopyDiag").onclick = copyDiag;
      main.querySelector("#drModelSearch").oninput = () => drawModelTab(lastProviders);
      for (const b of main.querySelectorAll("#drTabs button")) b.onclick = () => switchPart(b.dataset.dr);
    },
    open() {
      load();
      const wanted = window.doctorPartWanted;
      window.doctorPartWanted = null;
      switchPart(wanted || currentPart || "verdict");
    
    },
    // the window came back: read the part in sight again, quietly
    refresh() {
      if (!page || document.hidden) return;
      load(true);
    },
    leave() {
      // the borrowed pages go back where the window expects them, so show()'s
      // own hiding works again
      unhostAll();
    },
  });

  // ---- the tabs ----------------------------------------------------------
  let currentPart = "verdict";
  // view id -> { home, hosted }: the masking records and the Metrics page are
  // pages of their own, borrowed into the tabs that own them, so their hooks
  // and their variables stay intact
  const borrowed = { masking: { home: null, hosted: false }, metrics: { home: null, hosted: false } };

  function hostView(key, hostId) {
    const view = document.getElementById("view-" + key);
    const host = document.getElementById(hostId);
    const b = borrowed[key];
    if (!view || !host || b.hosted) return;
    magpie.ready(key).then(() => {
      if (!view.isConnected || b.hosted) return;
      b.home = view.parentNode;
      view.classList.add("dr-embedded");
      host.append(view);
      view.hidden = false;
      b.hosted = true;
      magpie.call(key, "open");
    });
  }
  function unhostView(key) {
    const view = document.getElementById("view-" + key);
    const b = borrowed[key];
    if (!view || !b.hosted) return;
    magpie.call(key, "leave");
    view.classList.remove("dr-embedded");
    if (b.home && b.home.isConnected) b.home.append(view);
    else document.body.append(view);
    view.hidden = true;
    b.hosted = false;
  }
  function unhostAll() {
    for (const key of Object.keys(borrowed)) unhostView(key);
  }

  function switchPart(name) {
    if (!page) return;
    currentPart = name;
    for (const b of page.querySelectorAll("#drTabs button")) {
      const on = b.dataset.dr === name;
      b.classList.toggle("on", on);
      if (on) b.setAttribute("aria-selected", "true"); else b.removeAttribute("aria-selected");
    }
    for (const part of page.querySelectorAll(".dr-part")) part.hidden = part.dataset.drPart !== name;
    if (currentPart === "security" && name !== "security") unhostView("masking");
    if (currentPart === "host" && name !== "host") unhostView("metrics");
    if (name === "security") hostView("masking", "drMaskHost");
    else if (name === "host") hostView("metrics", "drMetricsHost");
    if (name === "models") drawModelTab(lastProviders);
    // the tab draws what the last read kept at once, and the fresh reads
    // follow quietly: a switch is instant, the numbers refine when they land
    drawPart();
    prepCancel = true;
    load();
  }

  window.showDoctorPart = (name) => { if (page) switchPart(name); };

  // jump: a count's way to the list it counts
  function jump(part, sel) {
    switchPart(part);
    requestAnimationFrame(() => page?.querySelector(sel)?.scrollIntoView({ block: "start" }));
  }

  // ---- reading -----------------------------------------------------------
  // Each tab reads only what it shows, and what it read stays for a while:
  // switching tabs draws the kept numbers at once and asks again in the
  // background only when they are stale. The providers list and the settings
  // are shared by every tab, so they are read once a beat, not once a click.
  const TTL = 45000;
  let baseAt = 0;
  let statsPeriod = null, statsAt = 0; // the verdict and performance share these
  const partAt = { verdict: 0, security: 0, performance: 0, host: 0, models: 0 };

  async function load(force) {
    if (!page) return;
    if (reading) { try { await reading; } catch {} }
    if (!page) return;
    const part = currentPart;
    const now = Date.now();
    const baseFresh = lastProviders.length > 0 && now - baseAt < TTL;
    const statsFresh = statsPeriod === period && now - statsAt < TTL && !!seen.rank;
    const partFresh = now - partAt[part] < TTL && (part !== "verdict" && part !== "performance" ? true : statsFresh);
    if (!force && baseFresh && partFresh) { drawPart(part); return; }
    reading = (async () => {
      const say = page.querySelector("#drRead");
      if (!force) say.textContent = t("Reading…");
      try {
        if (force || !baseFresh) {
          const [pv, set] = await Promise.all([
            api("providers"),
            api("settings").catch(() => null),
          ]);
          lastProviders = pv.providers || [];
          lastGateway = pv.gateway || null;
          lastUnmoved = pv.unmoved || [];
          seen.settings = set;
          baseAt = Date.now();
        }
        await readPart(part);
        partAt[part] = Date.now();
        say.textContent = t("Read {time}", { time: new Date().toLocaleTimeString(intlLang()) });
      } catch (e) {
        say.textContent = e.message || String(e);
      } finally { reading = null; }
    })();
    return reading;
  }

  // the tab in sight reads what it needs; a tab switched to after its read
  // draws from what the last read kept
  async function readPart(part) {
    if (part === "verdict" || part === "performance") {
      if (statsPeriod === period && Date.now() - statsAt < TTL && seen.rank) {
        seen.busy = await api("busy").catch(() => null);
        drawPart(part);
        return;
      }
      const [rank, rows, hourly, busy] = await Promise.all([
        api("usage/rank?period=" + encodeURIComponent(period)).catch(() => null),
        api("usage/requests?failed=1&limit=200&period=" + encodeURIComponent(period)).catch(() => null),
        api("usage/hourly?hours=24").catch(() => null),
        api("busy").catch(() => null),
      ]);
      seen.rank = rank;
      seen.rows = rows?.rows || [];
      seen.total = rows?.total ?? seen.rows.length;
      seen.hourly = hourly;
      seen.busy = busy;
      statsPeriod = period;
      statsAt = Date.now();
    } else if (part === "security") {
      const [mask, keys, plugs] = await Promise.all([
        api("masking/summary?days=7").catch(() => null),
        api("caller-keys").catch(() => null),
        api("plugins").catch(() => null),
      ]);
      seen.mask = mask;
      seen.keys = keys;
      seen.plugs = plugs;
    } else if (part === "host") {
      const [proc, busy] = await Promise.all([
        api("process").catch(() => null),
        api("busy").catch(() => null),
      ]);
      seen.proc = proc;
      seen.busy = busy;
    } else if (part === "models") {
      const [speeds, busy, cats] = await Promise.all([
        api("model-speeds").catch(() => null),
        api("busy").catch(() => null),
        api("doctor/model-catalogs").catch(() => ({ catalogs: [] })),
      ]);
      seen.speeds = speeds;
      seen.busy = busy;
      lastCatalogs = cats?.catalogs || [];
    }
    drawPart(part);
  }

  function drawPart(part) {
    if (part === "verdict") drawVerdict();
    else if (part === "security") drawSecurity();
    else if (part === "performance") drawPerformance();
    else if (part === "host") drawHost();
    else if (part === "models") { drawModelTab(lastProviders); drawQuota(); }
  }

  // ---- helpers -----------------------------------------------------------
  const kindWords = (kind) => t(kind === "key" ? "Key" : kind === "account" ? "account" : "Provider");

  // a row: who, what, and a right-hand number or state
  function row(name, sub, right, cls) {
    const r = el("div", "row" + (cls ? " " + cls : ""));
    const who = el("div", "who");
    who.append(el("div", "name", name));
    if (sub) who.append(el("div", "sub", sub));
    r.append(who);
    if (right !== undefined && right !== null) r.append(el("div", "right", String(right)));
    return r;
  }

  // a link that opens the page that owns the thing
  function linkBtn(label, act, cls) {
    const b = el("button", "text action" + (cls ? " " + cls : ""), label);
    b.type = "button";
    b.onclick = (e) => { e.stopPropagation(); act(e); };
    return b;
  }

  const openView = (v) => { try { show(v); } catch (e) { statusErr(e); } };
  const openSettingsTab = (tab) => (e) => { try { openSettingsAt(e, tab); } catch (err) { statusErr(err); } };

  const card = (n, what, go) => {
    const c = el("button", "dr-card");
    c.type = "button";
    c.append(el("b", "", String(n)), el("span", "", what));
    if (go) c.onclick = go;
    return c;
  };

  const stat = (label, value, sub) => {
    const s = el("div", "dr-stat");
    s.append(el("small", "", label), el("b", "", String(value)));
    if (sub) s.append(el("span", "", sub));
    return s;
  };

  // restLines: every key and account the gateway is passing over, with the
  // rest it rests — and the provider itself, when its vendor refused it whole
  const restLines = (p) => {
    const out = [];
    if (p.rest) out.push({ p, name: "", kind: "provider", rest: p.rest });
    for (const k of p.keyList || []) if (k.rest) out.push({ p, name: k.name || k.masked || k.id || t("Key"), kind: "key", rest: k.rest });
    for (const l of p.account?.logins || []) if (l.rest) out.push({ p, name: l.alias || l.user || t("account"), kind: "account", rest: l.rest });
    const said = new Set(out.map((x) => x.rest.key));
    for (const [user, rests] of Object.entries(p.accountRests || {})) {
      const l = (p.account?.logins || []).find((x) => String(x.user).toLowerCase() === user);
      for (const r of rests) {
        if (said.has(r.key)) continue;
        said.add(r.key);
        out.push({ p, name: l?.alias || l?.user || user, kind: "account", rest: r });
      }
    }
    return out;
  };

  // idleLines: what takes no request for another reason than a rest — the
  // account signed out or paused, the key or provider switched off — and a
  // retired built-in whose accounts haven't moved (nothing serves them)
  const idleLines = (providers, unmoved) => {
    const out = [];
    for (const u of unmoved || []) out.push({ p: { id: u.id, name: u.name }, name: "", kind: "provider", state: "Unserved", unmoved: u });
    for (const p of providers) {
      if (p.off) out.push({ p, name: "", kind: "provider", state: "turned off" });
      for (const k of p.keyList || []) {
        if (!k.on && !k.rest) out.push({ p, name: k.name || k.masked || k.id || t("Key"), kind: "key", state: "turned off" });
      }
      for (const l of p.account?.logins || []) {
        if (l.rest) continue;
        const name = l.alias || l.user || t("account");
        if (l.lapsed) out.push({ p, name, kind: "account", state: "Signed out" });
        else if (l.paused) out.push({ p, name, kind: "account", state: "Paused" });
        else if (!l.on && !l.active) out.push({ p, name, kind: "account", state: "turned off" });
      }
    }
    return out;
  };

  // failsOf: the failed requests, by provider, why and which key answered
  const failsOf = (rows) => {
    const by = new Map();
    for (const r of rows) {
      const name = r.providerName || r.provider || "?";
      const why = r.err_type || (r.status ? String(r.status) : t("Failed"));
      const who = r.providerKeyName || r.providerAccount || "";
      const at = name + "\u0000" + why + "\u0000" + who;
      const g = by.get(at) || { name, why, who, n: 0, last: null, said: "" };
      g.n++;
      if (!g.last || new Date(r.t) > new Date(g.last.t)) { g.last = r; g.said = r.err || ""; }
      by.set(at, g);
    }
    return [...by.values()].sort((a, b) => b.n - a.n || a.name.localeCompare(b.name) || a.who.localeCompare(b.who));
  };

  // restBad: a rest a key or account doesn't come out of by waiting
  const restBad = (r) => r.why === "auth" || r.why === "credit" || r.by === "key";

  // adviceFor: what to do about a rest, in short
  const adviceFor = (r) => {
    switch (r.by === "key" ? "key" : r.why) {
      case "restricted": return t("Appeal with the vendor, then try it again here");
      case "verify": return t("Verify the account with the vendor, then try it again");
      case "credit": case "quota": return t("Top up the account, then try it again here");
      case "auth": return t("Sign in again, then try it again here");
      case "key": return t("Replace the key, then try it again here");
      default: return "";
    }
  };

  const restName = (r) => (r.status ? r.status + " · " : "") + keyRestWords(r) + (r.model ? " · " + r.model : "");

  // ---- the verdict tab ---------------------------------------------------
  function drawVerdict() {
    const rests = lastProviders.flatMap(restLines);
    const idle = idleLines(lastProviders, lastUnmoved);
    const fails = failsOf(seen.rows);
    const on = lastProviders.filter((p) => !p.off).length;
    page.querySelector("#drCards").replaceChildren(
      card(on, t("providers"), () => jump("models", "#drModelList")),
      card(rests.length, t("resting"), () => jump("security", "#drRestHead")),
      card(seen.total, t("Failed lately"), () => jump("performance", "#drFailHead")),
      card(idle.length, t("Not in use"), () => jump("security", "#drIdleSec")),
    );
    // the gateway's own state and the last 24 hours
    const health = page.querySelector("#drHealth");
    const pts = seen.hourly?.points || [];
    const calls = pts.reduce((n, x) => n + (x.calls || 0), 0);
    const errors = pts.reduce((n, x) => n + (x.errors || 0), 0);
    if (lastGateway) {
      const said = [t("Gateway") + " " + t(lastGateway.running ? "running" : "not running")];
      if (lastGateway.url) said.push(lastGateway.url);
      if (pts.length) said.push(t("{calls} calls · {errors} failed in 24 hours", { calls, errors }));
      health.textContent = said.join(" · ");
      health.hidden = false;
    } else health.hidden = true;

    // what is worth doing first: the rests that don't lift by themselves,
    // then the failures that repeat, then what nobody serves
    const top = [];
    for (const x of rests) {
      if (!restBad(x.rest)) continue;
      top.push({
        name: x.p.name + (x.name ? " · " + x.name : ""),
        sub: adviceFor(x.rest) || restName(x.rest),
        right: restBack(x.rest.until),
        go: () => openProvider(x.p.id),
      });
      if (top.length >= 3) break;
    }
    for (const f of fails) {
      if (top.length >= 5) break;
      top.push({
        name: f.name,
        sub: [f.why, f.who].filter(Boolean).join(" · "),
        right: f.n + "×",
        go: () => openView("usage"),
      });
    }
    for (const x of idle) {
      if (top.length >= 5) break;
      if (x.state !== "Unserved") continue;
      top.push({
        name: x.p.name,
        sub: t("Its built-in subscription is retired and its accounts haven't moved; nothing serves them."),
        right: t("Nobody serves it"),
        go: () => openView("providers"),
      });
    }
    const list = page.querySelector("#drTop");
    list.replaceChildren();
    for (const x of top) {
      const r = row(x.name, x.sub, x.right);
      const b = linkBtn(t("Open provider"), x.go);
      b.classList.add("dr-open");
      r.append(b);
      list.append(r);
    }
    page.querySelector("#drNoTop").hidden = !!top.length;
  }

  // ---- the security tab --------------------------------------------------
  function drawSecurity() {
    const gw = lastGateway || {};
    const rests = lastProviders.flatMap(restLines);
    const idle = idleLines(lastProviders, lastUnmoved);

    // who can reach the gateway
    const entry = page.querySelector("#drEntry");
    entry.replaceChildren();
    entry.append(row(t("Shared on the LAN"), (gw.lanURLs || []).join(" · ") || t("Off"), gw.lan ? t("On") : t("Off")));
    if ((gw.lanPublic || []).length) {
      entry.append(row(t("Reachable from the internet"), gw.lanPublic.join(", "), t("Check")));
    }
    entry.append(row(t("Listening address"), gw.onNetwork ? t("Beyond this computer (MAGPIE_ADDR)") : gw.url || t("This computer only"), ""));
    entry.append(row(t("Proxy or tunnel"), t("Not collected yet"), ""));
    const secBtn = linkBtn(t("Open settings"), openSettingsTab("network"), "dr-open");
    entry.lastChild.append(secBtn);

    // the rests
    page.querySelector("#drRestCount").textContent = rests.length ? t("{n} keys and accounts", { n: rests.length }) : "";
    const rl = page.querySelector("#drRests");
    rl.replaceChildren();
    for (const x of rests) {
      const r = row(x.p.name + (x.name ? " · " + x.name : ""), [restName(x.rest), adviceFor(x.rest)].filter(Boolean).join(" · "), restBack(x.rest.until), restBad(x.rest) ? "dr-bad" : "");
      const b = linkBtn(t("Open provider"), () => openProvider(x.p.id), "dr-open");
      r.append(b);
      rl.append(r);
    }
    page.querySelector("#drNoRests").hidden = !!rests.length;

    // what takes no request
    page.querySelector("#drIdleSec").hidden = !idle.length;
    page.querySelector("#drIdleCount").textContent = idle.length
      ? ["Unserved", "Signed out", "Paused", "turned off"]
        .map((w) => [t(w), idle.filter((x) => x.state === w).length]).filter(([, n]) => n)
        .map(([w, n]) => w + " " + n).join(" · ")
      : "";
    const il = page.querySelector("#drIdle");
    il.replaceChildren();
    for (const x of idle) {
      const r = row(x.p.name + (x.name ? " · " + x.name : ""), x.unmoved ? t("Its built-in subscription is retired and its accounts haven't moved.") : "", t(x.state), x.unmoved ? "dr-bad" : "");
      const b = linkBtn(t("Open provider"), () => openView("providers"), "dr-open");
      r.append(b);
      il.append(r);
    }

    // the sensitive data and what masking did
    const mask = seen.mask;
    const ml = page.querySelector("#drMask");
    ml.replaceChildren();
    if (!mask) {
      ml.append(row(t("Masking"), t("Not collected yet"), ""));
    } else {
      ml.append(row(t("Values masked"), t("{n} values in {r} requests", { n: mask.n || 0, r: mask.requests || 0 })));
      const kinds = Object.entries(mask.by || {}).sort((a, b) => b[1] - a[1]);
      if (kinds.length) ml.append(row(t("By finder"), kinds.map(([k, n]) => k + " " + n).join(" · ")));
      if (mask.blocked) ml.append(row(t("Requests held back"), t("The request was not sent"), mask.blocked, "dr-bad"));
      if (mask.warned) ml.append(row(t("Sent as written"), t("Masking found it but let it go"), mask.warned));
      const b = linkBtn(t("Open settings"), openSettingsTab("privacy"), "dr-open");
      ml.lastChild.append(b);
    }

    // the plugins
    const plugs = seen.plugs;
    const pl = page.querySelector("#drPlug");
    pl.replaceChildren();
    const list = plugs?.plugins || [];
    if (!plugs) {
      pl.append(row(t("Plugins"), t("Not collected yet"), ""));
    } else {
      const on2 = list.filter((x) => x.on).length;
      const errs = list.filter((x) => x.error).length;
      const newer = list.filter((x) => x.latest && x.version && x.latest !== x.version).length;
      const signed = list.filter((x) => x.signedIn).length;
      pl.append(row(t("Installed"), t("{n} plugins · {o} on", { n: list.length, o: on2 })));
      if (errs) pl.append(row(t("A plugin didn't load"), list.filter((x) => x.error).map((x) => x.name).join(" · "), errs, "dr-bad"));
      if (newer) pl.append(row(t("A newer version is out"), "", newer));
      if (signed) pl.append(row(t("Signed in"), t("{n} plugins keep a sign-in; the tokens stay in the encrypted store", { n: signed })));
      const mid = plugs.plugins?.find?.((x) => x.middleware);
      pl.append(row(t("Gateway middleware"), mid ? t("On · every request passes a plugin's script") : t("Off"), mid ? t("On") : t("Off"), mid ? "dr-bad" : ""));
      pl.append(row(t("Install source"), plugs.registry?.url || "npm", ""));
      const b = linkBtn(t("Open plugins"), () => openView("plugins"), "dr-open");
      pl.lastChild.append(b);
    }

    // the allow list and the callers
    const kl = page.querySelector("#drKeys");
    kl.replaceChildren();
    const keys = seen.keys?.keys || [];
    if (!seen.keys) {
      kl.append(row(t("Keys that call the gateway"), t("Not collected yet"), ""));
    } else if (!keys.length) {
      kl.append(row(t("Keys that call the gateway"), t("No key calls the gateway yet"), 0));
    } else {
      for (const k of keys) {
        const lim = k.Limit || k.limit || 0;
        const used = k.Used?.tokens || k.used?.tokens || 0;
        kl.append(row(k.Name || k.name || t("Key"), lim ? t("{u} of {l} tokens used", { u: used, l: lim }) : t("No limit"), lim || ""));
      }
      const b = linkBtn(t("Open gateway"), () => openView("gateway"), "dr-open");
      kl.lastChild.append(b);
    }
  }

  // ---- the performance tab ----------------------------------------------
  function drawPerformance() {
    // the period
    const seg = page.querySelector("#drPeriod");
    seg.replaceChildren();
    for (const [id, name] of DR_PERIODS) {
      const b = el("button", "opt" + (id === period ? " on" : ""), t(name));
      b.type = "button";
      b.setAttribute("role", "tab");
      b.setAttribute("aria-selected", String(id === period));
      b.onclick = () => { if (id !== period) { period = id; drawPerformance(); load(); } };
      seg.append(b);
    }

    // the numbers the period holds
    const ps = seen.rank?.providers || [];
    let calls = 0, errors = 0, retried = 0, timed = 0, ttft = 0, dms = 0, dout = 0;
    for (const p of ps) {
      calls += p.calls || 0;
      errors += p.errors || 0;
      retried += p.retried || 0;
      timed += p.timed || 0;
      ttft += p.ttft_ms || 0;
      dms += p.decode_ms || 0;
      dout += p.decode_out || 0;
    }
    const stats = page.querySelector("#drPerfStats");
    stats.replaceChildren();
    stats.append(stat(t("Requests that succeeded"), calls ? ((calls - errors) / calls * 100).toFixed(1) + "%" : "—", t("{n} requests", { n: calls })));
    stats.append(stat(t("First token"), timed ? Math.round(ttft / timed) + " ms" : "—", t("Of the timed ones")));
    stats.append(stat(t("Output speed"), dout ? Math.round(dout / (dms / 1000)) + " tok/s" : "—", t("After the first token")));
    stats.append(stat(t("Succeeded on the first try"), calls ? ((calls - retried) / calls * 100).toFixed(1) + "%" : "—", t("Without a retry")));

    // what is running right now
    const busy = seen.busy;
    const bl = page.querySelector("#drBusy");
    bl.replaceChildren();
    if (!busy || !busy.owner) {
      bl.append(row(t("Gateway"), busy ? t("Another magpie on this computer serves it") : t("The gateway is not running"), ""));
    } else {
      const b = busy.busy || {};
      bl.append(row(t("Requests running"), t("{n} running · {w} waiting · {t} waiting for a tool", { n: b.requests || 0, w: b.waiting || 0, t: b.tools || 0 }), b.requests || 0));
      bl.append(row(t("Active requests"), t("{n} in flight", { n: (busy.active || []).length }), (busy.active || []).length));
    }

    // the failures, by cause
    const fails = failsOf(seen.rows);
    page.querySelector("#drFailCount").textContent = seen.total ? t("{n} requests", { n: seen.total }) : "";
    const fl = page.querySelector("#drFails");
    fl.replaceChildren();
    for (const f of fails) {
      fl.append(row(f.name, [f.why, f.who].filter(Boolean).join(" · "), f.n + "×"));
    }
    page.querySelector("#drNoFails").hidden = !!fails.length;
  }

  // ---- the host tab ------------------------------------------------------
  function drawHost() {
    const p = seen.proc;
    const stats = page.querySelector("#drHostStats");
    stats.replaceChildren();
    if (!p) {
      stats.append(stat(t("Memory"), t("Not collected yet"), ""));
      page.querySelector("#drProc").replaceChildren();
      return;
    }
    const mb = (b) => Math.round((b || 0) / 1048576) + " MB";
    stats.append(stat(t("Memory in use"), mb(p.heapAlloc), t("The Go heap this process holds")));
    stats.append(stat(t("Processor time"), p.cpuKnown ? Math.round(p.cpuTotal || 0) + " s" : t("This system does not report it"), p.numCPU ? t("{n} cores", { n: p.numCPU }) : ""));
    stats.append(stat(t("Go threads"), p.goroutines || 0, t("Threads Go is running")));
    stats.append(stat(t("Usage records dropped"), p.usageDrops || 0, p.usageDrops ? t("The ledger could not write them") : t("None")));
    const pl = page.querySelector("#drProc");
    pl.replaceChildren();
    pl.append(row(t("Orphan agent processes"), t("Not collected yet"), ""));
    pl.append(row(t("This machine's CPU, memory and disk"), t("Not collected yet"), ""));
  }

  // ---- the models tab ----------------------------------------------------
  function drawQuota() {
    const ql = page.querySelector("#drQuota");
    ql.replaceChildren();
    ql.append(row(t("Provider balances and quotas"), t("Not collected yet"), ""));
    const b = linkBtn(t("Open usage"), () => openView("usage"), "dr-open");
    ql.lastChild.append(b);
  }

  // ---- copy diagnosis ----------------------------------------------------
  function copyDiag() {
    const btn = page?.querySelector("#drCopyDiag");
    if (!btn) return;
    const rests = lastProviders.flatMap(restLines);
    const lines = ["magpie Doctor · " + new Date().toLocaleString(intlLang())];
    if (lastGateway) lines.push(t("Gateway") + " " + t(lastGateway.running ? "running" : "not running"));
    lines.push([
      t("providers") + ": " + lastProviders.filter((p) => !p.off).length,
      t("Resting now") + ": " + rests.length,
      t("failed lately") + ": " + seen.total,
    ].join(" · "));
    for (const x of rests) lines.push("- " + [x.p.name, x.name, restName(x.rest), restBack(x.rest.until)].filter(Boolean).join(" · "));
    copy(lines.join("\n"), t("Diagnosis"), btn);
  }

  // ---- the models tab's own list ----------------------------------------
  // Each provider's models, their settled capability letters and last
  // automatic check, with Test models / Test capabilities buttons that send
  // real provider/test requests without saving anything. A decide/own-api
  // provider says why some models can't be tested.
  const DR_CAP_WORDS = {
    tools: "T — tools answered yes", vision: "V — vision answered yes", stream: "S — streaming answered yes",
  };
  const drDecides = (p, id) => !!p.decide && (p.decideOnly || (p.deciders ? p.deciders.includes(id) : id.split("/").some((s) => /^jev(?:-|$)/i.test(s))));
  const drNoTest = (p) => {
    if (p.modelTest === "decide") return t("A classifier's models aren't sent test requests: Test under Endpoints asks Jev's endpoint for them.");
    if (p.modelTest === "own-api") return t("{name} is reached through its own API, which magpie translates each agent request for, so a test request can't be sent to it on its own. Ask the model from an agent to try it.", { name: p.name });
    return "";
  };
  const drTestIds = (p) => {
    const ids = p.chosen?.length ? p.chosen : (p.models || []).filter((m) => m.on).map((m) => m.id);
    return ids.filter((id) => p.decideTest || !drDecides(p, id));
  };
  const drCapBadges = (caps) => {
    const out = [];
    for (const [k, letter] of [["tools", "T"], ["vision", "V"], ["stream", "S"]]) {
      const v = caps?.[k];
      if (!v) continue;
      const b = el("span", "badge cap " + (v === "yes" ? "ok" : "bad"), letter);
      b.title = t(v === "yes" ? DR_CAP_WORDS[k] : DR_CAP_WORDS[k].replace("yes", "no"));
      out.push(b);
    }
    return out;
  };

  let modelTesting = 0; // a Test models run in flight: don't redraw its card
  function drawModelTab(providers) {
    if (modelTesting) return;
    const list = page.querySelector("#drModelList");
    const none = page.querySelector("#drNoProviders");
    const noMatch = page.querySelector("#drNoModelMatch");
    const search = page.querySelector("#drModelSearch");
    const q = (search?.value || "").trim().toLowerCase();
    const matchP = (p) => !q || [p.id, p.name].some((s) => (s || "").toLowerCase().includes(q));
    const matchM = (m) => (m.id || "").toLowerCase().includes(q) || (m.name || "").toLowerCase().includes(q);
    list.replaceChildren();
    const have = (providers || []).filter((p) => (p.models || []).length);
    const rows = [];
    for (const p of have) {
      const pm = matchP(p);
      const models = (p.models || []).filter((m) => pm || matchM(m));
      if (pm || models.length) rows.push({ p, models });
    }
    if (search) search.hidden = !have.length;
    none.hidden = !!have.length;
    noMatch.hidden = !(q && have.length && !rows.length);
    if (q) noMatch.textContent = t("No model matches “{q}”.", { q });
    if (!rows.length) return;
    for (const { p, models } of rows) {
      const card = el("section", "dr-model-card");
      const head = el("div", "dr-head");
      const open = linkBtn(t("Open provider"), () => openProvider(p.id), "dr-open");
      head.append(el("b", "", p.name || p.id), el("span", "grow"), open);
      card.append(head);
      // what a desktop app on this computer lists and magpie does not: the
      // real model list is read from the app's own config, read-only
      const cat = (lastCatalogs || []).find((c) => c.provider === p.id && (c.models || []).length);
      if (cat) {
        const known = new Set((p.models || []).map((m) => m.id));
        const extra = (cat.models || []).map((m) => m.id).filter((id) => !known.has(id));
        if (extra.length) {
          const said = extra.slice(0, 6).join(", ") + (extra.length > 6 ? " …" : "");
          card.append(el("p", "hint dr-cat-miss", t("On {app}'s list, not here: {ids}", { app: cat.app, ids: said })));
        }
      }
      const ids = drTestIds(p);
      const why = drNoTest(p);
      if (ids.length && !why) {
        const acts = el("div", "dr-acts dr-model-acts");
        const controls = [];
        let run = "";
        const say = el("div", "hint dr-model-result");
        const stop = () => {
          for (const ctl of controls.splice(0)) ctl.abort();
          api("provider/teststop", { run }).catch(() => {});
        };
        const button = (label, caps) => {
          const b = el("button", "text action", label);
          b.type = "button";
          b.dataset.label = label;
          b.onclick = () => (controls.length ? stop() : runTest(b, caps));
          return b;
        };
        const tm = button(t("Test models"), false), tc = button(t("Test capabilities"), true);
        acts.append(tm, tc);
        const runTest = async (btn, caps) => {
          run = Math.random().toString(36).slice(2);
          const ctl = new AbortController();
          controls.push(ctl);
          modelTesting++;
          for (const b of [tm, tc]) b.textContent = t("Stop");
          say.textContent = "";
          try {
            const body = { id: p.id, test: ids, run };
            if (caps) body.caps = true;
            const r = await api("provider/test", body, null, ctl.signal);
            const byModel = new Map((r.results || []).map((x) => [x.model, x]));
            for (const m of (p.models || [])) {
              const r2 = card.querySelector(`[data-dr-model="${CSS.escape(m.id)}"] .dr-mcaps`);
              if (!r2) continue;
              const got = byModel.get(m.id);
              if (got?.caps) r2.replaceChildren(...drCapBadges(got.caps));
            }
            say.textContent = t("Read {time}", { time: new Date().toLocaleTimeString(intlLang()) });
          } catch (e) {
            if (!ctl.signal.aborted) statusErr(e);
          } finally {
            const i = controls.indexOf(ctl);
            if (i >= 0) controls.splice(i, 1);
            modelTesting--;
            if (!controls.length) {
              tm.textContent = tm.dataset.label;
              tc.textContent = tc.dataset.label;
            }
          }
        };
        card.append(acts, say);
      } else if (why) {
        card.append(el("p", "hint dr-model-why", why));
      }
      // the dimensions, named: what the checks settle, how fast it answers,
      // and when it was last asked on its own
      const list2 = el("div", "dr-mtable");
      const head2 = el("div", "dr-mrow dr-mhead");
      head2.append(el("span", "", t("Model")), el("span", "", "T · V · S"), el("span", "", t("First token")), el("span", "", t("Output speed")), el("span", "", t("Last automatic check")));
      list2.append(head2);
      for (const m of models) {
        const r = el("div", "dr-mrow");
        r.setAttribute("data-dr-model", m.id);
        const who = el("div", "dr-mname");
        who.append(el("div", "name", m.name || m.id));
        if (m.name && m.name !== m.id) who.append(el("div", "sub", m.id));
        r.append(who);
        const caps = el("div", "dr-mcaps");
        caps.append(...drCapBadges(p.caps?.[m.id]));
        r.append(caps);
        const sp = seen.speeds?.[p.id + "/" + m.id];
        r.append(el("div", "dr-mnum", sp?.ttft ? Math.round(sp.ttft) + " ms" : "—"));
        r.append(el("div", "dr-mnum", sp?.tps ? Math.round(sp.tps) + " tok/s" : "—"));
        const at = p.capProbe?.models?.[m.id];
        const when = at
          ? (at.ok ? "" : t("failed") + " · ") +
            (at.at ? new Date(at.at).toLocaleString(intlLang(), { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "") +
            (at.interval ? " · " + t("checked every {n} day(s)", { n: Math.round(at.interval / 86400000) }) : "")
          : t("Not collected yet");
        r.append(el("div", "dr-mcheck", when));
        list2.append(r);
      }
      card.append(list2);
      list.append(card);
    }
  }

  // the page reads itself again every 45 seconds while it is in sight
  const beat = setInterval(() => { if (page && !page.hidden && !document.hidden) load(true); }, 45000);
  // after the first paint, the other tabs are read one at a time in the
  // background: a click finds its numbers already there, and the reads do
  // not fight each other for the ledger
  let prepping = false, prepCancel = false;
  async function prefetch() {
    if (prepping || !page) return;
    prepping = true;
    prepCancel = false;
    try {
      for (const part of ["security", "performance", "host", "models"]) {
        if (prepCancel || !page || document.hidden) break;
        if (Date.now() - partAt[part] < TTL) continue;
        await readPart(part);
        partAt[part] = Date.now();
      }
    } catch {} finally { prepping = false; }
  }
  setTimeout(prefetch, 1500);
  ctx.onDispose(() => clearInterval(beat));
});
