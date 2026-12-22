import { openMenu } from "@dc/contextmenu";

// The dots of a message's head in a narrow thread (chat_head_tools). They
// open the cockpit's row menu where a row of the Assistants list opens it,
// with the head's controls by name, and an item presses the control it names,
// which does the work and keeps its state. Speak keeps the menu open and
// its row follows the speaker: loading, then Stop, then Speak again. A
// press on the dots while their menu stands closes it and opens nothing.
class HeadFold extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.menu = null;
    window.addEventListener("pointerdown", (event) => {
      if (this.contains(event.target)) this.wasOpen = !!this.menu?.isConnected;
    }, { signal, capture: true });
    this.addEventListener("click", (event) => {
      event.preventDefault();
      event.stopPropagation();
      if (this.wasOpen) this.wasOpen = false;
      else this.open();
    }, { signal });
    this.addEventListener("keydown", (event) => {
      if (event.key !== "Enter" && event.key !== " ") return;
      event.preventDefault();
      this.open();
    }, { signal });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  open() {
    const head = this.parentElement;
    const pin = head?.querySelector("[data-assistant-pin]");
    const quote = head?.querySelector("[data-assistant-quote-msg]");
    const speak = head?.querySelector("[data-assistant-speak]");
    const pinned = pin?.getAttribute("aria-pressed") === "true";
    const speakItem = speak ? { label: "Speak", icon: "ti-volume", keep: true, action: () => speak.click() } : null;
    const items = [
      pin && { label: pinned ? "Unpin" : "Pin", icon: pinned ? "ti-pinned-off" : "ti-pin", action: () => pin.click() },
      quote && { label: "Quote", icon: "ti-quote", action: () => quote.click() },
      speakItem,
    ].filter(Boolean);
    const rect = this.getBoundingClientRect();
    this.menu = openMenu({
      x: rect.left,
      y: rect.bottom + 4,
      items,
      signal: this.ac.signal,
    });
    const speakIndex = speakItem ? items.indexOf(speakItem) : -1;
    const row = speakIndex >= 0 ? this.menu?.querySelectorAll(".dropdown-item")[speakIndex] : null;
    if (row) this.follow(speak, row);
  }

  // follow paints the Speak row the way the speaker's own icon stands,
  // which the conversation repaints from the playback, until the menu goes.
  follow(speak, row) {
    const paint = () => {
      if (!row.isConnected) {
        watch.disconnect();
        return;
      }
      const icon = speak.querySelector("i")?.className || "";
      const playing = icon.includes("ti-player-stop");
      row.querySelector("i").className = `ti ${playing ? "ti-player-stop" : "ti-volume"}${icon.includes("dc-icon-spinner") ? " dc-icon-spinner" : ""} me-2`;
      row.querySelector("span").textContent = playing ? "Stop" : "Speak";
    };
    const watch = new MutationObserver(paint);
    watch.observe(speak, { subtree: true, attributes: true, attributeFilter: ["class"] });
    this.ac.signal.addEventListener("abort", () => watch.disconnect(), { once: true });
    paint();
  }
}

customElements.define("dc-head-fold", HeadFold);
