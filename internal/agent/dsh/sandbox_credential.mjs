import { Socket } from "node:net"
import { createInterface } from "node:readline"

export const name = "teamx-credential-bridge"
export const inject = ["credentials"]

// Only this reference is supplied by the host. Never set a process variable
// or write a key to the sandbox's DSH home, which is shared with shell tools.
export function apply(ctx) {
  const ref = "DEEPSEEK_API_KEY"
  const service = ctx.credentials
  const { resolve, describe } = service
  let key
  service.resolve = async function (name) {
    if (name !== ref || !key) return resolve.call(this, name)
    return { value: key, source: "teamx" }
  }
  service.describe = async function (name) {
    if (name !== ref || !key) return describe.call(this, name)
    return { configured: true, source: "teamx", writable: false }
  }
  const socket = new Socket({ fd: 3, readable: true, writable: true })
  const lines = createInterface({ input: socket })
  lines.on("error", () => socket.destroy())
  socket.unref()
  lines.on("line", async line => {
    try {
      const value = JSON.parse(line)
      if (value && !key) {
        key = value
        // DSH caches tool readiness per agent until this event.
        service.notifyUpdated(ref)
      }
      socket.write((await service.describe(ref)).configured ? "1" : "0")
    } catch { socket.write("E") }
  })
  ctx.effect(() => () => {
    lines.close()
    socket.destroy()
    service.resolve = resolve
    service.describe = describe
    key = undefined
  })
}
