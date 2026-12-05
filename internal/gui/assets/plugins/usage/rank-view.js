// Standings' read-only card rendering, shared by the Usage page, which also
// reads, pages and removes providers, and the Doctor page's ranking tab, which
// only looks. Loaded between kernel.js and app.js beside the other built-in
// clients: defining these names here runs nothing, so app.js's el/t/intlLang/
// fmtCost globals are there when a page calls them after start.js.
// A caller passes the tier's "still" days and, when it may remove a provider,
// an onRemove(id, button) callback; without one no Remove button is drawn.
const RANK_WORDS = {
  served: "Answers reached", stood: "First try", fast: "Writing pace", soon: "First token", fresh: "Still good now",
  steady: "Reliable", failing: "Still failing", "slow-start": "Late start", unpriced: "No prices held",
  rate_limit: "Rate limited", quota: "Allowance spent", credit: "Out of credit", auth: "Sign-in refused",
  overflow: "Context too long", loop: "Reply loop", restricted: "Account restricted", verify: "Verification asked",
  refused: "Content refused", prompt: "Prompt refused", cut: "Reply cut short", notice: "Vendor updating", upstream: "Vendor error", failed: "Failed",
  identity: "Names another model",
};
const rankWord = (key) => t(RANK_WORDS[key] || "Failed");
const rankNum = (n) => Number(n || 0).toLocaleString(intlLang());
const rankPct = (n, of) => t("{n}% of requests failed", { n: of > 0 ? Math.round(100 * (n || 0) / of) : 0 });
const rankInt = (n) => n ? Math.round(n).toLocaleString(intlLang()) : "";
const rankSpeed = (x) => x.decode_ms > 0 ? rankInt(x.decode_out / (x.decode_ms / 1000)) : "";
const rankWait = (x) => x.timed > 0 ? rankInt(x.ttft_ms / x.timed) : "";
const rankDate = (when) => when ? new Date(when).toLocaleDateString(intlLang(), { month: "short", day: "numeric" }) : "";
const rankPart = (p) => {
  const box = el("div", "rank-part");
  box.append(el("span", "rank-part-name", rankWord(p.key)), el("div", "rank-track"), el("span", "rank-part-points", `${rankInt(p.points)}/${rankInt(p.most)}`));
  box.querySelector(".rank-track").appendChild(el("i")).style.width = (100 * (p.points || 0) / (p.most || 1)).toFixed(1) + "%";
  box.title = t("{points} of {most} possible points", { points: rankInt(p.points), most: rankInt(p.most) });
  return box;
};
const rankMetrics = (x, tierStill) => {
  const box = el("div", "rank-metrics");
  const add = (label, value, tip) => {
    if (value === "" || value == null) return;
    const s = el("span", "rank-metric", `${t(label)} ${value}`);
    if (tip) s.title = tip;
    box.append(s);
  };
  add("Requests", rankNum(x.calls));
  add("Failed", `${rankNum(x.errors)} · ${rankPct(x.errors, x.calls)}`);
  add("Retried", rankNum(x.retried));
  if (x.timed) add("First token", t("{n} ms", { n: rankWait(x) }));
  if (rankSpeed(x)) add("Speed", t("{n} tok/s", { n: rankSpeed(x) }));
  if (x.cost) add("Cost", fmtCost(x));
  if (x.unpriced) add("No prices", rankNum(x.unpriced));
  // what one request cost here on average, the unpriced left in the "+" as
  // the Cost beside it is
  if (x.cost && x.calls) add("Cost per request", fmtCost({ cost: x.cost / x.calls, unpriced: x.unpriced }));
  // the cache's share of the prompt, shown only while every call counted
  // its cache: one whose vendor counted none (CacheUnknownCalls) leaves the
  // share unknown, not zero (#3464)
  const prompt = (x.input || 0) + (x.cache_read || 0) + (x.cache_write || 0);
  if (!x.cache_unknown_calls && prompt > 0) add("Cache hit", Math.round(100 * (x.cache_read || 0) / prompt) + "%");
  // whether it still fails now, not only over the period: the share of the
  // tier's last days that failed, the days and their counts on hover
  if (x.recentCalls) add("Failure rate, last 7 days", Math.round(100 * (x.recentErrors || 0) / x.recentCalls) + "%",
    t("Last {days} days: {calls} requests, {errors} failed", { days: tierStill || 7, calls: rankNum(x.recentCalls), errors: rankNum(x.recentErrors) }));
  return box;
};
const rankBadge = (word, tone = "info") => el("span", `badge rank-tag ${tone}`, word);
const rankTags = (x) => {
  const box = el("div", "rank-tags");
  for (const tag of x.tags || []) box.append(rankBadge(rankWord(tag.key), tag.tone === "warn" ? "warn" : tag.tone === "good" ? "free" : "ctx"));
  if (x.drop) box.append(rankBadge(t("Think about removal"), "warn"));
  if (x.removed) box.append(rankBadge(t("Already gone"), "ctx"));
  return box;
};
const rankCauses = (x) => {
  if (!x.causes?.length) return null;
  const box = el("div", "rank-causes");
  box.append(el("span", "rank-label", t("Why it failed")));
  for (const c of x.causes) box.append(rankBadge(`${rankWord(c.key)} · ${rankNum(c.count)}`, "warn"));
  return box;
};
const rankDetails = (x, name, tierStill, onRemove) => {
  const box = el("div", "rank-details");
  box.append(rankMetrics(x, tierStill));
  const parts = el("div", "rank-parts");
  for (const p of x.parts || []) parts.append(rankPart(p));
  box.append(parts);
  const causes = rankCauses(x);
  if (causes) box.append(causes);
  if (x.accounts?.length) box.append(el("p", "rank-note", t("Accounts seen: {names}", { names: x.accounts.join(" · ") })));
  const when = x.first && x.last ? t("Used {days} days, {from} – {to}", { days: x.days || 0, from: rankDate(x.first), to: rankDate(x.last) }) : "";
  if (when) box.append(el("p", "rank-note", when));
  if (x.drop) box.append(el("p", "rank-advice", t("{name} has been used for a long time and is still failing. Review its accounts, then remove it if you no longer need it.", { name })));
  if (onRemove && x.removable && !x.removed) {
    const b = el("button", "text danger-fill", t("Remove this provider"));
    b.type = "button";
    b.onclick = () => onRemove(x, b);
    box.append(b);
  }
  return box;
};
const rankModel = (m, tierStill, onRemove) => {
  const row = el("details", "rank-model");
  const head = el("summary", "rank-model-head");
  // the name the user calls it by, the backend's (Group.ModelName, the
  // bigger share's when two providers name it); the id the log keeps on
  // hover when the page says another
  const name = el("span", "rank-model-name", m.name || m.model);
  if (m.name && m.name !== m.model) name.title = m.model;
  head.append(name, el("span", "grade " + m.grade.toLowerCase(), m.grade), el("span", "rank-model-score", t("{n} points", { n: rankNum(m.score) })), el("span", "rank-metric", t("{n} requests", { n: rankNum(m.calls) })));
  row.append(head);
  if (m.tags?.length) row.append(rankTags(m));
  row.append(rankDetails(m, m.name || m.model, tierStill, onRemove));
  return row;
};
const rankCard = (x, tierStill, onRemove) => {
  const card = el("article", "rank-card" + (x.drop ? " rank-drop" : ""));
  const head = el("div", "rank-head");
  head.append(el("span", "rank-place", String(x.rank)), el("span", "rank-name", x.name || x.id), el("span", "grade " + (x.grade || "e").toLowerCase(), x.grade || "E"), el("span", "rank-score", t("{n} points", { n: rankNum(x.score) })));
  card.append(head, rankTags(x), rankDetails(x, x.name || x.id, tierStill, onRemove));
  if (x.models?.length) {
    const models = el("div", "rank-models");
    models.append(el("div", "rank-label", t("Models on it")));
    for (const m of x.models) models.append(rankModel(m, tierStill, onRemove));
    card.append(models);
  }
  return card;
};
Object.assign(window, { RANK_WORDS, rankWord, rankNum, rankPct, rankInt, rankSpeed, rankWait, rankDate, rankPart, rankMetrics, rankBadge, rankTags, rankCauses, rankDetails, rankModel, rankCard });
