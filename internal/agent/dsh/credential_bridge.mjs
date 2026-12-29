import { writeSync } from "node:fs"
import { Socket } from "node:net"
import { createInterface } from "node:readline"

export const name = "teamx-credential-bridge"
export const inject = ["credentials"]

// Dedicated host channel. No tool is registered with the model.
export function apply(ctx) {
  const input = new Socket({ fd: 3, readable: true, writable: false })
  const lines = createInterface({ input })
  input.unref()
  lines.on("line", async line => {
    const ref = "DEEPSEEK_API_KEY"
    let status = "E"
    try {
      const value = JSON.parse(line)
      if (value && !(await ctx.credentials.describe(ref)).configured) {
        await ctx.credentials.set(ref, value)
      }
      status = (await ctx.credentials.describe(ref)).configured ? "1" : "0"
    } catch { /* Do not forward provider errors or values. */ }
    try { writeSync(4, status) } catch { lines.close() }
  })
  ctx.effect(() => () => {
    lines.close()
    input.destroy()
  })
}
