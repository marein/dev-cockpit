import { FILE_GONE } from "@dc/assistant-files";
import { endSpot } from "@dc/chat-quote-spot";
import { toggleAsideFold } from "@dc/ctx";
import { moveFocus } from "@dc/dom";
import { ensureOk } from "@dc/http";
import { notifyError } from "@dc/toast";

const WAIT_MS = 300;

let last = null;
const status = document.createElement("div");
status.className = "visually-hidden";
status.setAttribute("role", "status");
document.body.append(status);

// The last tap wins. The link shows the wait (aria-busy) until the aside does. A
// link rendered while its file was missing and the card of a quote check for the
// file first and leave the aside alone if it is missing. A card then jumps to its
// passage.
export async function openChatFile(link) {
  const mine = {};
  last = mine;
  const host = link.closest("dc-assistant, dc-share-chat");
  if (!host) return downloadGone(link);
  const aside = host.querySelector("[data-assistant-aside]");
  if (!aside) {
    notifyError(FILE_GONE);
    return;
  }
  const { chatFileOpen, chatFileGone } = link.dataset;
  const card = link.closest("[data-quote-card], [data-quote-tray-card]");
  if (card) endSpot();
  await customElements.whenDefined("dc-assistant-list");
  const list = aside.querySelector('dc-assistant-list[pane="files"]');
  if (chatFileGone && !(await lookFor(list, chatFileGone))) return;
  if (last !== mine) return;
  const shown = reveal(aside, host, link);
  link.removeAttribute("aria-busy");
  const tab = aside.querySelector("[data-assistant-files-tab]");
  window.bootstrap.Tab.getOrCreateInstance(tab).show();
  // A question asked before the sheet is open would stand outside its focus trap.
  if (list.querySelector("dc-file-view")?.dirty) await shown;
  const opened = await list.openFile(chatFileOpen || chatFileGone);
  await shown;
  if (last !== mine) return;
  // The sheet takes the focus itself once it is open.
  if (!aside.contains(document.activeElement) || document.activeElement === aside) moveFocus(opened ? aside.querySelector("[data-file-back]") : tab);
  const text = card?.querySelector("[data-quote-body], [data-quote-tray-body]").textContent;
  if (opened && text) await list.querySelector("dc-file-view")?.toPassage(text, card.dataset.quoteBefore);
}

// A global trigger has no Files tab, so a file that is back downloads like every
// other file in its answers. Only the status counts, so the request is aborted.
async function downloadGone(link) {
  const request = new AbortController();
  try {
    await ensureOk(await fetch(link.href, { headers: { Accept: "application/json" }, cache: "no-store", signal: request.signal }), FILE_GONE);
  } catch (err) {
    if (err.status !== 404) throw err;
    notifyError(FILE_GONE);
    return;
  } finally {
    request.abort();
  }
  link.removeAttribute("data-chat-file-gone");
  link.download = "";
  link.click();
}

async function lookFor(list, path) {
  const timer = window.setTimeout(() => { status.textContent = `Loading ${path.split("/").pop()}`; }, WAIT_MS);
  try {
    return await list.hasFile(path);
  } finally {
    window.clearTimeout(timer);
    status.textContent = "";
  }
}

function reveal(aside, host, link) {
  if (aside.closest("[data-assistant-aside-home]")) {
    host.querySelector("[data-assistant-watching-button]").click();
    return null;
  }
  const opening = aside.classList.contains("showing");
  if (!opening && aside.checkVisibility({ visibilityProperty: true })) return null;
  if (!opening && getComputedStyle(aside).position !== "fixed") {
    toggleAsideFold();
    return null;
  }
  const shown = new Promise((resolve) => { aside.addEventListener("shown.bs.offcanvas", resolve, { once: true }); });
  if (opening) return shown;
  aside.addEventListener("hidden.bs.offcanvas", () => moveFocus(link), { once: true });
  window.bootstrap.Offcanvas.getOrCreateInstance(aside).show();
  return shown;
}
