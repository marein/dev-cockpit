import { appPath, onLink } from "@dc/http";
import * as store from "@dc/store";

export const ASSISTANT_WRITERS = onLink() ? "the assistant, a coder, the owner or another guest" : "the assistant, a coder or a guest";
const OWNERS = {
  assistant: { label: "Assistant", icon: "ti-sparkles", list: "/assistants", writers: ASSISTANT_WRITERS },
  trigger: { label: "Global trigger", icon: "ti-bolt", list: "/triggers", writers: "the global trigger, an assistant or a coder" },
};
const KEYS = ["tabs", "tree", "tree-scroll", "tree-width", "tree-folded", "view", "commit-msg", "commit-list", "revdiff", "revdiff-list"].map((name) => `dc-editor-${name}:`);

// rootOf describes a project or the workspace of an assistant or a global
// trigger. workspace is the kind and the id of the owner with a slash between
// them, empty for a project. key names the root in the device's storage. The key
// of a workspace never equals that of a project, a project name holds no slash. A
// bare signal names no root, so it counts for every root.
export function rootOf(name, workspace = "") {
  const [kind, id] = workspace ? workspace.split("/") : ["project", name];
  const owner = OWNERS[kind];
  return {
    name,
    workspace,
    key: workspace || name,
    base: appPath(`${owner?.list || "/projects"}/${encodeURIComponent(id)}/editor`),
    word: workspace ? "workspace" : "project",
    writers: owner?.writers || "a coder or by git",
    icon: owner?.icon || "ti-folder",
    detail: { as: kind, label: owner?.label || "Project", value: name },
    bare: (detail) => !detail || !["project", ...Object.keys(OWNERS)].some((field) => detail[field]),
    inEvent: (detail) => detail[kind] === id,
  };
}

// editorRoot is the root of the editor in el.
export function editorRoot(el) {
  const { editorName: name, editorWorkspace: workspace } = el.dataset;
  const nameEl = el.querySelector("[data-editor-workspace-name]");
  const links = () => el.querySelectorAll("[data-editor-workspace-link], [data-editor-back]");
  const generated = new Set((el.dataset.editorGenerated || "").toLowerCase().split(" ").filter(Boolean));
  const home = Object.assign(rootOf(name, workspace), {
    rename(next) {
      if (!nameEl || next === home.detail.value) return;
      document.title = document.title.replace(home.detail.value, () => next);
      home.detail.value = next;
      nameEl.textContent = next;
      for (const link of links()) link.title = `Back to ${next}`;
      el.querySelector("[data-editor-back]").ariaLabel = `Back to ${next}`;
    },
    leaveOwner() {
      for (const link of links()) link.href = OWNERS[home.detail.as].list;
    },
    isGenerated: (path) => generated.has(path.toLowerCase()),
    generatedNote: el.dataset.editorGeneratedNote || "",
  });
  return home;
}

// keepEditors removes the stored layouts of deleted owners of one kind,
// "assistant" or "trigger". living holds the ids of those that still exist.
export function keepEditors(kind, living) {
  const ids = new Set(living);
  for (const prefix of KEYS.map((key) => `${key}${kind}/`)) {
    for (const key of store.keys(prefix)) {
      if (!ids.has(key.slice(prefix.length))) store.remove(key);
    }
  }
}

// heldProjects notes what the device keeps of projects and returns the function
// that lists the keys of those missing in entries, the data-project-entries of
// a projects page. They may be removed only when that page was asked for after
// the note. So a project made meanwhile is not in it, and what its editor wrote
// since is not listed. Empty entries, no project or a root that could not be
// read, miss nothing.
export function heldProjects() {
  const held = KEYS.flatMap((prefix) => store.keys(prefix)).filter((key) => !key.includes("/")).map((key) => [key, store.get(key)]);
  return (entries) => {
    if (!entries) return [];
    const names = new Set(entries.split("/"));
    return held.filter(([key, value]) => !names.has(key.slice(key.indexOf(":") + 1)) && store.get(key) === value).map(([key]) => key);
  };
}
