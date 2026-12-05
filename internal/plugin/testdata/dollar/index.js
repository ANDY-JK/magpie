// A plugin that signs in with its vendor's CLI, as the plugins for services
// with a login command do: it runs commands through the $ magpie hands it.
// One prints a JSON line, which must not reach the host's stdout (magpie
// reads one JSON message a line there), one asks the folder it ran in, one
// the environment it got and one the folder the plugin chose. The sign-in's
// URL carries them all back, so a test can read what the commands saw.
const LINE = JSON.stringify({ dollar: "subprocess-stdout" })

export const DollarPlugin = async ({ $ }) => {
  let said = ""
  let cwd = ""
  let env = ""
  let own = ""
  try {
    // awaited as a plugin's CLI step does, not finished with .text(): the
    // output is both printed and captured
    const r = await $`echo ${LINE}`
    said = r.stdout.toString().trim()
  } catch (e) {
    said = "failed: " + (e?.message ?? e)
  }
  try {
    const r = await $`pwd`
    cwd = r.stdout.toString().trim()
  } catch (e) {
    cwd = "failed: " + (e?.message ?? e)
  }
  try {
    const r = await $`echo $DOLLAR_TEST_ENV`
    env = r.stdout.toString().trim()
  } catch (e) {
    env = "failed: " + (e?.message ?? e)
  }
  try {
    // a folder the plugin chose itself is kept, as for Bun.spawn
    const r = await $`pwd`.cwd(process.env.DOLLAR_OWN_CWD)
    own = r.stdout.toString().trim()
  } catch (e) {
    own = "failed: " + (e?.message ?? e)
  }
  let esc = ""
  let bra = ""
  try {
    // the shell's own helpers are properties of the $ magpie hands over:
    // a wrapper that answers them with another function throws a Proxy
    // TypeError, and a plugin calling them fails
    esc = String($.escape("a b"))
  } catch (e) {
    esc = "failed: " + (e?.message ?? e)
  }
  try {
    bra = JSON.stringify($.braces("a b"))
  } catch (e) {
    bra = "failed: " + (e?.message ?? e)
  }
  const q = new URLSearchParams({ said, cwd, env, own, esc, bra })
  return {
    auth: {
      provider: "dollarco",
      methods: [
        {
          type: "oauth",
          label: "CLI",
          authorize: async () => ({
            url: `https://dollar.invalid/?${q}`,
            instructions: "",
            method: "code",
            callback: async () => ({ type: "failed" }),
          }),
        },
      ],
    },
  }
}
