// Reads the host's stdin the way a vendor's login CLI does. With the null
// device it ends at once and nothing came; with a pipe nobody writes it
// waits, and the test's timeout catches that. What it saw is written for
// the test.
import fs from "node:fs"

const out = { eof: false, rpc: false, len: 0, token: false, addr: false }
out.token = !!process.env.MAGPIE_RPC_TOKEN
out.addr = !!process.env.MAGPIE_RPC_ADDR
const say = () => {
  try {
    fs.writeFileSync(process.env.STDIN_PROBE_FILE, JSON.stringify(out))
  } catch {}
}
const finish = () => {
  out.eof = true
  say()
  process.exit(0)
}
process.stdin.on("data", (d) => {
  out.len += d.length
  if (out.len <= 64 << 10 && /"method"\s*:/.test(d.toString())) out.rpc = true
})
process.stdin.on("end", finish)
process.stdin.on("error", finish)
setTimeout(() => {
  say()
  process.exit(0)
}, 4000)
process.stdin.resume()
