import { MAX_QUOTES } from "@dc/chat-quote-tray";
import { flash } from "@dc/dom";
import { passageBefore } from "@dc/file-passage";
import { LATE_TAP_MS, watchSelection } from "@dc/quote-selection";
import { paintSendFace } from "@dc/send-face";

// Assumed height of the iOS selection menu with its arrow and the handle.
const MENU_PX = 72;
const SAID_MS = 2500;
const SAID = { added: "Quoted", twice: "Already quoted", full: `At most ${MAX_QUOTES} quotes` };

// fileQuotes quotes passages of the rendered Markdown in a dc-file-view. The server
// sets data-file-quote, the card of the quote, if the reader can quote the file. A
// sheet hides the tray, so a bar at the foot of the file counts the quotes, shows
// the outcome of the last one and leads to the message box.
export function fileQuotes(view, signal) {
  const aside = view.closest("[data-assistant-aside]");
  const pop = aside?.querySelector("[data-assistant-quote-pop]");
  if (!pop) return null;
  const pane = view.closest("dc-assistant-list");
  const bar = pane.querySelector("[data-file-quotes]");
  const said = bar.querySelector("[data-file-quotes-said]");
  const button = pane.querySelector("[data-file-quotes-take]");
  const body = view.q("body");
  let leaving = 0;
  let saying = 0;

  // In the editor's sheet the aside is outside the element of its assistant.
  const around = () => aside.closest("dc-assistant, dc-share-chat");
  const host = () => around() || document.querySelector(`dc-assistant[assistant-id="${CSS.escape(aside.dataset.assistantAside)}"]`);
  const covers = () => !around() || getComputedStyle(aside).position === "fixed";

  function paint() {
    const count = host()?.querySelectorAll("[data-quote-tray-card]").length || 0;
    bar.hidden = !count;
    bar.querySelector("[data-file-quotes-count]").textContent = `Answer ${count} quote${count === 1 ? "" : "s"}`;
  }

  function say(words) {
    window.clearTimeout(saying);
    said.textContent = words;
    if (!words) return;
    flash(bar, signal);
    saying = window.setTimeout(() => say(""), SAID_MS);
  }

  // While a sheet covers the message box, the focus stays in the file.
  function quote(entry, focus) {
    const covered = covers();
    const detail = { quote: entry, focus: focus && !covered, covered };
    host()?.dispatchEvent(new CustomEvent("dc-file-quote", { detail }));
    if (covered && detail.outcome) say(SAID[detail.outcome]);
  }

  // iOS drops the selection before the tap arrives, so the button stays under the
  // finger for a moment, invisible.
  function face(on) {
    window.clearTimeout(leaving);
    button.classList.toggle("opacity-0", !on);
    if (on) button.hidden = false;
    else if (signal.aborted) button.hidden = true;
    else leaving = window.setTimeout(() => { button.hidden = true; }, LATE_TAP_MS);
  }

  // If the selection menu can reach the button at the foot, the button moves above
  // the file, out of the menu's reach.
  function dock(range) {
    Object.assign(button.style, { top: "", bottom: "" });
    const foot = button.getBoundingClientRect();
    const { top, bottom } = range.getBoundingClientRect();
    if (top - MENU_PX >= foot.bottom || bottom + MENU_PX <= foot.top) return;
    const above = body.getBoundingClientRect().top - pane.getBoundingClientRect().top - MENU_PX;
    Object.assign(button.style, { top: `${Math.floor(above - foot.height)}px`, bottom: "auto" });
  }

  // iOS opens the keyboard only for a focus set inside the tap, so the message box
  // takes it at once. The closed sheet then returns the focus to its opener, so the
  // message box takes it a second time.
  function answer() {
    const sheet = aside.classList.contains("show") ? window.bootstrap.Offcanvas.getInstance(aside) : null;
    const ask = () => bar.dispatchEvent(new CustomEvent("dc-quotes-answer", { bubbles: true, cancelable: true }));
    say("");
    sheet?.hide();
    ask();
    if (sheet) aside.addEventListener("hidden.bs.offcanvas", ask, { once: true });
  }

  const selection = watchSelection({
    root: body,
    scroller: body,
    pop,
    button,
    boxOf: (element) => element.closest("[data-file-markdown]"),
    metaOf: (range, box) => ({ ...JSON.parse(view.dataset.fileQuote), before: passageBefore(box, range) }),
    redrawn: (shown) => shown.isConnected,
    spare: (width, height) => {
      const head = view.q("head").getBoundingClientRect();
      return head.width ? { left: (head.left + head.right - width) / 2, top: (head.top + head.bottom - height) / 2 } : null;
    },
    dock,
    off: () => view.editing || !view.dataset.fileQuote,
    hears: () => view.checkVisibility({ visibilityProperty: true }),
    onFace: face,
    onQuote: (entry, { focus }) => quote(entry, focus),
    first: true,
    signal,
  });

  paintSendFace(button, { quote: true });
  button.addEventListener("mousedown", (event) => event.preventDefault(), { signal });
  bar.querySelector("[data-file-quotes-answer]").addEventListener("click", answer, { signal });
  document.addEventListener("dc-quotes", paint, { signal });
  signal.addEventListener("abort", () => say(""));
  paint();
  return { read: selection.read, paint };
}
