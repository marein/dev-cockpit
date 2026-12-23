import { appPath, onLink } from "@dc/http";
import * as store from "@dc/store";

const ASSISTANT = "assistant/";
export const ASSISTANT_WRITERS = onLink() ? "the assistant, a coder, the owner or another guest" : "the assistant, a coder or a guest";
const KEYS = ["tabs", "tree", "tree-scroll", "tree-width", "tree-folded", "view"].map((name) => `dc-editor-${name}:${ASSISTANT}`);

// editorRoot describes what the editor works in, a project or an assistant's
// workspace. key names it in the device's storage. An assistant's key holds a
// slash, a project name cannot. A bare signal names no root, every editor catches
// up on it.
export function editorRoot(el) {
  const { editorName: name, editorAssistant: assistant = "" } = el.dataset;
  const nameEl = el.querySelector("[data-editor-assistant-name]");
  const generated = new Set((el.dataset.editorGenerated || "").toLowerCase().split(" ").filter(Boolean));
  const home = {
    name,
    assistant,
    key: assistant ? ASSISTANT + assistant : name,
    base: appPath(assistant ? `/assistants/${encodeURIComponent(assistant)}/editor` : `/projects/${encodeURIComponent(name)}/editor`),
    word: assistant ? "workspace" : "project",
    writers: assistant ? ASSISTANT_WRITERS : "a coder or by git",
    detail: assistant ? { as: "assistant", label: "Assistant", value: name } : { as: "project", label: "Project", value: name },
    rename(next) {
      if (!nameEl || next === home.detail.value) return;
      document.title = document.title.replace(home.detail.value, () => next);
      home.detail.value = next;
      nameEl.textContent = next;
      for (const link of el.querySelectorAll("[data-editor-assistant-link], [data-editor-back]")) link.title = `Back to ${next}`;
      el.querySelector("[data-editor-back]").ariaLabel = `Back to ${next}`;
    },
    bare: (detail) => !detail || (!detail.project && !detail.assistant),
    inEvent: (detail) => (assistant ? detail.assistant === assistant : detail.project === name),
    isGenerated: (path) => generated.has(path.toLowerCase()),
    generatedNote: el.dataset.editorGeneratedNote || "",
  };
  return home;
}

// keepEditors removes the stored layouts of deleted assistants. living holds the
// ids of all others.
export function keepEditors(living) {
  const ids = new Set(living);
  for (const prefix of KEYS) {
    for (const key of store.keys(prefix)) {
      if (!ids.has(key.slice(prefix.length))) store.remove(key);
    }
  }
}
