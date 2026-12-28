import { onServerEvent } from "@dc/events";
import { ensureOk, getJSON, postForm } from "@dc/http";
import { paneAsk } from "@dc/pane-ask";

const RETRY_MS = 2000;

// trustOf holds whether the reader of this page trusts the project, the assistant
// or the global trigger home describes. One yes counts for every feature that asks
// for it. The owner and every share link answer for themselves. fail gets the
// message of an answer that was not saved.
export function trustOf({ home, fail, signal }) {
  const kind = home.detail.label.toLowerCase();
  const url = `${home.base}/trust`;
  const watchers = new Set();
  let given = null;
  let asked = 0;
  let landed = 0;
  let retry = 0;

  function settle(next) {
    if (next === given) return;
    given = next;
    for (const watcher of watchers) watcher(given);
  }

  // An answer older than one that already landed is asked for again.
  async function pull() {
    const ask = ++asked;
    const data = await getJSON(url, { signal });
    if (ask < landed) return pull();
    landed = ask;
    settle(data.trusted === true);
    return given;
  }

  async function give() {
    try {
      await ensureOk(await postForm(url, {}), "The answer could not be saved.");
    } catch (err) {
      if (!signal.aborted) fail(err.message);
      return false;
    }
    landed = ++asked;
    settle(true);
    return true;
  }

  // A lost answer is asked for again, otherwise a page would run on without trust.
  const follow = () => void pull().catch((err) => {
    clearTimeout(retry);
    if (!signal.aborted && !(err.status < 500)) retry = setTimeout(follow, RETRY_MS);
  });
  signal.addEventListener("abort", () => clearTimeout(retry));
  onServerEvent("trust", (event) => {
    if (home.bare(event.detail) || home.inEvent(event.detail)) follow();
  }, { signal });
  follow();

  return {
    pull,
    ask: async () => given ?? pull(),
    // watcher is called on every change, also when a yes was taken back.
    onChange(watcher, { signal: until }) {
      watchers.add(watcher);
      until.addEventListener("abort", () => watchers.delete(watcher));
    },
    // allows is one sentence that says what the yes allows.
    question: (allows) => paneAsk({
      icon: home.icon,
      name: home.detail.value,
      text: `Trust this ${kind}? ${allows}`,
      action: `Trust ${kind}`,
      actionIcon: "ti-rosette-discount-check",
      async press(button) {
        button.disabled = true;
        if (!await give()) button.disabled = false;
      },
    }),
  };
}
