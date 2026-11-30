// The Doctor page: who is resting, why, and what failed lately — and what to
// do about it. A row for each resting key or account names it and its why,
// says what to do (an appeal, a top-up, a new key), and offers Try now (the
// same gateway/unrest a provider row's button posts) and Probe and recover,
// which asks the vendor first and lifts the rest only once it answers
// (gateway/probe). Try all ends every rest in turn; the page reads itself
// again every 45 seconds while it is in sight. A second list says which keys
// and accounts are signed out, paused or off, so every one's state is here.
// A page the Doctor plugin adds to the window (kernel.js), its words in
// i18n.js beside this file. Its Models tab lists each provider's models,
// their settled capability letters and last automatic check, with Test
// models / Test capabilities buttons that send real provider/test requests
// without saving anything; its Rank tab shows Usage's standings read-only
// through the shared rank-view.js renderer. The Exceptions tab also lists
// the real model lists the desktop apps on this computer keep, read from
// their own configs (doctor_models.go), with the IDs to copy and the parsing
// steps for an app no catalog here knows.
magpie.plugin("doctor", (ctx) => {
  let page = null, reading = null;
  let lastProviders = []; // the last providers read, for a tab switched to after its read
  ctx.slots.add("page", {
    key: "doctor",
    title: "Doctor",
    html: `
  <div class="dr-tabs segs" id="drTabs" role="tablist" aria-label="Doctor">
    <button type="button" role="tab" class="opt on" data-dr="overview"></button>
    <button type="button" role="tab" class="opt" data-dr="masking"></button>
    <button type="button" role="tab" class="opt" data-dr="models"></button>
    <button type="button" role="tab" class="opt" data-dr="rank"></button>
    <button type="button" role="tab" class="opt" data-dr="unrest"></button>
  </div>
  <div class="dr-part" id="drPart-overview" data-dr-part="overview">
    <div class="dr-cards" id="drCards"></div>
    <p class="hint dr-health" id="drHealth" hidden></p>
    <div id="drMetricsHost"></div>
    <p class="hint dr-note" id="drOverviewNote"></p>
  </div>
  <div class="dr-part" id="drPart-masking" data-dr-part="masking" hidden>
    <div id="drMaskHost"></div>
  </div>
  <div class="dr-part" id="drPart-models" data-dr-part="models" hidden>
    <div class="dr-head">
      <div class="dr-title"><b id="drModelTitle"></b><span class="hint" id="drModelSub"></span></div>
      <span class="grow"></span>
      <input class="dr-model-search" id="drModelSearch" type="search" hidden />
      <button class="text action" id="drModelReload" type="button"></button>
    </div>
    <div class="dr-model-list" id="drModelList"></div>
    <p class="hint dr-none" id="drNoProviders" hidden></p>
    <p class="hint dr-none" id="drNoModelMatch" hidden></p>
  </div>
  <div class="dr-part" id="drPart-rank" data-dr-part="rank" hidden>
    <div class="dr-head">
      <div class="dr-title"><b id="drRankTitle"></b><span class="hint" id="drRankSub"></span></div>
      <span class="grow"></span>
      <button class="text action" id="drRankReload" type="button"></button>
    </div>
    <div class="dr-rank-period segs" id="drRankPeriod" role="tablist"></div>
    <div id="drRankPane"></div>
  </div>
  <div class="dr-part" id="drPart-unrest" data-dr-part="unrest" hidden>
  <div class="dr-head">
    <div class="dr-title"><b id="drTitle"></b><span class="hint" id="drSub"></span></div>
    <span class="grow"></span>
    <span class="dr-read" id="drRead"></span>
    <button class="text action" id="drCopyDiag" type="button"></button>
    <button class="text action" id="drReload" type="button"></button>
  </div>
  <div class="row-head"><span class="label" id="drRestHead"></span><span class="grow"></span><button class="text action dr-all" id="drTryAll" type="button" hidden></button><span class="dr-count" id="drRestCount"></span></div>
  <div class="list" id="drRests"></div>
  <p class="hint dr-none" id="drNoRests" hidden></p>
  <div class="row-head" id="drIdleHeadRow"><span class="label" id="drIdleHead"></span><span class="grow"></span><span class="dr-count" id="drIdleCount"></span></div>
  <div class="list" id="drIdle"></div>
  <div class="row-head"><span class="label" id="drFailHead"></span><span class="grow"></span><span class="dr-count" id="drFailCount"></span></div>
  <div class="dr-fail-period segs" id="drFailPeriod" role="tablist"></div>
  <div class="list" id="drFails"></div>
  <p class="hint dr-none" id="drNoFails" hidden></p>
  <div class="row-head" id="drProbeHeadRow" hidden><span class="label" id="drProbeHead"></span><span class="grow"></span><span class="dr-count" id="drProbeCount"></span></div>
  <div class="list" id="drProbe"></div>
  <p class="hint dr-note" id="drNote"></p>
  <div class="row-head" id="drModelsHeadRow" hidden><span class="label" id="drModelsHead"></span><span class="grow"></span><button class="text action" id="drCopySteps" type="button" hidden></button></div>
  <div class="list" id="drModels"></div>
  <p class="hint dr-none" id="drNoModels" hidden></p>
  </div>
  <div class="plugin-slot" data-slot="doctor" hidden></div>`,
    mount(main) {
      page = main;
      const tabNames = {
        overview: "Doctor tab: Overview", masking: "Doctor tab: Masking", models: "Doctor tab: Models",
        rank: "Doctor tab: Ranking", unrest: "Doctor tab: Exceptions",
      };
      for (const b of main.querySelectorAll("#drTabs button")) b.textContent = t(tabNames[b.dataset.dr]);
      main.querySelector("#drOverviewNote").textContent = t("Health at a glance. The other tabs hold masking, model checks, ranking and exceptions.");
      main.querySelector("#drModelTitle").textContent = t("Doctor tab: Models");
      main.querySelector("#drModelSub").textContent = t("Each provider's models, their answers and capabilities; test buttons send real requests.");
      main.querySelector("#drModelReload").textContent = t("Read again");
      main.querySelector("#drNoProviders").textContent = t("No provider has models to show.");
      main.querySelector("#drRankTitle").textContent = t("Doctor tab: Ranking");
      main.querySelector("#drRankSub").textContent = t("Which providers and models answered best, by period. The full list lives in Usage.");
      main.querySelector("#drRankReload").textContent = t("Read again");
      main.querySelector("#drTitle").textContent = t("Doctor");
      main.querySelector("#drSub").textContent = t("Who is resting, why, and what failed lately");
      main.querySelector("#drReload").textContent = t("Read again");
      main.querySelector("#drRestHead").textContent = t("Resting now");
      main.querySelector("#drTryAll").textContent = t("Try all");
      main.querySelector("#drIdleHead").textContent = t("Not in use");
      main.querySelector("#drFailHead").textContent = t("Failed lately");
      main.querySelector("#drProbeHead").textContent = t("Model checks");
      main.querySelector("#drNoRests").textContent = t("Nothing is resting now.");
      main.querySelector("#drNoFails").textContent = t("Nothing failed lately.");
      main.querySelector("#drNote").textContent = t("Resting is magpie passing a key or account over until its time. Try now asks it again at once; refused again, it rests again.");
      main.querySelector("#drModelsHead").textContent = t("Real model lists");
      main.querySelector("#drCopySteps").textContent = t("Copy the parsing steps");
      main.querySelector("#drNoModels").textContent = t("No local model list was found.");
      main.querySelector("#drCopyDiag").textContent = t("Copy diagnosis");
      main.querySelector("#drModelSearch").placeholder = t("Search models");
      main.querySelector("#drReload").onclick = () => load();
      main.querySelector("#drModelReload").onclick = () => load();
      main.querySelector("#drRankReload").onclick = () => loadRank(true);
      main.querySelector("#drCopyDiag").onclick = copyDiag;
      main.querySelector("#drModelSearch").oninput = () => drawModelTab(lastProviders);
      for (const b of main.querySelectorAll("#drTabs button")) b.onclick = () => switchPart(b.dataset.dr);
    },
    open() {
      load();
      const wanted = window.doctorPartWanted;
      window.doctorPartWanted = null;
      switchPart(wanted || currentPart || "overview");
    },
    // the window came back: read the part in sight again, quietly (an answer
    // that hasn't changed draws the same page); the 45-second beat stays on
    // unrest alone, so neither new tab adds a poll
    refresh() {
      if (!page || document.hidden) return;
      if (currentPart === "unrest") load(true);
      else if (currentPart === "models") load(true);
      else if (currentPart === "rank") loadRank(true);
    },
    leave() {
      // Masking and Metrics are borrowed into our tabs; put their views back
      // where the window expects them so show()'s own hiding works again
      unhostAll();
    },
  });

  // ---- the unified Doctor's parts ----------------------------------------
  let currentPart = "overview";
  // what the last read kept, for Copy diagnostics: the page reads itself
  // again every 45 seconds, so the copy is of what is on the page
  let lastUnmoved = [], lastCatalogs = [], lastGateway = null, lastHourly = null;
  let lastFailTotal = 0, lastRests = [], lastIdle = [], lastFails = [], lastProbes = [];
  // Failed lately's period: the ledger's month is what "lately" meant
  // before the strip, and stays the default
  const DR_FAIL_PERIODS = [["today", "Today"], ["7d", "7 days"], ["30d", "30 days"]];
  let failPeriod = "30d";
  // view id -> { home, hosted }: Masking and Metrics live as their own views
  // but are borrowed into our tabs, keeping their hooks and variables intact.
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
    if (currentPart === "masking" && name !== "masking") unhostView("masking");
    if (currentPart === "overview" && name !== "overview") unhostView("metrics");
    currentPart = name;
    for (const b of page.querySelectorAll("#drTabs button")) {
      const on = b.dataset.dr === name;
      b.classList.toggle("on", on);
      if (on) b.setAttribute("aria-selected", "true"); else b.removeAttribute("aria-selected");
    }
    for (const part of page.querySelectorAll(".dr-part")) part.hidden = part.dataset.drPart !== name;
    if (name === "masking") hostView("masking", "drMaskHost");
    else if (name === "overview") hostView("metrics", "drMetricsHost");
    else if (name === "unrest") load(true);
    else if (name === "models") { drawModelTab(lastProviders); load(true); }
    else if (name === "rank") loadRank();
    // neither new tab polls; a rank read already on the way when we leave
    // is cancelled so a stale answer can't redraw a hidden tab
    if (name !== "rank") cancelRank();
  }

  window.showDoctorPart = (name) => { if (page) switchPart(name); };

  // jump: a count card's way to the list it counts — the tab first, then the
  // section's own heading, so a click lands on it rather than the top
  function jump(part, sel) {
    switchPart(part);
    requestAnimationFrame(() => page?.querySelector(sel)?.scrollIntoView({ block: "start" }));
  }

  // renderFailStrip: the failed list's periods, the reader's pick kept on
  // the page (not localStorage: the Doctor writes nothing) and read again
  function renderFailStrip() {
    const seg = page?.querySelector("#drFailPeriod");
    if (!seg) return;
    seg.replaceChildren();
    for (const [id, name] of DR_FAIL_PERIODS) {
      const b = el("button", "opt" + (id === failPeriod ? " on" : ""), t(name));
      b.type = "button";
      b.setAttribute("role", "tab");
      b.setAttribute("aria-selected", String(id === failPeriod));
      b.onclick = () => { if (id !== failPeriod) { failPeriod = id; renderFailStrip(); load(true); } };
      seg.append(b);
    }
  }

  // copyDiag: what the page says, as plain text, for a bug report or for
  // someone helping — the counts, each rest with its why, what is not in
  // use, the period's failures and the model checks, in the page's words
  function copyDiag() {
    const btn = page?.querySelector("#drCopyDiag");
    if (!btn) return;
    const lines = ["magpie Doctor · " + new Date().toLocaleString(intlLang())];
    if (lastGateway) lines.push(t("Gateway") + " " + t(lastGateway.running ? "running" : "not running"));
    lines.push([
      t("providers") + ": " + lastProviders.filter((p) => !p.off).length,
      t("Resting now") + ": " + lastRests.length,
      t("Failed lately") + ": " + lastFailTotal,
      t("Not in use") + ": " + lastIdle.length,
    ].join(" · "));
    if (lastRests.length) {
      lines.push("", t("Resting now"));
      for (const x of lastRests) lines.push("- " + [x.p.name, x.name, restName(x.rest), restBack(x.rest.until)].filter(Boolean).join(" · "));
    }
    if (lastIdle.length) {
      lines.push("", t("Not in use"));
      for (const x of lastIdle) lines.push("- " + [x.p.name, x.name, t(x.state)].filter(Boolean).join(" · "));
    }
    if (lastFails.length) {
      const period = DR_FAIL_PERIODS.find(([id]) => id === failPeriod)?.[1] || "30 days";
      lines.push("", t("Failed lately") + " (" + t(period) + ")");
      for (const f of lastFails) {
        lines.push("- " + [f.name, f.why, f.n + "×", f.last ? new Date(f.last.t).toLocaleString(intlLang()) : "", f.said].filter(Boolean).join(" · "));
      }
    }
    if (lastProbes.length) {
      lines.push("", t("Model checks"));
      for (const x of lastProbes) {
        lines.push("- " + [x.p.name + " · " + x.model, x.at.ok ? t("Probe answered, no detail") : t("failed"), x.at.at ? new Date(x.at.at).toLocaleString(intlLang()) : ""].filter(Boolean).join(" · "));
      }
    }
    copy(lines.join("\n"), t("Diagnosis"), btn);
  }

  const kindWords = (kind) => t(kind === "key" ? "Key" : kind === "account" ? "account" : "Provider");

  // restLines: every key and account of a provider the gateway is passing
  // over, with the rest it rests — and the provider itself, when its vendor
  // refused it whole (a firewall, its web page where an API should answer),
  // which no key's or account's own row carries
  const restLines = (p) => {
    const out = [];
    if (p.rest) out.push({ p, name: "", kind: "provider", rest: p.rest });
    for (const k of p.keyList || []) if (k.rest) out.push({ p, name: k.name || k.masked || k.id || t("Key"), kind: "key", rest: k.rest });
    for (const l of p.account?.logins || []) if (l.rest) out.push({ p, name: l.alias || l.user || t("account"), kind: "account", rest: l.rest });
    // one model of an account rests alone, the account's others still
    // answering (#1960): said by accountRests, not by a login's own rest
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

  // idleLines: the keys and accounts that take no request for another
  // reason than a rest — the account's sign-in lapsed, the account paused,
  // the key or provider switched off — so every one's state is on the page.
  // A retired built-in whose accounts haven't moved yet has no key or
  // account row to say it with (unmoved, from /api/providers), and nothing
  // serves them at all, so it is said first.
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

  // failsOf: the failed requests of the ledger, by provider, why and the
  // key or account that answered them, the most frequent first, each with
  // its last one — so the page names which key failed, not only where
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

  // restBad: a rest a key or account doesn't come out of by waiting — its
  // sign-in refused, its credit gone, or its vendor refusing the key
  // itself (by "key"). A restricted or unverified account is not this: it
  // rests amber, with its word, as the Providers page marks it.
  const restBad = (r) => r.why === "auth" || r.why === "credit" || r.by === "key";

  // adviceFor: what to do about a rest, copied in short from the Routing
  // page's restHow (639-679 there) — a plugin's words are its own, so the
  // two don't import each other. A rate limit or an outage says nothing:
  // it lifts by itself.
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

  // restName: the why a rest is said with — its status, its word, and the
  // one model it is for when it is only one model's
  const restName = (r) => (r.status ? r.status + " · " : "") + keyRestWords(r) + (r.model ? " · " + r.model : "");

  const card = (n, what, go) => {
    const c = el("button", "dr-card");
    c.type = "button";
    c.append(el("b", "", String(n)), el("span", "", what));
    if (go) c.onclick = go;
    return c;
  };

  // probeLine: one model's last capability check, as the Exceptions' Model
  // checks row and the Models tab's per-model line both say it — what the
  // check settled, when and how often it is asked again. The DOM is the one
  // the Model checks list has always had (.name/.sub/.hint), so its words
  // and date stay the same in both places.
  function probeLine(p, model, at) {
    const row = el("div", "row dr-rest" + (at.ok ? "" : " bad"));
    const who = el("div", "who");
    who.append(el("div", "name", p.name + " · " + model));
    who.append(el("div", "sub", at.ok ? (at.said || t("Probe answered, no detail")) : (at.said || t("failed"))));
    const when = el("div", "dr-when", at.at ? new Date(at.at).toLocaleString(intlLang()) : "");
    if (at.interval) {
      const days = Math.round(at.interval / 86400000);
      when.append(el("div", "hint", t("checked every {n} day(s)", { n: days })));
    }
    row.append(who, when);
    return row;
  }

  const idleCount = (lines) => ["Unserved", "Signed out", "Paused", "turned off"]
    .map((w) => [t(w), lines.filter((x) => x.state === w).length])
    .filter(([, n]) => n)
    .map(([w, n]) => w + " " + n)
    .join(" · ");

  function draw(providers, rows) {
    const rest = providers.flatMap(restLines);
    const idle = idleLines(providers, lastUnmoved);
    const fails = failsOf(rows);
    const total = lastFailTotal || rows.length;
    const probes = providers.flatMap((p) => {
      if (!p.capProbe?.models) return [];
      return Object.entries(p.capProbe.models).map(([model, at]) => ({ p, model, at }));
    }).sort((a, b) => new Date(b.at.at || 0) - new Date(a.at.at || 0));
    const on = providers.filter((p) => !p.off);
    lastRests = rest;
    lastIdle = idle;
    lastFails = fails;
    lastProbes = probes;
    // the overview's health line: the gateway's state from the providers
    // read, and the last 24 hours when the hourly read answered (a failed
    // one says only the state, never "no calls")
    const health = page.querySelector("#drHealth");
    if (lastGateway) {
      const pts = lastHourly?.points || [];
      const calls = pts.reduce((n, x) => n + (x.calls || 0), 0);
      const errors = pts.reduce((n, x) => n + (x.errors || 0), 0);
      const said = [t("Gateway") + " " + t(lastGateway.running ? "running" : "not running")];
      if (pts.length) said.push(t("{calls} calls · {errors} failed in 24 hours", { calls, errors }));
      health.textContent = said.join(" · ");
      health.hidden = false;
    } else {
      health.hidden = true;
    }
    // each card goes to the list it counts: the models' tab for providers,
    // the section's heading in Exceptions for the rest
    page.querySelector("#drCards").replaceChildren(
      card(on.length, t("providers"), () => switchPart("models")),
      card(rest.length, t("resting"), () => jump("unrest", "#drRestHead")),
      card(total, t("failed lately"), () => jump("unrest", "#drFailHead")),
      card(idle.length, t("not taking requests"), () => jump("unrest", "#drIdleHeadRow")),
    );
    renderFailStrip();
    page.querySelector("#drRestCount").textContent = rest.length ? t("{n} keys and accounts", { n: rest.length }) : "";
    page.querySelector("#drIdleCount").textContent = idle.length ? idleCount(idle) : "";
    page.querySelector("#drFailCount").textContent = total
      ? (rows.length < total ? t("{n} requests · showing {m}", { n: total, m: rows.length }) : t("{n} requests", { n: total }))
      : "";
    page.querySelector("#drIdleHeadRow").hidden = !idle.length;
    page.querySelector("#drIdle").hidden = !idle.length;
    page.querySelector("#drProbeHeadRow").hidden = !probes.length;
    page.querySelector("#drProbeCount").textContent = probes.length ? t("{n} models", { n: probes.length }) : "";
    const probeList = page.querySelector("#drProbe");
    probeList.replaceChildren();
    for (const x of probes) probeList.append(probeLine(x.p, x.model, x.at));
    const none = page.querySelector("#drNoRests"), noFail = page.querySelector("#drNoFails");
    none.hidden = !!rest.length;
    noFail.hidden = !!fails.length;

    // Try all: every rest ended in turn, a fifth of a second apart. Each
    // one is the Try now a row has; asking the vendor for all of them at
    // once is what this is not (that's a probe, and a burst at a vendor).
    const all = page.querySelector("#drTryAll");
    all.hidden = !rest.length;
    all.disabled = false;
    all.onclick = async () => {
      all.disabled = true;
      try {
        for (let i = 0; i < rest.length; i++) {
          if (i) await new Promise((go) => setTimeout(go, 200));
          await api("gateway/unrest", { key: rest[i].rest.key });
        }
        status(t("Every rest was tried"), "ok");
        await fresh();
      } catch (e) { statusErr(e); all.disabled = false; }
    };

    const list = page.querySelector("#drRests");
    list.replaceChildren();
    for (const x of rest) {
      const row = el("div", "row dr-rest" + (restBad(x.rest) ? " bad" : ""));
      const who = el("div", "who");
      who.append(el("div", "name", x.p.name), el("div", "sub", x.kind === "provider" ? kindWords(x.kind) : x.name + " · " + kindWords(x.kind)));
      const advice = adviceFor(x.rest);
      if (advice) who.append(el("div", "hint dr-advice", advice));
      // a rest the gateway asks its vendor about in the background says so:
      // it lifts as soon as that list answers, not only at its time
      if (x.rest.probed) who.append(el("div", "hint", t("checked in the background, back as soon as it answers")));
      const why = el("div", "dr-why", restName(x.rest));
      if (x.rest.error) why.title = x.rest.error;
      const when = el("div", "dr-when", restBack(x.rest.until));
      const acts = el("div", "dr-acts");
      const go = el("button", "text action dr-try", t("Try now"));
      go.title = t("Ends the rest: the next request asks it again. Refused again, it rests again.");
      go.onclick = async () => {
        go.disabled = true;
        try { await api("gateway/unrest", { key: x.rest.key }); status(t("It is asked again now"), "ok"); await fresh(); }
        catch (e) { statusErr(e); go.disabled = false; }
      };
      // Probe and recover: the vendor is asked first (its model list, which
      // costs no allowance), and only an answer lifts the rest. One rest at
      // a time, never all of them: a burst is the vendor's to refuse.
      const probe = el("button", "text action dr-probe", t("Probe and recover"));
      probe.onclick = async () => {
        probe.disabled = true;
        try {
          const a = await api("gateway/probe", { key: x.rest.key });
          if (a.lifted) status(t("It answered: the rest is lifted"), "ok");
          else status(t("Its rest stands"));
          await fresh();
        } catch (e) { statusErr(e); probe.disabled = false; }
      };
      const open = el("button", "text action dr-open", t("Open provider"));
      open.onclick = () => openProvider(x.p.id);
      acts.append(go, probe, open);
      row.append(who, why, when, acts);
      list.append(row);
    }

    const ilist = page.querySelector("#drIdle");
    ilist.replaceChildren();
    for (const x of idle) {
      const row = el("div", "row dr-rest dr-idle" + (x.unmoved ? " dr-unmoved" : ""));
      const who = el("div", "who");
      who.append(el("div", "name", x.p.name), el("div", "sub", x.kind === "provider" ? kindWords(x.kind) : x.name + " · " + kindWords(x.kind)));
      // a retired built-in with unmoved accounts: nothing serves them, and
      // the move is on the Providers page (the doctor changes no config)
      if (x.unmoved) who.append(el("div", "hint dr-advice", t("{name}'s built-in subscription is retired, and its accounts haven't moved to its plugin yet", { name: x.p.name })));
      const state = el("div", "dr-why", t(x.state));
      const acts = el("div", "dr-acts");
      const open = el("button", "text action dr-open", t("Open provider"));
      // an unmoved built-in has no row of its own on the Providers page: it
      // is its line at the top, where the move is, so the page is opened
      open.onclick = x.unmoved ? () => show("providers") : () => openProvider(x.p.id);
      acts.append(open);
      row.append(who, state, acts);
      ilist.append(row);
    }

    const flist = page.querySelector("#drFails");
    flist.replaceChildren();
    for (const f of fails) {
      const row = el("div", "row dr-fail");
      const who = el("div", "who");
      const said = [f.last?.model, f.who ? kindWords(f.last?.providerKeyName ? "key" : "account") + " " + f.who : "", f.said]
        .filter(Boolean).join(" · ");
      who.append(el("div", "name", f.name), el("div", "sub", said));
      const why = el("div", "dr-why", f.why);
      const n = el("div", "dr-count", f.n + "×");
      const when = el("div", "dr-when", f.last ? new Date(f.last.t).toLocaleString(intlLang()) : "");
      const acts = el("div", "dr-acts");
      const open = el("button", "text action dr-open", t("Open provider"));
      open.onclick = () => openProvider(f.last?.provider || f.name);
      acts.append(open);
      row.append(who, why, n, when, acts);
      flist.append(row);
    }
  }

  // The real model lists the desktop apps on this computer keep, read from
  // their own config files (read-only): a provider whose plugin lists only
  // part of them can be checked against the app's list here, its IDs
  // copied into its editor. For a widget no catalog here knows, the
  // parsing steps are copied for its agent to follow
  // (.agents/skills/local-model-catalog in magpie's own checkout).
  const DR_STEPS = [
    "按 local-model-catalog 技能解析本机真实模型列表：",
    "1. 找到该控件桌面端的数据目录（install.json / auth.json / current-owner.json），别只看默认路径；",
    "2. 只读解密登录态，不输出 Cookie、token 或密钥；",
    "3. 在它的配置里找 provider.<Name>.models，键 ≠ API id（glm-5 可能只是 model-text 的别名）；",
    "4. 排除 mock/OCR/向量/重排/内部任务入口，按 API id 去重；",
    "5. 把清单存进插件自己的 models.json，源缺失或损坏时保留最近一次有效清单；",
    "6. 用 magpie provider models <id> all 启用，并经网关发一个 max_tokens:1 的请求验证。",
  ].join("\n");

  function drawModels(catalogs, providers) {
    const head = page.querySelector("#drModelsHeadRow");
    const list = page.querySelector("#drModels");
    const none = page.querySelector("#drNoModels");
    const steps = page.querySelector("#drCopySteps");
    list.replaceChildren();
    const rows = (catalogs || []).filter((c) => c.source);
    head.hidden = steps.hidden = none.hidden = !rows.length;
    if (!rows.length) return;
    for (const c of rows) {
      const row = el("div", "row dr-model");
      const who = el("div", "who");
      const ids = (c.models || []).map((m) => m.id);
      const shown = ids.slice(0, 6).join(", ") + (ids.length > 6 ? " …" : "");
      who.append(el("div", "name", c.app), el("div", "sub", `${c.provider} · ${t("{n} models", { n: c.count || ids.length })} · ${c.source}`));
      if (shown) who.append(el("div", "hint dr-ids", shown));
      const acts = el("div", "dr-acts");
      const copyIds = el("button", "text action", t("Copy model IDs"));
      copyIds.onclick = () => copy(ids.join("\n"), t("Model IDs"), copyIds);
      acts.append(copyIds);
      if ((providers || []).some((x) => x.id === c.provider)) {
        const open = el("button", "text action dr-open", t("Open provider"));
        open.onclick = () => openProvider(c.provider);
        acts.append(open);
      }
      row.append(who, acts);
      if (c.error) {
        const why = el("div", "dr-why", c.error);
        why.title = c.error;
        row.append(why);
      }
      list.append(row);
    }
    steps.hidden = false;
    steps.onclick = () => copy(DR_STEPS, t("Parsing steps"), steps);
  }

  // ---- the Models tab ---------------------------------------------------
  // The provider's own models, their settled capabilities and the last
  // automatic check, with Test models / Test capabilities here on the doctor
  // page. The buttons call the same provider/test API as the provider editor
  // but change no saved configuration: Test capabilities shows what this
  // answer settled in the row; it does not POST provider/caps, so the saved
  // badges stay as they were. A decide/own-api provider says why some models
  // can't be tested — the same rule as the editor (decidesModel/decideTest).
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
    const ids = (p.chosen?.length ? p.chosen : (p.models || []).filter((m) => m.on).map((m) => m.id));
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
    const catalogs = lastCatalogs || [];
    const catOf = (p) => catalogs.find((c) => c.provider === p.id && (c.models || []).length);
    const matchP = (p) => !q || [p.id, p.name].some((s) => (s || "").toLowerCase().includes(q));
    const matchM = (m) => (m.id || "").toLowerCase().includes(q) || (m.name || "").toLowerCase().includes(q);
    list.replaceChildren();
    // a provider with models, or one with no models but a local list to
    // hold them against: a catalog-only provider says what it is missing
    const have = (providers || []).filter((p) => (p.models || []).length || catOf(p));
    // search narrows the models, never the tests: a provider's own name
    // matching shows all its models, a model matching shows only those
    const rows = [];
    for (const p of have) {
      const pm = matchP(p);
      const ms = (p.models || []).filter((m) => pm || matchM(m));
      if (pm || ms.length) rows.push({ p, models: ms });
    }
    if (search) search.hidden = !have.length;
    none.hidden = !!have.length;
    noMatch.hidden = !(q && have.length && !rows.length);
    if (q) noMatch.textContent = t("No model matches “{q}”.", { q });
    if (!rows.length) return;
    for (const { p, models } of rows) {
      const card = el("section", "dr-model-card");
      const head = el("div", "dr-head");
      const name = el("b", "", p.name || p.id);
      const open = el("button", "text action dr-open", t("Open provider"));
      open.onclick = () => openProvider(p.id);
      head.append(name, el("span", "grow"), open);
      card.append(head);
      // what a desktop app on this computer lists and magpie does not:
      // the IDs are in Exceptions' Real model lists to copy
      const cat = catOf(p);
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
          // as the editor does: stop the ask here and on the server; a failed
          // stop is swallowed, the test's own catch says why it failed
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
          modelTesting++;
          // as in the provider editor, the buttons stay clickable: their
          // label becomes Stop, and either one ends the run
          for (const b of [tm, tc]) b.textContent = t("Stop");
          say.textContent = "";
          try {
            const body = { id: p.id, test: ids, run };
            if (caps) body.caps = true;
            const r = await api("provider/test", body, null, ctl.signal);
            // only this tab's rows change; saved caps and localStorage stay
            const byModel = new Map((r.results || []).map((x) => [x.model, x]));
            for (const m of (p.models || [])) {
              const row = card.querySelector(`[data-dr-model="${CSS.escape(m.id)}"] .dr-model-caps`);
              if (!row) continue;
              const got = byModel.get(m.id);
              if (got?.caps) row.replaceChildren(...drCapBadges(got.caps));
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
      const list = el("div", "list dr-model-rows");
      for (const m of models) {
        const row = el("div", "row dr-model-row");
        row.setAttribute("data-dr-model", m.id);
        const who = el("div", "who");
        who.append(el("div", "name", m.name || m.id));
        if (m.name && m.name !== m.id) who.append(el("div", "sub", m.id));
        row.append(who);
        const caps = el("div", "dr-model-caps");
        caps.append(...drCapBadges(p.caps?.[m.id]));
        row.append(caps);
        const at = p.capProbe?.models?.[m.id];
        if (at) row.append(probeLine(p, m.id, at));
        else row.append(el("div", "dr-when"));
        list.append(row);
      }
      card.append(list);
      page.querySelector("#drModelList").append(card);
    }
  }

  // ---- the Rank tab -----------------------------------------------------
  // The standings' cards come from the same read-only renderer Usage uses
  // (plugins/usage/rank-view.js); only its read and its period strip live
  // here. No Remove button is drawn (no onRemove) and nothing is written:
  // not localStorage, not a provider. The period follows the reader's own
  // magpie.period when set, as Usage's does, but a pick here does not write
  // it back; the time zone is the reader's, omitted when there is none.
  const DR_PERIODS = [["today", "Today"], ["7d", "7 days"], ["30d", "30 days"], ["all", "All"]];
  let rankPeriod = "today";
  try { const k = localStorage.getItem("magpie.period"); if (DR_PERIODS.some(([id]) => id === k)) rankPeriod = k; } catch {}
  let rankBy = "provider";
  let rankCtl = null, rankSeq = 0, rankData = null;
  function cancelRank() { rankCtl?.abort(); rankCtl = null; }
  const drZone = () => { try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch { return ""; } };
  function renderRankStrip() {
    const seg = page.querySelector("#drRankPeriod");
    seg.replaceChildren();
    for (const [id, name] of DR_PERIODS) {
      const b = el("button", "opt" + (id === rankPeriod ? " on" : ""), t(name));
      b.type = "button";
      b.setAttribute("role", "tab");
      b.setAttribute("aria-selected", String(id === rankPeriod));
      b.onclick = () => { if (id !== rankPeriod) { rankPeriod = id; renderRankStrip(); loadRank(true); } };
      seg.append(b);
    }
  }
  function drawRank(next) {
    rankData = next;
    const pane = page.querySelector("#drRankPane");
    pane.replaceChildren();
    const tier = next?.tier || {};
    if (next?.models?.length) {
      const seg = el("div", "segs dr-rank-by");
      seg.setAttribute("role", "tablist");
      seg.setAttribute("aria-label", t("Provider standings"));
      for (const [id, name] of [["provider", "Rank by provider"], ["model", "Rank by model"]]) {
        const on = rankBy === id;
        const b = el("button", "opt" + (on ? " on" : ""), t(name));
        b.type = "button";
        b.setAttribute("role", "tab");
        b.setAttribute("aria-selected", String(on));
        b.onclick = () => { if (rankBy !== id) { rankBy = id; drawRank(rankData); } };
        seg.append(b);
      }
      pane.append(seg);
    }
    const list = el("div", "rank-list");
    const byModel = rankBy === "model" && !!next?.models?.length;
    if (byModel) for (const m of next.models) list.append(rankModel(m, tier.still));
    else for (const x of next?.providers || []) list.append(rankCard(x, tier.still));
    if (!list.childElementCount) pane.append(el("p", "rank-empty", t("No provider has enough gateway calls here in this period.")));
    else pane.append(list);
  }
  async function loadRank(quiet = false) {
    if (!page) return;
    renderRankStrip();
    const seq = ++rankSeq;
    cancelRank();
    const ctl = rankCtl = new AbortController();
    if (!quiet) page.querySelector("#drRankPane").replaceChildren(el("div", "rank-sk skeleton"));
    let q = "usage/rank?period=" + encodeURIComponent(rankPeriod);
    const zone = drZone();
    if (zone) q += "&tz=" + encodeURIComponent(zone);
    try {
      const next = await api(q, undefined, undefined, ctl.signal);
      if (seq === rankSeq && currentPart === "rank") drawRank(next);
    } catch (e) {
      if (seq === rankSeq && !ctl.signal.aborted) statusErr(e);
    } finally { if (rankCtl === ctl) rankCtl = null; }
  }

  async function load(quiet) {
    if (!page) return reading;
    if (reading) return reading;
    reading = (async () => {
      const say = page.querySelector("#drRead");
      if (!quiet) say.textContent = t("Reading…");
      try {
        const [pv, led, cats, hour] = await Promise.all([
          api("providers"),
          api("usage/requests?failed=1&limit=200&period=" + encodeURIComponent(failPeriod)),
          api("doctor/model-catalogs").catch(() => ({ catalogs: [] })),
          // the health line's 24 hours: a failed read is no line, never "no calls"
          api("usage/hourly?hours=24").catch(() => null),
        ]);
        lastGateway = pv.gateway || null;
        lastUnmoved = pv.unmoved || [];
        lastCatalogs = cats.catalogs || [];
        lastHourly = hour;
        lastFailTotal = led.total ?? (led.rows || []).length;
        lastProviders = pv.providers || [];
        draw(lastProviders, led.rows || []);
        drawModels(lastCatalogs, lastProviders);
        // the Models tab holds its own test results: a background unrest
        // read must not redraw it mid-test
        if (currentPart === "models") drawModelTab(lastProviders);
        say.textContent = t("Read {time}", { time: new Date().toLocaleTimeString(intlLang()) });
      } catch (e) {
        say.textContent = e.message || String(e);
      } finally { reading = null; }
    })();
    return reading;
  }

  // fresh: read again after any read already under way is done — a click's
  // own answer (a lifted rest) isn't left to a read that started before it
  async function fresh() {
    if (reading) await reading;
    return load(true);
  }

  // The page reads itself again while it is the one in sight: every 45
  // seconds quietly, and when the window comes back (a window hidden for a
  // while has kept what it read then). Loaded once, at the plugin's setup,
  // so a mount again after the error boundary's Try again adds no second.
  const beat = setInterval(() => { if (page && !page.hidden && !document.hidden) load(true); }, 45000);
  ctx.onDispose(() => clearInterval(beat));
  document.addEventListener("visibilitychange", () => {
    if (document.hidden || !page || page.hidden) return;
    if (currentPart === "rank") loadRank(true);
    else load(true); // unrest and the Models tab share the providers read
  });
});