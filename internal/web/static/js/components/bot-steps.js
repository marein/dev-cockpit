import { missedServerEvent, onServerEvent } from "@dc/events";
import { getText, PULL } from "@dc/http";
import { takeAttributes, takeOver } from "@dc/dom";

// The steps of a chat bot's tab, Slack's or Telegram's, pulled again on every
// event of its bot. prefix names the data attributes of its markup. A step
// whose shape changed is taken over whole, so its fold follows the server.
// One of the same shape keeps its body, with what is typed, picked and
// unfolded there, and takes its live parts alone.
class BotSteps extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.inFlight = false;
    this.dirty = false;
    this.kind = this.getAttribute("prefix");
    const event = this.getAttribute("event");
    onServerEvent(event, () => this.refresh(), { signal: this.ac.signal });
    if (missedServerEvent(event)) this.refresh();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  refresh() {
    if (!this.ac) return;
    if (this.inFlight) {
      this.dirty = true;
      return;
    }
    this.inFlight = true;
    const signal = this.ac.signal;
    getText(this.getAttribute("status-url"), { signal, headers: PULL })
      .then(async (html) => {
        if (!this.ac || signal.aborted) return;
        // Parse in the live document so loadElements sees undefined custom elements before swap.
        const holder = document.createElement("div");
        holder.innerHTML = html;
        const fresh = holder.querySelector(`[data-${this.kind}-status]`);
        if (!fresh) return;
        await window.app?.loadElements?.(fresh);
        if (!this.ac || signal.aborted) return;
        this.take(fresh);
      })
      .catch(() => {})
      .finally(() => {
        if (signal.aborted) return;
        this.inFlight = false;
        if (this.dirty && this.ac) {
          this.dirty = false;
          this.refresh();
        }
      });
  }

  take(fresh) {
    const p = this.kind;
    const card = this.querySelector(`[data-${p}-status]`);
    if (card) takeAttributes(card, fresh);
    for (const next of fresh.querySelectorAll(`[data-${p}-step]`)) {
      const step = this.querySelector(`[data-${p}-step="${CSS.escape(next.getAttribute(`data-${p}-step`))}"]`);
      if (!step) continue;
      if (step.getAttribute(`data-${p}-shape`) !== next.getAttribute(`data-${p}-shape`)) {
        takeOver(step, next);
        continue;
      }
      for (const part of next.querySelectorAll(`[data-${p}-live]`)) {
        const have = step.querySelector(`[data-${p}-live="${CSS.escape(part.getAttribute(`data-${p}-live`))}"]`);
        if (have && !have.isEqualNode(part)) takeOver(have, part);
      }
    }
  }
}

customElements.define("dc-bot-steps", BotSteps);
