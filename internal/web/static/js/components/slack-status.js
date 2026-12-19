import { missedServerEvent, onServerEvent } from "@dc/events";
import { getText } from "@dc/http";
import { takeAttributes, takeOver } from "@dc/dom";

// The steps of the Slack tab, pulled again on every slack event. A step
// whose shape changed is taken over whole, so its fold follows the server.
// One of the same shape keeps its body, with what is typed, picked and
// unfolded there, and takes its live parts alone.
class SlackStatus extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.inFlight = false;
    this.dirty = false;
    onServerEvent("slack", () => this.refresh(), { signal: this.ac.signal });
    if (missedServerEvent("slack")) this.refresh();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  refresh() {
    if (this.inFlight) {
      this.dirty = true;
      return;
    }
    this.inFlight = true;
    const signal = this.ac?.signal;
    getText(this.getAttribute("status-url"), { signal })
      .then((html) => {
        if (!this.ac) return;
        const fresh = new DOMParser().parseFromString(html, "text/html").querySelector("[data-slack-status]");
        if (fresh) this.take(fresh);
      })
      .catch(() => {})
      .finally(() => {
        this.inFlight = false;
        if (this.dirty && this.ac) {
          this.dirty = false;
          this.refresh();
        }
      });
  }

  take(fresh) {
    const card = this.querySelector("[data-slack-status]");
    if (card) takeAttributes(card, fresh);
    for (const next of fresh.querySelectorAll("[data-slack-step]")) {
      const step = this.querySelector(`[data-slack-step="${CSS.escape(next.dataset.slackStep)}"]`);
      if (!step) continue;
      if (step.dataset.slackShape !== next.dataset.slackShape) {
        takeOver(step, next);
        continue;
      }
      for (const part of next.querySelectorAll("[data-slack-live]")) {
        const have = step.querySelector(`[data-slack-live="${CSS.escape(part.dataset.slackLive)}"]`);
        if (have && !have.isEqualNode(part)) takeOver(have, part);
      }
    }
  }
}

customElements.define("dc-slack-status", SlackStatus);
