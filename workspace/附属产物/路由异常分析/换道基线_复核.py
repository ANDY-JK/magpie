# -*- coding: utf-8 -*-
"""换道基线复核（2026-11-18 晚，F-2/F-3/F-4/F-8/F-9 施工前基线）。
只读流式处理 ~/.config/magpie/routing 现存日志（11-16 已被轮转清理，只剩 11-17.gz 与 11-18 活文件），
不写任何文件，结果只打到 stdout。python -I 运行。

口径与 路由异常分析_聚合.py 一致：
- 整链失败（F-2）：该请求 tries 中无任何 status==200。
- 换道救援（F-3）：首跳失败中，其后同请求出现 200 的（换 id / 同 id 分列）。
- 传输层连续失败（F-4）：一跳 fail 为 proxy/offline；统计每请求最长连续段与全败请求。
- ttft（F-8）：成功跳的 ttft 分位；非 200 且 ttft>=60s 的弃用样例数。
"""
import gzip, json, sys, io, os, re
from datetime import datetime, timezone, timedelta

sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding="utf-8", errors="replace")
ROUTING_DIR = r"C:/Users/10215/.config/magpie/routing"
TZ = timezone(timedelta(hours=8))

def existing_files():
    out = []
    for name in sorted(os.listdir(ROUTING_DIR)):
        day = name.split(".jsonl")[0]
        out.append((day, os.path.join(ROUTING_DIR, name), name.endswith(".gz")))
    return out

def pct(sorted_vals, q):
    if not sorted_vals:
        return None
    i = min(len(sorted_vals) - 1, max(0, int(round((len(sorted_vals) - 1) * q))))
    return sorted_vals[i]

def epoch_ms(t):
    if not t:
        return None
    m = re.match(r"^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})\.?(\d+)?([+-]\d{2}:\d{2})?$", t)
    if not m:
        return None
    frac = (m.group(2) or "")[:6].ljust(6, "0")
    off = m.group(3) or "+08:00"
    try:
        dt = datetime.fromisoformat(m.group(1) + "." + frac + off)
    except ValueError:
        return None
    return dt.timestamp() * 1000.0

TRANSPORT = {"proxy", "offline"}

day_stats = {}          # day -> dict(requests, no200, first_fail, rescue_diff, rescue_same, still_fail, tries)
depth_hist_all = {}
rescue_depth_hist = {}
ttft_by_provider = {}   # provider -> [ms...]（成功跳）
ttft_all = []           # 成功跳全量（ms）
ttft_abandon_n = 0      # 非200 且 ttft>=60s
ttft_abandon_samples = []
transport_longest = {}  # 最长连续传输失败段 -> 请求数
transport_allfail = []  # 全为传输失败且 tries>=3 的请求（F-4/F-9 基线），封顶 200 条
transport_allfail_n = 0
transport_burned_tries = 0  # 全传输失败请求烧掉的跳数总数
transport_burned_requests = 0
fail_chain_times = []   # (ems, id) 全断簇
bad_lines = 0
req_total = 0
try_total = 0

for day, path, is_gz in existing_files():
    op = gzip.open if is_gz else open
    st = day_stats.setdefault(day, {"requests": 0, "no200": 0, "first_fail": 0, "rescue_diff": 0,
                                    "rescue_same": 0, "still_fail": 0, "tries": 0})
    nlines = 0
    with op(path, "rt", encoding="utf-8", errors="replace") as f:
        for line in f:
            nlines += 1
            try:
                o = json.loads(line)
            except Exception:
                bad_lines += 1
                continue
            req_total += 1
            st["requests"] += 1
            rid = o.get("id")
            t0 = o.get("time") or ""
            tries = [t for t in (o.get("tries") or []) if isinstance(t, dict)]
            st["tries"] += len(tries)
            try_total += len(tries)
            depth = len(tries)
            depth_hist_all[depth] = depth_hist_all.get(depth, 0) + 1
            has200 = False
            first200_idx = None
            for i, t in enumerate(tries):
                if t.get("status") == 200:
                    has200 = True
                    if first200_idx is None:
                        first200_idx = i
                    p = t.get("id") or "?"
                    tt = t.get("ttft")
                    if tt is not None:
                        ttft_by_provider.setdefault(p, []).append(tt)
                        if len(ttft_all) < 200000:
                            ttft_all.append(tt)
            # F-8 弃用
            for t in tries:
                if t.get("status") != 200 and t.get("ttft") is not None and t["ttft"] >= 60000:
                    ttft_abandon_n += 1
                    if len(ttft_abandon_samples) < 12:
                        ttft_abandon_samples.append({"req": rid, "time": t0, "try_id": t.get("id"),
                                                     "ttft": t.get("ttft"), "ms": t.get("ms"),
                                                     "status": t.get("status"), "fail": t.get("fail"),
                                                     "error": (t.get("error") or "")[:120]})
            # F-4 连续传输失败
            run = best = 0
            all_transport = depth > 0
            for t in tries:
                if (t.get("fail") or "") in TRANSPORT and t.get("status") != 200:
                    run += 1
                    best = max(best, run)
                else:
                    run = 0
                    all_transport = False
            if best:
                transport_longest[best] = transport_longest.get(best, 0) + 1
            if all_transport and depth >= 3:
                transport_allfail_n += 1
                transport_burned_tries += depth
                transport_burned_requests += 1
                if len(transport_allfail) < 200:
                    transport_allfail.append({"id": rid, "time": t0, "model": o.get("model"),
                                              "agent": o.get("agent"), "tries": depth,
                                              "req_status": o.get("status"),
                                              "fails": [t.get("fail") for t in tries],
                                              "last_error": (tries[-1].get("error") or "")[:140]})
            # F-2/F-3
            if not has200:
                st["no200"] += 1
                ems = epoch_ms(t0)
                if ems:
                    fail_chain_times.append((ems, rid))
            if depth and tries[0].get("status") != 200:
                st["first_fail"] += 1
                if has200:
                    ok_ids = [t.get("id") for t in tries if t.get("status") == 200]
                    if ok_ids and ok_ids[0] != tries[0].get("id"):
                        st["rescue_diff"] += 1
                    else:
                        st["rescue_same"] += 1
                    rescue_depth_hist[first200_idx + 1] = rescue_depth_hist.get(first200_idx + 1, 0) + 1
                else:
                    st["still_fail"] += 1
    print("day %s: %d lines" % (day, nlines), flush=True)

# 全断簇（间隔<=10min，n>=3）
fail_chain_times.sort()
clusters = []
for ems, rid in fail_chain_times:
    if clusters and ems - clusters[-1]["end_ms"] <= 600000:
        c = clusters[-1]
        c["end_ms"] = max(c["end_ms"], ems)
        c["n"] += 1
    else:
        clusters.append({"start_ms": ems, "end_ms": ems, "n": 1})
def ms2str(ms):
    return datetime.fromtimestamp(ms / 1000, TZ).strftime("%m-%d %H:%M:%S")
big = [{"start": ms2str(c["start_ms"]), "end": ms2str(c["end_ms"]),
        "span_min": round((c["end_ms"] - c["start_ms"]) / 60000, 1), "n": c["n"]}
       for c in clusters if c["n"] >= 3]
big.sort(key=lambda x: -x["n"])

print("== files ==")
for day, st in sorted(day_stats.items()):
    total, no200 = st["requests"], st["no200"]
    ff = st["first_fail"]
    print("%s: requests=%d tries=%d no200=%d (%.2f%%) first_try_fail=%d rescue_diff=%d rescue_same=%d still_all_fail=%d rescue_rate=%.1f%%"
          % (day, total, st["tries"], no200, 100.0 * no200 / total if total else 0,
             ff, st["rescue_diff"], st["rescue_same"], st["still_fail"],
             100.0 * (st["rescue_diff"] + st["rescue_same"]) / ff if ff else 0))
total_all = sum(s["requests"] for s in day_stats.values())
no200_all = sum(s["no200"] for s in day_stats.values())
ff_all = sum(s["first_fail"] for s in day_stats.values())
print("ALL: requests=%d tries=%d no200=%d (%.2f%%) first_try_fail=%d rescue=%d (%.1f%%) still_all_fail=%d"
      % (total_all, try_total, no200_all, 100.0 * no200_all / total_all if total_all else 0,
         ff_all, sum(s["rescue_diff"] + s["rescue_same"] for s in day_stats.values()),
         100.0 * sum(s["rescue_diff"] + s["rescue_same"] for s in day_stats.values()) / ff_all if ff_all else 0,
         sum(s["still_fail"] for s in day_stats.values())))
print("bad_lines=%d" % bad_lines)
print("rescue_depth_hist(1-based hop of first 200): %s" % dict(sorted(rescue_depth_hist.items())[:14]))
print("depth_hist_all head: %s" % dict(sorted(depth_hist_all.items())[:8]))
print("== F-4 transport ==")
print("longest_consecutive_transport_fail_run -> requests: %s" % dict(sorted(transport_longest.items())))
print("requests_all_tries_transport_and_tries>=3: n=%d burned_tries=%d (avg %.1f/req)"
      % (transport_allfail_n, transport_burned_tries,
         transport_burned_tries / transport_allfail_n if transport_allfail_n else 0))
for s in transport_allfail[:8]:
    print("  sample id=%s t=%s model=%s tries=%d status=%s fails=%s err=%s"
          % (s["id"], s["time"], s["model"], s["tries"], s["req_status"], s["fails"], s["last_error"]))
print("== F-8 ttft (successful tries) ==")
tt = sorted(ttft_all)
if tt:
    print("all: n=%d p50=%.1fs p95=%.1fs p99=%.1fs max=%.1fs"
          % (len(tt), pct(tt, .5) / 1000, pct(tt, .95) / 1000, pct(tt, .99) / 1000, tt[-1] / 1000))
top = sorted(ttft_by_provider.items(), key=lambda kv: -len(kv[1]))[:12]
for p, vals in top:
    v = sorted(vals)
    print("  %-22s n=%5d p50=%7.1fs p95=%7.1fs max=%7.1fs" %
          (p, len(v), pct(v, .5) / 1000, pct(v, .95) / 1000, v[-1] / 1000))
print("ttft_abandon(non-200, ttft>=60s): n=%d" % ttft_abandon_n)
for s in ttft_abandon_samples[:6]:
    print("  sample id=%s t=%s try=%s ttft=%.1fs status=%s fail=%s err=%s"
          % (s["req"], s["time"], s["try_id"], (s["ttft"] or 0) / 1000, s["status"], s["fail"], s["error"]))
print("== F-9 all-down clusters (n>=3, <=10min gap) ==")
for c in big[:12]:
    print("  %s -> %s  %5.1f min  n=%d" % (c["start"], c["end"], c["span_min"], c["n"]))
