// The terminals of the editor's project, read from its fragment. A coder's id
// changes when the coder starts or switches a session. Its launch stays the
// same until the terminal ends, so a tab holds the launch and takes over the id.
const byAttribute = (doc, selector, attr) =>
  new Map([...doc.querySelectorAll(selector)].map((el) => [el.getAttribute(attr), el]));

export const launchOf = (session) => session?.getAttribute("data-term-launch") || "";

const heldBy = (session) => (session.getAttribute("data-term-held") || "").split(" ");

export function readTerms(doc) {
  return {
    known: true,
    sessions: byAttribute(doc, "[data-editor-term-sessions] [data-term-session]", "data-term-session"),
    views: byAttribute(doc, "[data-editor-term-views] [data-terminal-view]", "data-terminal-view"),
    stopped: byAttribute(doc, "[data-editor-term-stopped] [data-term-stopped]", "data-term-stopped"),
  };
}

export const noTerms = () => ({ known: false, sessions: new Map(), views: new Map(), stopped: new Map() });

// termOf answers the id a tab's terminal is listed under now, empty once it is
// gone. The launch goes before the tab's own id.
export function termOf(terms, { id, launch = "" }) {
  if (launch) {
    for (const [at, session] of terms.sessions) {
      if (launchOf(session) === launch || heldBy(session).includes(launch)) return at;
    }
  }
  return terms.sessions.has(id) || terms.stopped.has(id) ? id : "";
}

// linkedTerm is termOf for an id without a launch, from a link or an older saved
// state. An id a running coder had before leads to that coder, like the address
// of its page.
export function linkedTerm(terms, id) {
  if (terms.sessions.has(id)) return id;
  for (const [at, session] of terms.sessions) {
    if (heldBy(session).includes(id)) return at;
  }
  return terms.stopped.has(id) ? id : "";
}

// placeTerms gives each tab the id of its terminal. Two tabs can claim one
// terminal, when a coder resumes a session whose stopped tab is open. The
// coder's own tab then keeps it and the other one gets none.
export function placeTerms(terms, tabs) {
  const placed = new Map(tabs.map((tab) => [tab, termOf(terms, tab)]));
  const own = (tab) => (launchOf(terms.sessions.get(placed.get(tab))) === tab.launch ? 1 : 0);
  const taken = new Set();
  for (const tab of [...tabs].sort((a, b) => own(b) - own(a))) {
    if (taken.has(placed.get(tab))) placed.set(tab, "");
    else taken.add(placed.get(tab));
  }
  return placed;
}

// syncKeyed brings container to the elements of fresh and keeps those it has.
export function syncKeyed(container, fresh, attr) {
  const wanted = byAttribute(fresh, `[${attr}]`, attr);
  for (const el of [...container.querySelectorAll(`[${attr}]`)]) {
    if (!wanted.delete(el.getAttribute(attr))) el.remove();
  }
  for (const el of wanted.values()) container.appendChild(el);
}

export async function mountTerm(stage, { id: session, launch: id }, touch) {
  const attach = document.createElement("terminal-attach");
  attach.className = "attach-terminal editor-term-island min-w-0 w-100 position-relative";
  attach.setAttribute("terminal-id", id);
  attach.setAttribute("embedded", "");
  attach.setAttribute("stream-url", stage.getAttribute("data-stream-url") || "");
  if (stage.getAttribute("data-resize-url")) attach.setAttribute("resize-url", stage.getAttribute("data-resize-url"));
  if (!stage.getAttribute("data-input-url")) attach.setAttribute("read-only", "");
  if (stage.hasAttribute("data-scroll-history")) attach.setAttribute("scroll-history", "");
  if (touch) {
    const zone = document.createElement("terminal-scroll-zone");
    zone.setAttribute("active", "");
    zone.setAttribute("aria-hidden", "false");
    attach.appendChild(zone);
  }
  const input = document.createElement("terminal-input");
  input.setAttribute("terminal-id", id);
  input.setAttribute("session-id", session);
  input.setAttribute("input-url", stage.getAttribute("data-input-url") || "");
  if (stage.hasAttribute("data-scroll-history")) input.setAttribute("scroll-history", "");
  stage.prepend(...(stage.getAttribute("data-input-url") ? [attach, input] : [attach]));
  await window.app?.loadElements?.(stage);
  const upload = stage.closest("[data-terminal-view]")?.querySelector("[data-terminal-footer] coder-file-upload");
  if (upload) {
    const parent = upload.parentElement;
    const next = upload.nextSibling;
    upload.remove();
    parent.insertBefore(upload, next);
  }
}
