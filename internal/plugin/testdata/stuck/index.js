// A plugin whose vendor never lets it through, as one whose sign-in is
// answered 401 and tried again for ever: with $STUCK_LOAD set its plugin
// function never returns, with $STUCK_MODELS set its models hook never
// does, with $STUCK_QUIET_MS it takes that many ms without a line, and
// while the file $STUCK_SYNC_FILE names is there its models hook blocks
// the event loop itself (a vendor CLI read, a big JSON parse); the file
// $STUCK_SYNC_FETCH_FILE does the same in a request's fetch. No timer in
// the host can break either block.
import fs from "node:fs"

const never = () => new Promise(() => {})

export const StuckPlugin = async () => {
  if (process.env.STUCK_LOAD) await never()
  return {
    config: async (cfg) => {
      cfg.provider = cfg.provider ?? {}
      cfg.provider.stuckco = {
        name: "StuckCo",
        npm: "@ai-sdk/openai-compatible",
        api: "https://stuck.invalid/v1",
        models: { "stuck-1": { name: "Stuck One", limit: { context: 1000, output: 100 } } },
      }
    },
    provider: {
      id: "stuckco",
      async models(provider) {
        // $STUCK_QUIET_MS: a hook that takes a while without writing a line
        // (a slow vendor answer), while the host's ticks go on
        if (process.env.STUCK_QUIET_MS) await new Promise((r) => setTimeout(r, Number(process.env.STUCK_QUIET_MS)))
        if (process.env.STUCK_SYNC_FILE && fs.existsSync(process.env.STUCK_SYNC_FILE)) {
          while (true) {} // eslint-disable-line no-empty
        }
        if (process.env.STUCK_MODELS) await never()
        return provider.models
      },
    },
    auth: {
      provider: "stuckco",
      methods: [{ type: "api", label: "API key" }],
      loader: async () => ({
        baseURL: "https://stuck.invalid/v1",
        async fetch() {
          // $STUCK_SYNC_FETCH_FILE: the request's own work blocks the event
          // loop, as a vendor CLI run for a request would
          if (process.env.STUCK_SYNC_FETCH_FILE && fs.existsSync(process.env.STUCK_SYNC_FETCH_FILE)) {
            while (true) {} // eslint-disable-line no-empty
          }
          return new Response("stuck", { status: 200, headers: { "content-type": "text/plain" } })
        },
      }),
    },
  }
}
