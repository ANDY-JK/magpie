// A plugin whose sign-in step runs a program that reads its stdin, as a
// vendor's CLI does (pi-devin-plus runs `devin auth login`). The host's
// stdin is the null device and magpie's RPC channel is a socket the program
// did not inherit, so it reads nothing (the report's plugin-1). The program
// writes what it saw where the test reads it.
export const StdinProbe = async () => {
  await Bun.$`${process.execPath} read.mjs`.cwd(import.meta.dir).quiet().nothrow()
  return {
    auth: {
      provider: "stdinprobe",
      methods: [{ type: "api", label: "Key" }],
    },
    provider: { id: "stdinprobe" },
  }
}
