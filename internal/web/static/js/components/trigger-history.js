import { deleteTrigger, pauseTrigger } from "@dc/trigger-actions";
import { flash, syncAnimations, takeOver } from "@dc/dom";
import { missedServerEvent, onServerEvent } from "@dc/events";
import { heldLine } from "@dc/held-line";
import { getText } from "@dc/http";
import { singleFlight } from "@dc/single-flight";

const EVENTS = ["assistant", "gitprompt"];
// This close to its top the page shows a new answer by itself, unless that
// pushes the last one, which somebody may read, off the screen.
const TOP = 48;

// The page of one global trigger. It follows the server's signals and pulls
// what moved: entries that came stand on top, entries no longer kept go, and
// the ones in between are never touched, so a clip plays on, an unfolded
// answer stays open and the reader's line keeps its place on the screen. An
// address that names an entry lands on it, unfolded.
class TriggerHistory extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.scroller = this.querySelector("[data-trigger-scroll]");
    this.log = this.querySelector("[data-trigger-log]");
    this.jump = this.querySelector("[data-trigger-new-answer]");
    this.line = heldLine(this.scroller, () => this.entries().map((entry) => [entry.dataset.messageId, entry]), { signal });
    this.refresh = singleFlight(() => this.pull());
    for (const type of EVENTS) onServerEvent(type, () => void this.refresh(), { signal });
    if (EVENTS.some(missedServerEvent)) void this.refresh();
    this.scroller.addEventListener("scroll", () => {
      if (this.scroller.scrollTop <= TOP) this.jump.hidden = true;
    }, { signal, passive: true });
    this.jump.addEventListener("click", () => {
      this.jump.hidden = true;
      this.scroller.scrollTo({ top: 0, behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
    }, { signal });
    this.querySelector("[data-trigger-delete]").addEventListener("click", () => void this.delete(), { signal });
    this.querySelector("[data-trigger-head]").addEventListener("click", ({ target }) => {
      const pause = target.closest("[data-trigger-pause]");
      if (pause) void pauseTrigger(this.dataset.globalTrigger, pause.dataset.triggerPause === "pause");
    }, { signal });
    window.addEventListener("hashchange", () => this.land(), { signal });
    window.addEventListener("dc:navigated", () => this.land(), { signal });
    this.land();
    document.dispatchEvent(new CustomEvent("dc:trigger-shown"));
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  entries() {
    return Array.from(this.log.children);
  }

  land() {
    const target = window.location.hash.startsWith("#message-") && document.getElementById(window.location.hash.slice(1));
    if (!target || !this.log.contains(target)) return;
    target.querySelector("[data-assistant-note-rest]")?.classList.add("show");
    target.querySelector("[data-assistant-note-fold]")?.setAttribute("aria-expanded", "true");
    target.scrollIntoView({ block: "start" });
    flash(target, this.ac.signal);
  }

  async delete() {
    this.leaving = true;
    if (await deleteTrigger(this.dataset.globalTrigger, this.querySelector("h1").textContent)) this.leave();
    else {
      this.leaving = false;
      void this.refresh();
    }
  }

  // The page is of no use any more, so what still comes in starts no second way
  // out over the first.
  leave() {
    if (!this.ac) return;
    this.leaving = true;
    Promise.resolve(window.app.navigate(this.getAttribute("list-url"))).catch(() => {});
  }

  async pull() {
    if (this.leaving) return;
    const url = `${this.getAttribute("page-url")}?after=${encodeURIComponent(this.log.dataset.triggerLog.split(" ")[0])}`;
    let html;
    try {
      html = await getText(url, { signal: this.ac?.signal });
    } catch (err) {
      if (err?.status === 404 && !this.leaving) this.leave();
      return;
    }
    const fresh = new DOMParser().parseFromString(html, "text/html");
    await this.line.rested();
    if (!this.ac || !fresh.querySelector("[data-trigger-log]")) return;
    this.apply(fresh);
  }

  apply(fresh) {
    const end = this.scroller.getBoundingClientRect().bottom;
    const [newest] = this.entries();
    const inView = () => newest?.isConnected && newest.getBoundingClientRect().top < end;
    const read = inView();
    const back = this.line.hold();
    let away = this.scroller.scrollTop > TOP;
    this.applyHead(fresh);
    this.applyCard(fresh);
    const asked = this.applyLive(fresh);
    const came = this.applyLog(fresh);
    void window.app.loadElements(this);
    syncAnimations(this);
    if (read && came.length && !inView()) away = true;
    if (away) back();
    if (away && (asked || came.length)) {
      this.jump.querySelector("span").textContent = asked ? "Approval waits" : "New answer";
      this.jump.hidden = false;
    }
    if (!away) came.forEach((entry) => flash(entry, this.ac.signal));
  }

  applyHead(fresh) {
    const heading = this.querySelector("h1");
    const next = fresh.querySelector("h1");
    if (heading.textContent !== next.textContent) {
      document.title = document.title.replace(heading.textContent, () => next.textContent);
      heading.textContent = next.textContent;
      heading.title = next.title;
    }
    if (!fresh.querySelector("[data-trigger-change]")) this.querySelector("[data-trigger-change]")?.remove();
    const pause = this.querySelector("[data-trigger-pause]");
    const now = fresh.querySelector("[data-trigger-pause]");
    if (!pause || pause.dataset.triggerPause === now?.dataset.triggerPause) return;
    const focused = pause === document.activeElement;
    if (now) pause.replaceWith(now);
    else pause.remove();
    if (focused) now?.focus({ preventScroll: true });
  }

  applyCard(fresh) {
    const card = this.querySelector("[data-trigger-card]");
    const next = fresh.querySelector("[data-trigger-card]");
    const markup = next.innerHTML;
    if (markup === this.card) return;
    this.card = markup;
    const toggle = (root) => root.querySelector("[data-bs-toggle=collapse]");
    const open = toggle(card).getAttribute("aria-expanded") === "true";
    const focused = toggle(card) === document.activeElement;
    next.querySelector("[data-trigger-details]").classList.toggle("show", open);
    toggle(next).setAttribute("aria-expanded", String(open));
    takeOver(card, next);
    if (focused) toggle(card).focus({ preventScroll: true });
  }

  // A question that still stands keeps its card, with a box ticked in it.
  // Answers whether a new one came.
  applyLive(fresh) {
    const live = this.querySelector("[data-trigger-live]");
    const standing = new Map(Array.from(live.querySelectorAll("dc-approval"), (card) => [card.getAttribute("question"), card]));
    const next = Array.from(fresh.querySelector("[data-trigger-live]").children, (node) => standing.get(node.getAttribute("question")) || node);
    for (const node of [...live.children]) if (!next.includes(node)) node.remove();
    next.forEach((node, at) => {
      if (live.children[at] !== node) live.insertBefore(node, live.children[at] || null);
    });
    return next.some((node) => node.localName === "dc-approval" && !standing.has(node.getAttribute("question")));
  }

  applyLog(fresh) {
    const next = fresh.querySelector("[data-trigger-log]");
    const kept = new Set(next.dataset.triggerLog.split(" "));
    const have = new Set(this.entries().map((entry) => entry.dataset.messageId));
    for (const entry of this.entries()) if (!kept.has(entry.dataset.messageId)) entry.remove();
    const came = Array.from(next.children).filter((entry) => !have.has(entry.dataset.messageId));
    this.log.prepend(...came);
    this.log.dataset.triggerLog = next.dataset.triggerLog;
    this.querySelector("[data-trigger-none]").hidden = fresh.querySelector("[data-trigger-none]").hidden;
    return came;
  }
}

customElements.define("dc-trigger-history", TriggerHistory);
