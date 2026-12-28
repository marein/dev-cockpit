import { el } from "@dc/dom";
import { fileIcon } from "@dc/editor-filetypes";
import { getJSON } from "@dc/http";
import { paneAsk } from "@dc/pane-ask";
import * as store from "@dc/store";

// The page gets an origin of its own, allow-same-origin would give it access to
// the cockpit. The server sends the same list with the page, see
// internal/web/htmlpreview.go.
const SANDBOX = "allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox";
// A browser that knows this policy stops a page from taking the focus by itself.
const POLICY = "focus-without-user-activation 'none'";
const RETRY_MS = 2000;
const SHOWN_MS = 4000;
const ANSWER_MS = 1500;
const MAX_PLACE = 4000;
const MAX_HREF = 4000;

const RUNNING = "dc-html-preview-running:";

// htmlPreview runs an HTML file as a page in pane. A changed text runs in a
// second frame below the one in front. The front one goes once the new page
// stands at the same scroll position. Nothing of a page runs or loads before the
// reader trusts the project, the assistant or the global trigger (@dc/trust). base
// is the address of the editor that holds the file. link gets the href of a
// relative link. close is called for the preview's shortcut inside the page, moved
// when the page was scrolled, fail with the message of a refused request.
export function htmlPreview(pane, { base, trust, link, close, moved, fail, signal }) {
  let doc = null;
  let front = null;
  let next = null;
  let shownTimer = 0;
  let retryTimer = 0;
  let refused = false;
  // What the page waits for: "windows", "run", "trust" or "" for nothing.
  let asks = "";
  let answerTimer = 0;
  let silent = [];

  // A restart of the cockpit ends the address, so every run asks for it. The
  // answer is "" without the trust and null while that is unknown: a proxy whose
  // cockpit is down or an expired session says nothing about the trust.
  async function filesAddress() {
    try {
      if (!await trust.ask()) return "";
      const { address } = await getJSON(`${base}/html-preview`, { signal });
      refused = false;
      return address;
    } catch (err) {
      if (err.status === 403) return await trust.pull().catch(() => true) ? null : "";
      if (err.status < 500 && !refused && !signal.aborted) {
        refused = true;
        fail(err.message);
      }
      return null;
    }
  }

  // A page in an endless loop can freeze the cockpit's own tab, and a reload
  // brings the preview back. A mark stands while a visible page runs. It stays
  // only when the tab died with the page. All windows see the marks, so each run
  // has its own, and a window that finds one asks for an answer: only a window
  // whose page did not freeze it can give one.
  const own = RUNNING + Math.random().toString(36).slice(2);
  const windows = new BroadcastChannel("dc-html-preview");
  const mark = () => store.set(own, doc.key);
  const unmark = () => store.remove(own);

  function askWindows(marks) {
    asks = "windows";
    silent = marks;
    windows.postMessage({ asked: marks });
    answerTimer = setTimeout(() => {
      heard();
      if (asks === "windows") askFirst();
    }, ANSWER_MS);
  }

  function heard(name) {
    if (asks !== "windows") return;
    silent = silent.filter((one) => one !== name && store.get(one));
    if (silent.length) return;
    clearTimeout(answerTimer);
    asks = "";
    void start();
  }

  function clearFrames() {
    clearTimeout(shownTimer);
    clearTimeout(retryTimer);
    unmark();
    front?.remove();
    next?.remove();
    front = next = null;
  }

  function clear() {
    clearFrames();
    clearTimeout(answerTimer);
    doc = null;
    asks = "";
  }

  function bringForward() {
    clearTimeout(shownTimer);
    if (!next) return;
    front.remove();
    front = next;
    next = null;
  }

  function run(address) {
    const frame = el("iframe", {
      class: "dc-html-page",
      title: `Preview of ${doc.path}`,
      sandbox: SANDBOX,
      allow: POLICY,
      // The address of a guest's editor holds the token of the link.
      referrerPolicy: "no-referrer",
      src: address + doc.path.split("/").map(encodeURIComponent).join("/"),
    });
    next?.remove();
    if (!front) {
      pane.replaceChildren(frame);
      front = frame;
      mark();
      return;
    }
    next = frame;
    front.before(frame);
    clearTimeout(shownTimer);
    shownTimer = setTimeout(bringForward, SHOWN_MS);
  }

  async function start() {
    const { key } = doc;
    clearTimeout(retryTimer);
    const address = await filesAddress();
    if (doc?.key !== key || asks || signal.aborted) return;
    if (address) return void run(address);
    if (address !== null) return void askTrust();
    clearTimeout(retryTimer);
    retryTimer = setTimeout(() => void start(), RETRY_MS);
  }

  function askFirst() {
    asks = "run";
    const name = doc.path.split("/").pop();
    pane.replaceChildren(paneAsk({
      icon: fileIcon(name),
      name,
      text: "The page did not respond last time.",
      action: "Run page",
      actionIcon: "ti-player-play",
      press() {
        silent.forEach(store.remove);
        asks = "";
        void start();
      },
    }));
  }

  function askTrust() {
    asks = "trust";
    clearFrames();
    pane.replaceChildren(trust.question("Its HTML files then run their scripts."));
  }

  trust.onChange((given) => {
    if (!given && doc && !asks) askTrust();
    if (!given || asks !== "trust") return;
    asks = "";
    void start();
  }, { signal });

  // show runs text as the page of the file at path. key names the file on this
  // device. place is an object the caller keeps with the file, it holds where the
  // page is scrolled.
  function show({ key, path, text, hash, place }) {
    const other = doc?.key !== key;
    if (!other && doc.text === text && !hash) return;
    const waits = !other && !front;
    if (other) clear();
    doc = { key, path, text, hash, place };
    if (waits) return;
    const marks = other ? store.keys(RUNNING).filter((name) => store.get(name) === key) : [];
    if (marks.length) askWindows(marks);
    else void start();
  }

  // A page without a size on the screen cannot scroll. So it starts only once it
  // has one, and onMessage ignores its place while it has none.
  function write(frame) {
    if (!frame.clientHeight) {
      const shown = new ResizeObserver(() => {
        if (!frame.clientHeight) return;
        shown.disconnect();
        write(frame);
      });
      shown.observe(frame);
      return;
    }
    if (!doc || ![front, next].includes(frame)) return;
    frame.contentWindow.postMessage({ type: "dc-page-write", html: doc.text, place: doc.place.at || "[]", hash: doc.hash || "" }, "*");
    doc.hash = "";
  }

  function onMessage(e) {
    const frame = [front, next].find((one) => one && one.contentWindow === e.source);
    if (!frame || !doc) return;
    const { type, place, href } = e.data || {};
    if (type === "dc-page-ready") {
      write(frame);
    } else if (type === "dc-page-shown" && frame === next) {
      bringForward();
    } else if (frame !== front) {
      return;
    } else if (type === "dc-page-place" && typeof place === "string" && place.length <= MAX_PLACE) {
      if (!frame.clientHeight) return;
      doc.place.at = place;
      moved?.();
    } else if (type === "dc-page-link" && typeof href === "string" && href.length <= MAX_HREF && navigator.userActivation?.isActive !== false) {
      link(href);
    } else if (type === "dc-page-close") {
      close();
    }
  }

  window.addEventListener("message", onMessage, { signal });
  windows.addEventListener("message", ({ data }) => {
    if (data.asked?.includes(own)) windows.postMessage({ runs: own });
    else if (data.runs) heard(data.runs);
  }, { signal });
  // A window that closed or was hidden since took its mark away.
  window.addEventListener("storage", () => heard(), { signal });
  // A press inside a frame reaches no listener of the cockpit, so it is repeated
  // on the pane for the cockpit's menus and editor groups.
  window.addEventListener("blur", () => {
    if (!front || document.activeElement !== front) return;
    pane.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
    pane.click();
  }, { signal });
  window.addEventListener("pagehide", unmark, { signal });
  document.addEventListener("visibilitychange", () => {
    if (!front) return;
    if (document.hidden) unmark();
    else mark();
  }, { signal });
  signal.addEventListener("abort", () => {
    clear();
    windows.close();
  });

  return { show, clear, path: () => doc?.path || "" };
}
