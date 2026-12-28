import { el } from "@dc/dom";

// paneAsk makes the question or the note that stands in a pane in place of its
// content, with one button. It looks like a stopped coder's tab
// (editor_terminals.gohtml). press gets the button.
export function paneAsk({ icon, name, text, action, actionIcon, press }) {
  const button = el("button", { type: "button", class: "btn btn-primary" },
    el("i", { class: `ti ${actionIcon} me-1`, "aria-hidden": "true" }), action);
  button.addEventListener("click", () => press(button));
  return el("div", { class: "d-flex h-100 overflow-auto" },
    el("div", { class: "d-flex flex-column align-items-center gap-2 m-auto p-4 mw-100 text-center" },
      el("span", { class: "dc-term-icon", "aria-hidden": "true" }, el("i", { class: `ti ${icon}` })),
      el("div", { class: "fw-medium text-break mw-100" }, name),
      el("div", { class: "text-secondary small" }, text),
      button));
}
