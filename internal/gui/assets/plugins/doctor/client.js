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
    hourly: null, mask: null, keys: null, plugs: null, stats: null, modelStats: null,
    availability: null,
  };
  // the period the performance and verdict tabs read; the ledger's month is
  // what "lately" meant before, and stays the default
  const DR_PERIODS = [["today", "Today"], ["7d", "7 days"], ["30d", "30 days"]];
  let period = "30d";
  // the models tab's own period: a preset, or a calendar quarter/year to date
  const DR_MODEL_PERIODS = [["today", "Today"], ["week", "Recent 7 days"], ["month", "Recent 30 days"], ["quarter", "This quarter"], ["year", "This year"], ["all", "All time"]];
  let modelPeriod = "week";
  function modelPeriodParam() {
    if (modelPeriod === "today") return "today";
    if (modelPeriod === "week") return "7d";
    if (modelPeriod === "month") return "30d";
    if (modelPeriod === "all") return "all";
    // a calendar quarter or year, from its first day to today
    const now = new Date(), y = now.getFullYear();
    const start = modelPeriod === "year" ? new Date(y, 0, 1) : new Date(y, Math.floor(now.getMonth() / 3) * 3, 1);
    const iso = (d) => d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" + String(d.getDate()).padStart(2, "0");
    return iso(start) + ".." + iso(now);
  }

  ctx.slots.add("page", {
    key: "doctor",
    title: "Doctor",
    html: `
  <div class="lib-head dr-bar">
    <div class="dr-tabs segs lib-tabs" id="drTabs" role="tablist" aria-label="Doctor">
      <button type="button" role="tab" class="opt on" data-dr="verdict"></button>
      <button type="button" role="tab" class="opt" data-dr="security"></button>
      <button type="button" role="tab" class="opt" data-dr="performance"></button>
      <button type="button" role="tab" class="opt" data-dr="host"></button>
      <button type="button" role="tab" class="opt" data-dr="models"></button>
    </div>
    <span class="lib-headacts dr-acts">
      <span class="dr-act" data-dr-act="verdict">
        <button class="text action" id="drCopyDiag" type="button"></button>
        <button class="text action" id="drReload" type="button"></button>
      </span>
      <span class="dr-act" data-dr-act="security" hidden>
        <button class="text action" id="drSecReload" type="button"></button>
      </span>
      <span class="dr-act" data-dr-act="performance" hidden>
        <button class="text action" id="drPerfReload" type="button"></button>
      </span>
      <span class="dr-act" data-dr-act="host" hidden>
        <button class="text action" id="drHostReload" type="button"></button>
      </span>
      <span class="dr-act" data-dr-act="models" hidden>
        <input class="dr-model-search" id="drModelSearch" type="search" hidden />
        <button class="text action" id="drModelReload" type="button"></button>
      </span>
    </span>
  </div>

  <div class="dr-part" id="drPart-verdict" data-dr-part="verdict">
    <div class="dr-head">
      <div class="dr-title"><b id="drVerdictTitle"></b><span class="hint" id="drVerdictSub"></span></div>
      <span class="grow"></span>
      <span class="dr-read" id="drRead"></span>
    </div>
    <div class="dr-cards" id="drCards"></div>
    <p class="hint dr-health" id="drHealth" hidden></p>
    <section class="dr-sec" id="drPinSec" hidden>
      <div class="dr-sec-head"><span class="label" id="drPinHead"></span><span class="grow"></span><span class="dr-count" id="drPinCount"></span></div>
      <div class="list" id="drPins"></div>
    </section>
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
    </div>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drEntryHead"></span><span class="grow"></span><span class="dr-sec-go" id="drEntryGo"></span></div>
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
      <div class="dr-sec-head"><span class="label" id="drMaskHead"></span><span class="grow"></span><span class="dr-sec-go" id="drMaskGo"></span></div>
      <div class="list" id="drMask"></div>
    </section>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drPlugHead"></span><span class="grow"></span><span class="dr-sec-go" id="drPlugGo"></span></div>
      <div class="list" id="drPlug"></div>
    </section>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drKeysHead"></span><span class="grow"></span><span class="dr-count" id="drKeysCount"></span><span class="dr-sec-go" id="drKeysGo"></span></div>
      <div class="list" id="drKeys"></div>
    </section>
    <p class="hint dr-note" id="drSecNote"></p>
    <div id="drMaskHost"></div>
  </div>

  <div class="dr-part" id="drPart-performance" data-dr-part="performance" hidden>
    <div class="dr-head">
      <div class="dr-title"><b id="drPerfTitle"></b><span class="hint" id="drPerfSub"></span></div>
      <div class="dr-per segs" id="drPeriod" role="tablist"></div>
      <span class="grow"></span>
    </div>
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
      <span class="dr-read" id="drReadHost"></span>
    </div>
    <p class="hint dr-proc-id" id="drProcId" hidden></p>
    <div class="dr-stats" id="drHostStats"></div>
    <section class="dr-sec">
      <div class="dr-sec-head"><span class="label" id="drProcHead"></span></div>
      <div class="list" id="drProc"></div>
    </section>
    <div id="drMetricsHost"></div>
    <p class="hint dr-note" id="drHostNote"></p>
  </div>

  <div class="dr-part" id="drPart-models" data-dr-part="models" hidden>
    <div class="dr-head">
      <div class="dr-title"><b id="drModelTitle"></b><span class="hint" id="drModelSub"></span></div>
      <div class="segs dr-period" id="drModelPeriod" role="tablist" aria-label="Models"></div>
      <span class="grow"></span>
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
      // the strip shows a hairline once the page scrolls under it; a redraw
      // of the strip puts the class back at once
      const barStuck = () => main.querySelector(".dr-bar")?.classList.toggle("stuck", main.scrollTop > 0);
      main.addEventListener("scroll", barStuck, { passive: true });
      barStuck();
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
      main.querySelector("#drSecNote").textContent = t("A resting key or account is asked again by the gateway on its own.");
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
      main.querySelector("#drModelLegend").textContent = t("T tools · V vision · S streaming; the first token and output speed come from the streamed replies of the chosen period");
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
      main.querySelector("#drModelReload").onclick = () => load(true);
      main.querySelector("#drCopyDiag").onclick = copyDiag;
      main.querySelector("#drModelSearch").oninput = () => drawModelTab(lastProviders);
      // the performance tab's period: three presets, built once beside the title
      const pp = main.querySelector("#drPeriod");
      pp.setAttribute("aria-label", t("Doctor tab: Performance"));
      for (const [k, l] of DR_PERIODS) {
        const b = el("button", "opt" + (k === period ? " on" : ""));
        b.type = "button";
        b.setAttribute("role", "tab");
        b.dataset.dp = k;
        b.textContent = t(l);
        b.onclick = () => {
          if (period === k) return;
          period = k;
          for (const x of pp.querySelectorAll("button")) x.classList.toggle("on", x === b);
          load();
        };
        pp.append(b);
      }
      // the link that opens the page which owns each section sits in its head
      main.querySelector("#drEntryGo")?.append(linkBtn(t("Open network settings"), openSettingsTab("network"), "dr-open"));
      main.querySelector("#drMaskGo")?.append(linkBtn(t("Open privacy settings"), openSettingsTab("privacy"), "dr-open"));
      main.querySelector("#drPlugGo")?.append(linkBtn(t("Open plugins"), () => openView("plugins"), "dr-open"));
      main.querySelector("#drKeysGo")?.append(linkBtn(t("Open gateway"), () => openView("gateway"), "dr-open"));
      // the performance note's way out to the ledger
      const pn = main.querySelector("#drPerfNote");
      pn.textContent = t("The full ledger lives in Usage; this page names the causes.");
      pn.append(" ", linkBtn(t("Open usage"), () => openView("usage"), "dr-open"));
      // the host tab reads only the process on its own Reload, not every tab's read
      main.querySelector("#drHostReload").onclick = async () => {
        const say = main.querySelector("#drReadHost");
        if (say) say.textContent = t("Reading…");
        try {
          await readPart("host");
          partAt.host = Date.now();
          if (say) say.textContent = t("Read {time}", { time: new Date().toLocaleTimeString(intlLang()) });
        } catch (e) {
          if (say) say.textContent = e.message || String(e);
        }
      };
      // the models tab's period: a preset or the calendar quarter/year so far
      const mp = main.querySelector("#drModelPeriod");
      mp.setAttribute("aria-label", t("Doctor tab: Models"));
      for (const [k, l] of DR_MODEL_PERIODS) {
        const b = el("button", "opt" + (k === modelPeriod ? " on" : ""));
        b.type = "button";
        b.setAttribute("role", "tab");
        b.setAttribute("aria-selected", String(k === modelPeriod));
        b.dataset.dp = k;
        b.textContent = t(l);
        b.onclick = () => {
          if (modelPeriod === k) return;
          modelPeriod = k;
          for (const x of mp.querySelectorAll("button")) {
            x.classList.toggle("on", x === b);
            x.setAttribute("aria-selected", String(x === b));
          }
          readPart("models");
        };
        mp.append(b);
      }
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
    for (const a of page.querySelectorAll("[data-dr-act]")) a.hidden = a.dataset.drAct !== name;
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

  // the read time shows in the part in sight: the verdict's head and the
  // host's own head both carry one, and either can say a read failed
  function setRead(text) {
    for (const id of ["drRead", "drReadHost"]) {
      const s = page?.querySelector("#" + id);
      if (s) s.textContent = text;
    }
  }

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
      if (!force) setRead(t("Reading…"));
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
        setRead(t("Read {time}", { time: new Date().toLocaleTimeString(intlLang()) }));
      } catch (e) {
        setRead(e.message || String(e));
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
      const [rank, rows, hourly, busy, availability, state] = await Promise.all([
        api("usage/rank?period=" + encodeURIComponent(period)).catch(() => null),
        api("usage/requests?failed=1&limit=200&period=" + encodeURIComponent(period)).catch(() => null),
        api("usage/hourly?hours=24").catch(() => null),
        api("busy").catch(() => null),
        api("doctor/availability").catch(() => null),
        // what each agent is set to, for the agents pinned to one provider
        api("state").catch(() => null),
      ]);
      seen.rank = rank;
      seen.rows = rows?.rows || [];
      seen.total = rows?.total ?? seen.rows.length;
      seen.hourly = hourly;
      seen.busy = busy;
      seen.availability = availability;
      seen.state = state;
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
      seen.proc = await api("process").catch(() => null);
    } else if (part === "models") {
      // the period's own numbers: every model with a call, its calls, failures
      // and speed, and the ranking's score beside them where it has one. A
      // model the ranking leaves ungraded is still here, not blank.
      const [stats, busy, cats] = await Promise.all([
        api("model-stats?period=" + encodeURIComponent(modelPeriodParam())).catch(() => null),
        api("busy").catch(() => null),
        api("doctor/model-catalogs").catch(() => ({ catalogs: [] })),
      ]);
      seen.modelStats = stats;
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

  // a row: who, what, and a right-hand number or state; a long reason or
  // list goes in a facts line under the name, not in the nowrap sub
  function row(name, sub, right, cls, facts) {
    const r = el("div", "row" + (cls ? " " + cls : ""));
    const who = el("div", "who");
    who.append(el("div", "name", name));
    if (sub) who.append(el("div", "sub", sub));
    if (facts) who.append(facts);
    r.append(who);
    if (right !== undefined && right !== null) r.append(el("div", "right", String(right)));
    return r;
  }

  // factsLine: the small line under a row's name; wrap lets a long sentence
  // or name list break instead of running past the row
  function factsLine(items, wrap) {
    const f = el("div", "dr-facts" + (wrap ? " dr-facts-wrap" : ""));
    for (const x of items) {
      if (Array.isArray(x)) {
        const s = el("span", "");
        s.append(el("span", "dr-fk", x[0] + " "), el("span", "", x[1]));
        f.append(s);
      } else f.append(el("span", "", x));
    }
    return f;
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

  // drCause: a failure cause the Doctor names in words; the vendor's own
  // type is left as it came
  const DR_CAUSE = { notice: "Vendor updating" };
  const drCause = (k) => t(DR_CAUSE[k] || k);

  // failsOf: the failed requests, by provider, why and which key answered
  const failsOf = (rows) => {
    const by = new Map();
    for (const r of rows) {
      const name = r.providerName || r.provider || "?";
      const id = r.provider || "";
      const why = r.err_type ? drCause(r.err_type) : (r.status ? String(r.status) : t("Failed"));
      const who = r.providerKeyName || r.providerAccount || "";
      const at = name + "\u0000" + why + "\u0000" + who;
      const g = by.get(at) || { name, id, why, who, n: 0, last: null, said: "" };
      g.n++;
      if (!g.last || new Date(r.t) > new Date(g.last.t)) { g.last = r; g.said = r.err || ""; }
      by.set(at, g);
    }
    return [...by.values()].sort((a, b) => b.n - a.n || a.name.localeCompare(b.name) || a.who.localeCompare(b.who));
  };

  // pinsOf: the agents set to one provider's model (a group is the fallback
  // itself, so it isn't a pin), where that provider has nothing to answer
  // with now. A pin names one provider: when it can't answer, the agent has
  // no other to fall back on and its every task ends with that error.
  const pinsOf = (state) => {
    const out = [];
    for (const a of state?.agents || []) {
      const f = (a.fields || []).find((x) => x.key === "model");
      const model = String(f?.value || "").trim();
      const pid = model.split("/")[0];
      if (!pid || pid === "group" || !model.includes("/")) continue;
      const p = lastProviders.find((x) => x.id === pid);
      if (!p) continue;
      const rest = restLines(p)[0];
      const why = p.off
        ? t("pinned agent: its provider is off")
        : rest
          ? t("pinned agent: its provider rests ({why})", { why: restName(rest.rest) })
          : p.fellBack
            ? t("pinned agent: its model list was refused: {why}", { why: p.listError || t("pinned agent: its list was not read") })
            : "";
      if (why) out.push({ agent: a.name || a.id, model, p, why });
    }
    return out;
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
  // summary: the counts the cards and Copy diagnosis share, so they cannot
  // drift from each other
  function summary() {
    return {
      rests: lastProviders.flatMap(restLines),
      idle: idleLines(lastProviders, lastUnmoved),
      on: lastProviders.filter((p) => !p.off).length,
      failed: seen.total,
    };
  }

  function drawVerdict() {
    const { rests, idle, on, failed } = summary();
    const fails = failsOf(seen.rows);
    const periodName = (DR_PERIODS.find(([id]) => id === period) || DR_PERIODS[2])[1];
    page.querySelector("#drCards").replaceChildren(
      card(on, t("Providers in use"), () => jump("models", "#drModelList")),
      card(rests.length, t("Resting keys & accounts"), () => jump("security", "#drRestHead")),
      card(failed, t("Failed requests") + " · " + t(periodName), () => jump("performance", "#drFailHead")),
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
      const av = seen.availability;
      if (av && av.turns) said.push(t("{turns} turns · {saved} kept going · {lost} ended", { turns: av.turns, saved: av.recovered, lost: av.lost }));
      health.textContent = said.join(" · ");
      health.hidden = false;
    } else health.hidden = true;

    // an agent set to one provider's model has nothing to fall back on: when
    // that provider can't answer — switched off, resting, or its list refused
    // — every task of that agent ends with its error. The page says so, in
    // words, with nothing to click: the change is made on the agent's page.
    const pins = pinsOf(seen.state);
    const pinSec = page.querySelector("#drPinSec");
    page.querySelector("#drPinHead").textContent = t("Agents with only one provider");
    page.querySelector("#drPinCount").textContent = pins.length ? String(pins.length) : "";
    const pinList = page.querySelector("#drPins");
    pinList.replaceChildren();
    for (const x of pins) {
      pinList.append(row(x.agent, x.model + " · " + (x.p.name || x.p.id) + " · " + x.why, "", "dr-bad"));
    }
    pinSec.hidden = pins.length === 0;

    // what is worth doing first: the rests that don't lift by themselves,
    // then the failures that repeat, then what nobody serves
    const badRests = rests.filter((x) => restBad(x.rest));
    const unserved = idle.filter((x) => x.state === "Unserved");
    const top = [];
    let restShown = 0, failShown = 0, idleShown = 0;
    for (const x of badRests) {
      top.push({
        name: x.p.name + (x.name ? " · " + x.name : ""),
        sub: adviceFor(x.rest) || restName(x.rest),
        right: restBack(x.rest.until),
        cls: "dr-bad",
        label: t("Open provider"),
        go: () => openProvider(x.p.id),
      });
      restShown++;
      if (restShown >= 3) break;
    }
    for (const f of fails) {
      if (top.length >= 5) break;
      top.push({
        name: f.name,
        sub: [f.why, f.who].filter(Boolean).join(" · "),
        right: f.n + "×",
        // the provider that failed is the one to fix or switch off: open it,
        // not the performance tab (its row there is a cause, not an action)
        label: f.id ? t("Open provider") : t("Open performance"),
        go: f.id ? () => openProvider(f.id) : () => jump("performance", "#drFailHead"),
      });
      failShown++;
    }
    for (const x of unserved) {
      if (top.length >= 5) break;
      top.push({
        name: x.p.name,
        sub: t("Its built-in subscription is retired and its accounts haven't moved; nothing serves them."),
        label: t("Open security"),
        go: () => jump("security", "#drIdleSec"),
      });
      idleShown++;
    }
    const list = page.querySelector("#drTop");
    list.replaceChildren();
    for (const x of top) {
      const r = row(x.name, x.sub, x.right, x.cls);
      const b = linkBtn(x.label, x.go);
      b.classList.add("dr-open");
      r.append(b);
      list.append(r);
    }
    // what the caps left out: a last line says how many and where they are
    const moreLine = (text, label, go) => {
      const p = el("div", "hint dr-more");
      p.append(el("span", "", text), linkBtn(label, go));
      return p;
    };
    if (restShown < badRests.length) {
      list.append(moreLine(t("{n} more resting keys and accounts", { n: badRests.length - restShown }), t("Open security"), () => jump("security", "#drRestHead")));
    }
    if (failShown < fails.length) {
      list.append(moreLine(t("{n} more failed requests", { n: fails.length - failShown }), t("Open performance"), () => jump("performance", "#drFailHead")));
    }
    if (idleShown < unserved.length) {
      list.append(moreLine(t("{n} more not in use", { n: unserved.length - idleShown }), t("Open security"), () => jump("security", "#drIdleSec")));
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
    entry.append(row(t("Shared on the LAN"), (gw.lanURLs || []).join(" · "), gw.lan ? t("On") : t("Off")));
    if ((gw.lanPublic || []).length) {
      entry.append(row(t("Reachable from the internet"), gw.lanPublic.join(", "), t("Check")));
    }
    entry.append(row(t("Listening address"), gw.onNetwork ? t("Beyond this computer (MAGPIE_ADDR)") : gw.url || t("This computer only")));
    // the proxy the settings say is at work, and where that choice came from
    const set = seen.settings;
    const proxy = set ? set.proxyNow || t("Direct") : t("Not collected yet");
    const pr = row(t("Proxy or tunnel"), proxy);
    if (set?.proxySource) pr.title = set.proxySource;
    entry.append(pr);

    // the rests
    page.querySelector("#drRestCount").textContent = rests.length ? t("{n} keys and accounts", { n: rests.length }) : "";
    const rl = page.querySelector("#drRests");
    rl.replaceChildren();
    for (const x of rests) {
      const said = [restName(x.rest), adviceFor(x.rest)].filter(Boolean).join(" · ");
      const r = row(x.p.name + (x.name ? " · " + x.name : ""), "", restBack(x.rest.until), restBad(x.rest) ? "dr-bad" : "", factsLine([said], true));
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
      const facts = x.unmoved
        ? factsLine([t("Its built-in subscription is retired and its accounts haven't moved; nothing serves them.")], true)
        : null;
      const r = row(x.p.name + (x.name ? " · " + x.name : ""), "", t(x.state), x.unmoved ? "dr-bad" : "", facts);
      const b = linkBtn(t("Open provider"), () => openView("providers"), "dr-open");
      r.append(b);
      il.append(r);
    }

    // the sensitive data and what masking did: the window is the last 7 days
    const mask = seen.mask;
    const ml = page.querySelector("#drMask");
    ml.replaceChildren();
    if (!mask) {
      ml.append(row(t("Masking"), t("Not collected yet")));
    } else {
      ml.append(row(t("Values masked"), t("{n} values in {r} requests", { n: mask.n || 0, r: mask.requests || 0 }) + " · " + t("Past 7 days")));
      const kinds = Object.entries(mask.by || {}).sort((a, b) => b[1] - a[1]);
      if (kinds.length) ml.append(row(t("By finder"), kinds.map(([k, n]) => k + " " + n).join(" · ")));
      if (mask.blocked) ml.append(row(t("Requests held back"), t("The request was not sent"), mask.blocked, "dr-bad"));
      if (mask.warned) ml.append(row(t("Sent as written"), t("Masking found it but let it go"), mask.warned));
    }

    // the plugins: the count is the row's right column, the names are facts
    const plugs = seen.plugs;
    const pl = page.querySelector("#drPlug");
    pl.replaceChildren();
    const list = plugs?.plugins || [];
    if (!plugs) {
      pl.append(row(t("Plugins"), t("Not collected yet")));
    } else {
      const on2 = list.filter((x) => x.on).length;
      const errs = list.filter((x) => x.error).length;
      const newer = list.filter((x) => x.latest && x.version && x.latest !== x.version).length;
      const signed = list.filter((x) => x.signedIn).length;
      pl.append(row(t("Installed"), t("{o} on", { o: on2 }), list.length));
      if (errs) {
        const names = list.filter((x) => x.error).map((x) => x.name).join(" · ");
        pl.append(row(t("A plugin didn't load"), "", errs, "dr-bad", factsLine([names], true)));
      }
      if (newer) pl.append(row(t("A newer version is out"), "", newer));
      if (signed) pl.append(row(t("Signed in"), t("plugins keep a sign-in; the tokens stay in the encrypted store"), signed));
      const mid = list.find((x) => x.middleware);
      pl.append(row(t("Gateway middleware"), mid ? t("On · every request passes a plugin's script") : t("Off"), null, mid ? "dr-bad" : ""));
      pl.append(row(t("Install source"), plugs.registry?.url || "npm"));
    }

    // the allow list and the callers
    const kl = page.querySelector("#drKeys");
    kl.replaceChildren();
    const keys = seen.keys?.keys || [];
    page.querySelector("#drKeysCount").textContent = seen.keys ? t("{n} keys", { n: keys.length }) : "";
    if (!seen.keys) {
      kl.append(row(t("Keys that call the gateway"), t("Not collected yet")));
    } else if (!keys.length) {
      kl.append(row(t("Keys that call the gateway"), t("No key calls the gateway yet"), 0));
    } else {
      for (const k of keys) {
        const lim = k.Limit || k.limit || 0;
        const used = k.Used?.tokens || k.used?.tokens || 0;
        kl.append(row(k.Name || k.name || t("Key"), lim ? t("{u} of {l} tokens used", { u: used, l: lim }) : t("No limit"), lim || ""));
      }
    }
  }

  // ---- the performance tab ----------------------------------------------
  function drawPerformance() {
    // the period strip is built once in mount; the page head states its window
    const periodName = (DR_PERIODS.find(([id]) => id === period) || DR_PERIODS[2])[1];
    const sub = page.querySelector("#drPerfSub");
    if (sub) sub.textContent = t("Did the requests succeed, how fast, and whose fault the failures are") + " · " + t(periodName);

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

    // what is running right now: one row, the four numbers in one line
    const busy = seen.busy;
    const bl = page.querySelector("#drBusy");
    bl.replaceChildren();
    if (!busy || !busy.owner) {
      bl.append(row(t("Gateway"), busy ? t("Another magpie on this computer serves it") : t("The gateway is not running")));
    } else {
      const b = busy.busy || {};
      const active = (busy.active || []).length;
      bl.append(row(t("Requests running"),
        t("{n} running · {w} waiting · {t} waiting for a tool", { n: b.requests || 0, w: b.waiting || 0, t: b.tools || 0 }) + " · " + t("{n} in flight", { n: active })));
    }

    // the failures, by cause: the right column counts, the facts say when and why
    const fails = failsOf(seen.rows);
    page.querySelector("#drFailCount").textContent = seen.total ? t("{shown} / {total} failed requests", { shown: seen.rows.length, total: seen.total }) : "";
    const fl = page.querySelector("#drFails");
    fl.replaceChildren();
    for (const f of fails) {
      const facts = f.last
        ? factsLine([t("Last seen {time}", { time: new Date(f.last.t).toLocaleString(intlLang(), { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" }) })], true)
        : null;
      const r = row(f.name, [f.why, f.who].filter(Boolean).join(" · "), f.n + "×", "dr-bad", facts);
      if (f.said) r.title = f.said;
      fl.append(r);
    }
    page.querySelector("#drNoFails").hidden = !!fails.length;
  }

  // ---- the host tab ------------------------------------------------------
  function drawHost() {
    const p = seen.proc;
    const stats = page.querySelector("#drHostStats");
    const idl = page.querySelector("#drProcId");
    const pl = page.querySelector("#drProc");
    stats.replaceChildren();
    pl.replaceChildren();
    if (!p) {
      stats.append(stat(t("Memory"), t("Not collected yet"), ""));
      if (idl) idl.hidden = true;
      return;
    }
    const mb = (b) => Math.round((b || 0) / 1048576) + " MB";
    stats.append(stat(t("Memory in use"), mb(p.heapAlloc), t("The Go heap this process holds")));
    stats.append(stat(t("Processor time"), p.cpuKnown ? Math.round(p.cpuTotal || 0) + " s" : t("This system does not report it"), p.numCPU ? t("{n} cores", { n: p.numCPU }) : ""));
    stats.append(stat(t("Go threads"), p.goroutines || 0, t("Threads Go is running")));
    stats.append(stat(t("Usage records dropped"), p.usageDrops || 0, p.usageDrops ? t("The ledger could not write them") : t("None")));
    // the process the page is talking to, from the read it already made
    if (idl) {
      idl.textContent = [t("The process serving this page"), p.program, p.pid ? "pid " + p.pid : "", p.uptime].filter(Boolean).join(" · ");
      idl.hidden = false;
    }
    pl.append(row(t("Orphan agent processes"), t("Not collected yet")));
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
    const { rests, on, failed } = summary();
    const lines = ["magpie Doctor · " + new Date().toLocaleString(intlLang())];
    if (lastGateway) lines.push(t("Gateway") + " " + t(lastGateway.running ? "running" : "not running"));
    lines.push([
      t("Providers in use") + ": " + on,
      t("Resting keys & accounts") + ": " + rests.length,
      t("Failed requests") + ": " + failed,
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
  // testLabel is the button's and the question's line: how many models a
  // run would ask, singular when it is one
  const testLabel = (n, question) => {
    if (question) return n === 1 ? t("Test {n} model?", { n }) : t("Test {n} models?", { n });
    return n === 1 ? t("Test {n} model", { n }) : t("Test {n} models", { n });
  };
  // testOutcomeText is a run's last line: how many passed, and each failed
  // model with why, drawn the same after a redraw as when the run ended
  const testOutcomeText = (o) => o.failed
    ? t("{passed} passed, {failed} failed: {list}", { passed: o.passed, failed: o.failed, list: o.fails.map((f) => f.mid + " — " + (f.why || t("no answer"))).join("; ") })
    : t("{passed} passed, {failed} failed", { passed: o.passed, failed: 0 });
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
  // each provider's last Test models outcome, so a redraw (the tab's own
  // 45-second read, a search, a period switch) keeps the counts and the
  // failed models' reasons instead of dropping them with the button's line
  const testOutcome = new Map();
  // the providers whose turned-off models are unfolded, by provider id
  const openOff = new Set();
  // what each model said it is, by "provider/model": kept in localStorage so
  // a look at it stays across a restart too. It is a self-report, not a
  // secret, so it is safe there; kept to the last 400 models.
  const IDENT_KEY = "magpie.doctor.ident";
  const identOf = (() => {
    try {
      const v = JSON.parse(localStorage.getItem(IDENT_KEY) || "{}");
      return new Map(Object.entries(v && typeof v === "object" ? v : {}));
    } catch {
      return new Map();
    }
  })();
  const saveIdent = () => {
    try {
      let o = Object.fromEntries(identOf);
      const ks = Object.keys(o);
      if (ks.length > 400) o = Object.fromEntries(ks.slice(-400).map((k) => [k, o[k]]));
      localStorage.setItem(IDENT_KEY, JSON.stringify(o));
    } catch {}
  };
  // the T·V·S a Test all settled, by "provider/model": kept in localStorage
  // too, so a test's result stays across a restart (the last 400)
  const CAPS_KEY = "magpie.doctor.caps";
  const capsOf = (() => {
    try {
      const v = JSON.parse(localStorage.getItem(CAPS_KEY) || "{}");
      return new Map(Object.entries(v && typeof v === "object" ? v : {}));
    } catch {
      return new Map();
    }
  })();
  const saveCaps = () => {
    try {
      let o = Object.fromEntries(capsOf);
      const ks = Object.keys(o);
      if (ks.length > 400) o = Object.fromEntries(ks.slice(-400).map((k) => [k, o[k]]));
      localStorage.setItem(CAPS_KEY, JSON.stringify(o));
    } catch {}
  };
  // the last failure's words, by "provider/model", for this visit
  const testErr = new Map();
  // modelStatOf is the model's numbers in the tab's period, by provider/model:
  // its calls, failures, first token and speed, and the ranking's score and
  // grade where the period held enough calls to rank it. A model under the
  // ranking's gate is still here, without a score.
  function modelStatOf(p, m) {
    const all = seen.modelStats?.models || seen.modelStats || {};
    return all[p.id + "/" + m.id] || null;
  }
  const kNum = (n) => (n == null || n === 0 ? "—" : n >= 1e6 ? Math.round(n / 1e5) / 10 + "M" : n >= 1000 ? Math.round(n / 1000) + "k" : String(n));
  function healthCell(grade, score) {
    if (!grade) {
      const dash = el("div", "dr-num dr-hcell", "—");
      dash.title = t("Not ranked in this period");
      return dash;
    }
    const h = el("div", "dr-hcell");
    h.append(el("span", "dr-gr " + grade, grade), el("span", "dr-hs", score != null ? String(score) : ""));
    return h;
  }
  // what this visit's Test all said of each model, by "provider/model":
  // the identity itself is kept in localStorage too, the verdict comes
  // from Go (provider.CompareIdentity) and is this visit's until the next
  // reload reads the persisted one
  const verdictOf = new Map();
  // modelIdentity reads a model's self-report: the server's kept copy
  // (providers.json's caps or caps.json's probe) first, so a restart shows
  // it, then this visit's own store; it is a self-report, not proof.
  function modelIdentity(p, m) {
    return p.caps?.[m.id]?.identity || p.capProbe?.models?.[m.id]?.identity || identOf.get(p.id + "/" + m.id) || "";
  }
  // identityVerdict is Go's comparison of the self-report with the label:
  // "same", "different" or "unknown" — never the window's own guess.
  function identityVerdict(p, m) {
    return verdictOf.get(p.id + "/" + m.id) || p.caps?.[m.id]?.identityMatch || p.capProbe?.models?.[m.id]?.identityMatch || "";
  }
  // factsFor is the small line under a row: the score's parts, what it failed
  // with, the upstream name requests go out under, and what it is — the
  // numbers are the row's columns
  function factsFor(p, m, st) {
    const ref = p.id + "/" + m.id;
    const box = el("div", "dr-facts");
    const add = (k, v) => { if (v == null || v === "") return; const s = el("span", ""); s.append(el("span", "dr-fk", k + " "), el("span", "", String(v))); box.append(s); };
    const push = (txt) => { const s = el("span", ""); s.append(el("span", "dr-fk", txt)); box.append(s); };
    if (st && st.parts && st.parts.length) {
      const pv = (key) => { const x = st.parts.find((z) => z.key === key); return x ? Math.round(x.points) : 0; };
      push(t("Score parts: served {a}, stood {b}, fast {c}, soon {d}, fresh {e}", { a: pv("served"), b: pv("stood"), c: pv("fast"), d: pv("soon"), e: pv("fresh") }));
    }
    if (st && st.causes && st.causes.length) push(t("Failure causes") + ": " + st.causes.map((c) => drCause(c.key) + " " + c.count).join(" · "));
    add(t("Input"), m.inputs && m.inputs.length ? m.inputs.join("/") : "");
    add(t("Output"), m.outputs && m.outputs.length ? m.outputs.join("/") : "");
    add(t("Model reasoning levels"), m.efforts && m.efforts.length ? (m.efforts.length > 1 ? m.efforts[0] + "…" + m.efforts[m.efforts.length - 1] : m.efforts[0]) : "");
    if (m.free) add(t("Model price"), t("Free"));
    else if (m.price && (m.price.input || m.price.output)) add(t("Model price"), "$" + m.price.input + "/$" + m.price.output + "/M");
    add(t("Release day"), m.released);
    add(t("Protocol"), m.api || (m.auto && m.auto.length ? m.auto.join("/") : ""));
    // the upstream name is what requests go out under, always shown: the
    // wire name, else the vendor's id, else magpie's own, with the id it
    // differs from
    const up = m.wire || m.vendor || m.id;
    if (up) add(t("Upstream model name"), up + (up !== m.id ? " · " + t("renamed from {id}", { id: m.id }) : ""));
    if (m.load != null) add(t("Model load"), Math.round(m.load) + "%");
    const known = modelIdentity(p, m);
    if (known) {
      push(t("It says: {text} (self-report, for reference only)", { text: known }));
      if (identityVerdict(p, m) === "different") push(t("Its self-report names another model: {text}", { text: known }));
    }
    const terr = testErr.get(ref);
    if (terr) push(t("Last test failed: {why}", { why: terr }));
    return box;
  }
  // buildRow is one model's row: name, T·V·S, health, context/output, calls,
  // success/fail, first token/speed, last check — the period's model stats
  function buildRow(p, m) {
    const ref = p.id + "/" + m.id;
    const st = modelStatOf(p, m);
    const r = el("div", "dr-mrow");
    r.setAttribute("data-dr-model", m.id);
    const who = el("div", "dr-mname");
    const txt = el("div", "dr-mtext");
    txt.append(el("div", "name", m.name || m.id));
    if (m.name && m.name !== m.id) txt.append(el("div", "sub", m.id));
    who.append(txt, el("span", "dr-tick", ""));
    r.append(who);
    const caps = el("div", "dr-mcaps");
    caps.append(...drCapBadges(capsOf.get(ref) || p.caps?.[m.id]));
    r.append(caps);
    const hcell = healthCell(st?.grade, st?.score);
    const mismatch = identityVerdict(p, m) === "different";
    if (mismatch) {
      const flag = el("span", "dr-mismatch", "≠");
      flag.title = t("Its self-report names another model: {text}", { text: modelIdentity(p, m) });
      hcell.append(flag);
    }
    if (st && st.calls > 0 && st.calls < 20) {
      const thin = el("span", "dr-thin", "?");
      thin.title = t("Only {n} calls this period — the score has a small sample", { n: st.calls });
      hcell.append(thin);
    }
    r.append(hcell);
    r.append(el("div", "dr-num dr-ctx", kNum(m.context) + " / " + kNum(m.output)));
    const calls = st?.calls || 0;
    r.append(el("div", "dr-num dr-calls", calls ? kNum(calls) : "—"));
    const errors = st?.errors || 0;
    r.append(el("div", "dr-num dr-rate", calls ? Math.round(((calls - errors) / calls) * 100) + "% / " + errors : "—"));
    const ttft = st?.timed && st.ttft ? Math.round(st.ttft) : 0;
    const speed = st?.tps ? Math.round(st.tps) : 0;
    r.append(el("div", "dr-num dr-speed", (ttft ? ttft + "ms" : "—") + " / " + (speed ? speed + "t/s" : "—")));
    const at = p.capProbe?.models?.[m.id];
    const when = at
      ? (at.ok ? "" : t("failed") + " · ") +
        (at.at ? new Date(at.at).toLocaleString(intlLang(), { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "") +
        (at.interval ? " · " + t("checked every {n} day(s)", { n: Math.round(at.interval / 86400000) }) : "")
      : t("Not collected yet");
    r.append(el("div", "dr-num dr-mcheck", when));
    return r;
  }
  function modelBlock(p, m, off) {
    const box = el("div", "dr-mblock" + (off ? " dr-off" : ""));
    box.append(buildRow(p, m), factsFor(p, m, modelStatOf(p, m)));
    return box;
  }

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
    const isSel = (p, m) => (p.chosen && p.chosen.length ? p.chosen.includes(m.id) : m.on !== false);
    const have = (providers || []).filter((p) => (p.models || []).length);
    const blocks = [];
    for (const p of have) {
      const pm = matchP(p);
      const all = p.models || [];
      const matched = all.filter((m) => pm || matchM(m));
      const used = q ? matched : all.filter((m) => isSel(p, m));
      const unused = q ? [] : all.filter((m) => !isSel(p, m));
      if (used.length || unused.length) blocks.push({ p, used, unused });
    }
    if (search) search.hidden = !have.length;
    none.hidden = !!have.length;
    noMatch.hidden = !(q && have.length && !blocks.length);
    if (q) noMatch.textContent = t("No model matches “{q}”.", { q });
    if (!blocks.length) return;
    for (const { p, used, unused } of blocks) {
      const card = el("section", "dr-model-card");
      const head = el("div", "dr-head");
      const open = linkBtn(t("Open provider"), () => openProvider(p.id), "dr-open");
      // the dropdown after the provider opens its turned-off models
      const drop = el("button", "dr-drop" + (openOff.has(p.id) ? " open" : ""));
      drop.type = "button";
      drop.append(el("span", "lbl", openOff.has(p.id) ? t("Hide {n} not in use", { n: unused.length }) : t("Show {n} not in use", { n: unused.length })), el("span", "cv", "▾"));
      if (unused.length) drop.onclick = () => { if (openOff.has(p.id)) openOff.delete(p.id); else openOff.add(p.id); drawModelTab(lastProviders); };
      else drop.hidden = true;
      // the test button sits in the provider's own row, beside Open provider
      const ids = drTestIds(p);
      const why = drNoTest(p);
      const controls = [];
      let run = "";
      const say = el("div", "hint dr-model-result");
      const was = testOutcome.get(p.id);
      if (was) say.textContent = testOutcomeText(was);
      const stop = () => {
        for (const ctl of controls.splice(0)) ctl.abort();
        if (run) api("provider/teststop", { run }).catch(() => {});
      };
      // one button for all three, one request for the provider's models:
      // does it answer, what can it do (T·V·S), and what does it say it is;
      // each row ticks as its own answer lands
      let tb = null;
      const runTest = async (btn) => {
        run = Math.random().toString(36).slice(2);
        const ctl = new AbortController();
        controls.push(ctl);
        modelTesting++;
        testOutcome.delete(p.id);
        btn.textContent = t("Stop");
        const total = ids.length;
        let done = 0;
        const fails = [];
        say.textContent = t("Tested {n} of {total}", { n: 0, total });
        const tick = (mid, bad, why) => {
          const row = card.querySelector(`[data-dr-model="${CSS.escape(mid)}"]`);
          if (row) row.classList.add(bad ? "dr-err" : "dr-done");
          const mark = row?.querySelector(".dr-tick");
          if (mark) { mark.textContent = bad ? "✗" : "✓"; if (bad && why) mark.title = why; }
          if (bad) {
            testErr.set(p.id + "/" + mid, why);
            fails.push({ mid, why });
          }
          done += 1;
          say.textContent = t("Tested {n} of {total}", { n: done, total });
        };
        try {
          // one request for every model: the server asks them a few at a
          // time, and each answer lands on its own row
          const r = await api("provider/test", { id: p.id, test: ids, caps: true, identity: true, run }, null, ctl.signal);
          const results = new Map((r.results || []).map((got) => [got.model, got]));
          const kept = {};
          for (const mid of ids) {
            const got = results.get(mid);
            if (got) {
              const ref = p.id + "/" + mid;
              const row = card.querySelector(`[data-dr-model="${CSS.escape(mid)}"]`);
              const r2 = card.querySelector(`[data-dr-model="${CSS.escape(mid)}"] .dr-mcaps`);
              if (r2 && got.caps) {
                capsOf.set(ref, got.caps);
                saveCaps();
                r2.replaceChildren(...drCapBadges(got.caps));
              }
              if (got.identity) {
                identOf.set(ref, got.identity);
                saveIdent();
                verdictOf.set(ref, got.identityMatch || "");
                // the row's flag appears as the answer lands, as a reload
                // would draw it from the kept verdict
                if (got.identityMatch === "different" && row) {
                  const hcell = row.querySelector(".dr-hcell");
                  if (hcell && !hcell.querySelector(".dr-mismatch")) {
                    const flag = el("span", "dr-mismatch", "≠");
                    flag.title = t("Its self-report names another model: {text}", { text: got.identity });
                    hcell.append(flag);
                  }
                }
              }
              // the result goes with the provider too (providers.json,
              // POST provider/caps), so the Doctor reads it after a restart
              // instead of only from localStorage
              const one = { ...(got.caps || {}) };
              if (got.identity) one.identity = got.identity;
              if (Object.keys(one).length) {
                // the page's own copy too, so a redraw this visit reads the
                // answer just in, not the one before it
                if (!p.caps) p.caps = {};
                p.caps[mid] = { ...(p.caps[mid] || {}), ...one };
                if (got.identity) p.caps[mid].identityMatch = got.identityMatch || "";
                kept[mid] = one;
              }
            }
            tick(mid, !got || !!got.error, got?.error);
          }
          // one post for every model's result, not one a model: the run's
          // answers go with the provider together
          if (Object.keys(kept).length) api("provider/caps", { id: p.id, capsResults: kept }).catch(() => {});
          if (!ctl.signal.aborted) {
            // the run's outcome stays, on this line and through a redraw:
            // how many passed, and each failed model with its reason,
            // where the read time used to replace it
            const failed = fails.length, passed = total - failed;
            const outcome = { passed, failed, fails };
            testOutcome.set(p.id, outcome);
            say.textContent = testOutcomeText(outcome);
          }
        } catch (e) {
          if (!ctl.signal.aborted) for (const mid of ids) tick(mid, true, String(e?.message || e));
        } finally {
          const i = controls.indexOf(ctl);
          if (i >= 0) controls.splice(i, 1);
          modelTesting--;
          if (!controls.length) btn.textContent = btn.dataset.label;
        }
      };
      if (ids.length && !why) {
        const label = testLabel(ids.length, false);
        tb = el("button", "text action dr-testbtn", label);
        tb.type = "button";
        tb.dataset.label = label;
        // a real, billable run: say how many models and what each one asks
        // for before the first request goes out
        tb.onclick = async () => {
          if (controls.length) { stop(); return; }
          // hold the card while the question is open, so a read landing
          // behind it can't replace the button the run then draws into
          modelTesting++;
          let ok = false;
          try {
            ok = await confirmAction(
              testLabel(ids.length, true),
              t("Each model is sent up to 5 real requests to its provider: one answer, three capability probes and one identity question. They may be billed or may use up a rate limit."),
              label,
            );
          } finally {
            modelTesting--;
          }
          if (ok) await runTest(tb);
        };
      }
      head.append(el("b", "", p.name || p.id), drop, el("span", "grow"), open);
      if (tb) head.append(tb);
      card.append(head);
      if (why) card.append(el("p", "hint dr-model-why", why));
      if (tb) card.append(say);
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
      // the used models in the table; a turned-off one waits behind the
      // provider's dropdown (a search shows its matches alone)
      const headCells = () => {
        const h = el("div", "dr-mrow dr-mhead");
        h.append(
          el("span", "", t("Model")), el("span", "", "T · V · S"), el("span", "", t("Model health")),
          el("span", "", t("Context / output")), el("span", "", t("Calls in the period")),
          el("span", "", t("Success / fail")), el("span", "", t("First token / speed")),
          el("span", "", t("Last automatic check")),
        );
        return h;
      };
      if (used.length) {
        const list2 = el("div", "dr-mtable");
        list2.append(headCells());
        for (const m of used) list2.append(modelBlock(p, m, false));
        card.append(list2);
      }
      if (openOff.has(p.id) && unused.length) {
        const lu = el("div", "dr-mtable dr-mtable-off");
        for (const m of unused) lu.append(modelBlock(p, m, true));
        card.append(lu);
      }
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
