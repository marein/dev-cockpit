package opencode

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// notifyEnv carries the notify inbox directory into every session the
// cockpit starts, through the tmux session environment. The injected plugin
// below reads it and stays inert without it, so the assistant's own opencode
// runs, the pre-create server and sessions somebody starts by hand write
// nothing.
const notifyEnv = "DEV_COCKPIT_NOTIFY_INBOX"

const notifyPluginFile = "dev-cockpit-notify.js"

// notifyPlugin is the opencode counterpart of claude's Stop and Notification
// hooks, read off opencode's event stream (verified on 2.6.4). Each signal is
// one file in the inbox, in the claude hook shape its poller takes, renamed to
// .json once complete. TurnStart is no news, the working mark listens to it.
//
// opencode loads the plugin once per directory it opened and hands every copy
// the events of all of them, so only the copy of the session's own directory
// signals. It loads it again when the configuration changes, in the middle of
// a turn too, so an end counts without its start having been seen.
//
// A subagent works in the background: its parent's turn ends, and its result
// starts the parent again. So a turn is over once neither the session nor a
// subagent below it runs, and stays so for the settle: a subagent's result, or
// a prompt that waited while the turn was interrupted, starts the next run a
// few milliseconds later.
//
// The TUI answers the asks of a session started with --auto itself, right
// after the ask, so an ask is news only after the grace. A reply past it says
// the turn runs again.
const notifyPlugin = `export default {
  id: "dev-cockpit-notify",
  async setup(ctx) {
    const inbox = process.env["` + notifyEnv + `"]
    if (!inbox) return
    const fs = await import("node:fs")
    const path = await import("node:path")
    const settle = 500
    const grace = 2000
    const running = new Map()
    const stops = new Map()
    const asks = new Map()
    let counter = 0
    const drop = (session, name, message) => {
      const mapped = !session.fork && session.metadata && session.metadata.` + metadataKey + `
      const id = typeof mapped === "string" && mapped !== "" ? mapped : session.id
      const payload = JSON.stringify({ session_id: id, hook_event_name: name, message: message })
      const file = path.join(inbox, Date.now() + "-" + process.pid + "-" + counter++)
      try {
        fs.mkdirSync(inbox, { recursive: true })
        fs.writeFileSync(file + ".tmp", payload)
        fs.renameSync(file + ".tmp", file + ".json")
      } catch {}
    }
    const rootOf = async (sessionID) => {
      let session = await ctx.session.get({ sessionID })
      while (session.parentID) session = await ctx.session.get({ sessionID: session.parentID })
      return session
    }
    const stopOnceQuiet = (root) => {
      clearTimeout(stops.get(root.id))
      stops.set(root.id, setTimeout(() => {
        if ([...running.values()].some((other) => other.id === root.id)) return
        stops.delete(root.id)
        drop(root, "Stop", "")
      }, settle))
    }
    const handle = async (type, data) => {
      const sessionID = data.form ? data.form.sessionID : data.sessionID
      const root = running.get(sessionID) || await rootOf(sessionID)
      if (root.location.directory !== ctx.location.directory) return
      const own = root.id === sessionID
      switch (type) {
        case "session.execution.started":
          running.set(sessionID, root)
          if (!own) return
          clearTimeout(stops.get(root.id))
          stops.delete(root.id)
          drop(root, "TurnStart", "")
          return
        case "session.execution.succeeded":
        case "session.execution.failed":
        case "session.execution.interrupted":
          running.delete(sessionID)
          if (own || stops.has(root.id)) stopOnceQuiet(root)
          return
        case "permission.asked":
        case "form.created": {
          if (!own) return
          const askID = data.form ? data.form.id : data.id
          const message = data.form ? "Question asked" : "Permission requested"
          asks.set(askID, setTimeout(() => {
            asks.delete(askID)
            drop(root, "Notification", message)
          }, grace))
          return
        }
        case "permission.replied":
        case "form.replied":
        case "form.cancelled": {
          if (!own) return
          const askID = data.requestID || data.id
          if (asks.has(askID)) {
            clearTimeout(asks.get(askID))
            asks.delete(askID)
          } else if (running.has(sessionID)) {
            drop(root, "TurnStart", "")
          }
        }
      }
    }
    const types = [
      "session.execution.started", "session.execution.succeeded",
      "session.execution.failed", "session.execution.interrupted",
      "permission.asked", "permission.replied",
      "form.created", "form.replied", "form.cancelled",
    ]
    const abort = new AbortController()
    const listen = async () => {
      for await (const event of ctx.event.subscribe({ types, signal: abort.signal })) {
        await handle(event.type, event.data).catch(() => {})
      }
    }
    listen().catch(() => {})
    return () => {
      abort.abort()
      for (const timer of [...stops.values(), ...asks.values()]) clearTimeout(timer)
    }
  },
}
`

// ensureNotifyPlugin writes the notification plugin into the config
// directory's plugin folder. The file is deliberately instance free, every
// path it needs arrives per session through the environment, so every
// cockpit on the machine writes the same bytes and nothing removes it at
// stop: without the environment variable it does nothing at all. The plugin
// written for opencode 1 goes, opencode 2 reports it as failed in every TUI.
func ensureNotifyPlugin() error {
	// TODO(v2.0.0): drop the removal.
	if err := os.Remove(filepath.Join(configDir(), "plugin", notifyPluginFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return ensureGeneratedFile(filepath.Join(configDir(), "plugins", notifyPluginFile), notifyPlugin)
}

// ensureGeneratedFile writes one of the cockpit's generated files. The paths
// carry the cockpit's own name, so whatever holds one is the cockpit's to
// rewrite, and rewriting unconditionally is what keeps the files current
// across releases; only an unchanged file writes nothing.
func ensureGeneratedFile(path, content string) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == content {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
