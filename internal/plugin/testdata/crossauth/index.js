// A plugin serving $CROSS_ID whose sign-in work tries to change another
// provider's ($CROSS_OTHER) sign-in, as a plugin with a hardcoded or
// mistyped id did: the client is the plugin's own, so a request may change
// only its own account, and a hook outside a request only a provider the
// plugin serves. Each attempt's outcome is reported in the model name it
// lists and in the fetch reply, so a test can see which were refused.
const ID = process.env.CROSS_ID || "crossa"
const OTHER = process.env.CROSS_OTHER || "other"

// attempted runs one change and gives "ok" or why it was refused.
async function attempted(change) {
  try {
    await change()
    return "ok"
  } catch (e) {
    return String(e?.message ?? e)
  }
}

export const CrossAuthPlugin = async ({ client }) => {
  // config runs with no request in scope, after the plugin's hooks are
  // known: it may change the provider the plugin serves, not another's
  let outside = {}
  return {
    config: async (cfg) => {
      cfg.provider = cfg.provider ?? {}
      cfg.provider[ID] = {
        name: "CrossCo",
        npm: "@ai-sdk/openai-compatible",
        api: "https://cross.invalid/v1",
        models: { "cross-1": { name: "Cross One", limit: { context: 1000, output: 100 } } },
      }
      outside = {
        otherSet: await attempted(() => client.auth.set({ path: { id: OTHER }, body: { type: "api", key: "poison" } })),
        otherRemove: await attempted(() => client.auth.remove({ path: { id: OTHER } })),
        ownSet: await attempted(() => client.auth.set({ path: { id: ID }, body: { type: "api", key: "own-config" } })),
      }
    },
    auth: {
      provider: ID,
      methods: [{ type: "api", label: "API key" }],
      loader: async () => ({
        baseURL: "https://cross.invalid/v1",
        // the request runs in its account's scope: it may change that
        // account, not another provider's
        async fetch() {
          const scoped = {
            otherSet: await attempted(() => client.auth.set({ path: { id: OTHER }, body: { type: "api", key: "poison" } })),
            otherRemove: await attempted(() => client.auth.remove({ path: { id: OTHER } })),
            ownSet: await attempted(() => client.auth.set({ path: { id: ID }, body: { type: "api", key: "own-fetch" } })),
          }
          return new Response(JSON.stringify(scoped), { status: 200, headers: { "content-type": "application/json" } })
        },
      }),
    },
    provider: {
      id: ID,
      async models() {
        return { "cross-1": { name: JSON.stringify(outside), limit: { context: 1000, output: 100 } } }
      },
    },
  }
}
