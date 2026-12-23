import { notice } from "@dc/dialog";

// The sender of a message written in Slack, in Telegram or through a shared
// link, in its head (chat_from), with the mark of a transcribed voice message.
// The head cuts the name and leaves the place out where it has no room, so a
// tap or Enter shows both whole in the cockpit's notice.
class MessageFrom extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.addEventListener("click", (event) => {
      event.preventDefault();
      event.stopPropagation();
      this.show();
    }, { signal });
    this.addEventListener("keydown", (event) => {
      if (event.key !== "Enter" && event.key !== " ") return;
      event.preventDefault();
      this.show();
    }, { signal });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  show() {
    const { fromLabel, fromPlace, fromAuthor } = this.dataset;
    const details = [{ label: "Sender", value: fromAuthor }];
    if (fromPlace) details.unshift({ label: "Place", value: fromPlace });
    if ("fromVoice" in this.dataset) details.push({ label: "Sent as", value: "A voice message, transcribed" });
    notice({ title: `From ${fromLabel}`, details });
  }
}

customElements.define("dc-message-from", MessageFrom);
