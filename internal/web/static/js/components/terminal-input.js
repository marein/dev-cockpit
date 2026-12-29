import { createRepeater } from "@dc/repeater";
import { notifyError } from "@dc/toast";
import { postJSON, ensureOk } from "@dc/http";

function initTerminalInput(host) {
  const inputUrl = host.getAttribute("input-url");
  const scrollHistory = host.hasAttribute("scroll-history");
  const terminalId = host.getAttribute("terminal-id") || "";

  const ac = new AbortController();
  const signal = ac.signal;
  const repeaters = [];
  const listen = (target, type, handler, opts) => {
    if (target) target.addEventListener(type, handler, { ...opts, signal });
  };

  const isActive = () => {
    if (document.querySelectorAll("terminal-input").length < 2) {
      return true;
    }
    const active = document.querySelector("terminal-attach[active]");
    return Boolean(active && (active.getAttribute("terminal-id") || "") === terminalId);
  };
  const accepts = (event) => {
    const island = event.target instanceof Element ? event.target.closest("terminal-attach") : null;
    if (island) {
      return !terminalId || (island.getAttribute("terminal-id") || "") === terminalId;
    }
    return isActive();
  };

  const SCROLL_CONTROLS = {
    "page-up": "scroll-up",
    "page-down": "scroll-down",
    "page-top": "scroll-top",
    "page-bottom": "scroll-bottom",
  };
  const mapControl = (control) =>
    scrollHistory && SCROLL_CONTROLS[control] ? SCROLL_CONTROLS[control] : control;

  // The cursor input is created by terminal-attach after its async setup, so
  // resolving nodes here would race it (typing then dies silently). Delegated
  // document listeners match on the ids instead, binding to whichever input
  // exists at the moment the user types.
  const INPUT_IDS = new Set(["terminal-prompt", "terminal-cursor-input"]);
  const forTerminalInputs = (handler) => (event) => {
    if (event.target instanceof Element && INPUT_IDS.has(event.target.id) && accepts(event)) {
      handler(event);
    }
  };
  const controlButtons = document.querySelectorAll("[data-terminal-control]");
  // A page with several terminals gives each its own footer, a toggle of
  // another terminal's footer must never arm this one.
  const footer = document.querySelector(`[data-terminal-footer="${CSS.escape(terminalId)}"]`);
  const toggles = {
    ctrl: (footer || document).querySelector("[data-shell-ctrl]"),
    alt: (footer || document).querySelector("[data-shell-alt]"),
  };

  const armed = { ctrl: false, alt: false };
  const arm = (modifier, on) => {
    armed[modifier] = on;
    toggles[modifier]?.classList.toggle("active", on);
    toggles[modifier]?.setAttribute("aria-pressed", on ? "true" : "false");
  };
  const disarm = () => {
    arm("ctrl", false);
    arm("alt", false);
  };
  // A terminal moved in the page starts over, its toggles must not stay lit.
  disarm();
  for (const [modifier, toggle] of Object.entries(toggles)) {
    listen(toggle, "click", () => {
      if (!isActive()) {
        return;
      }
      arm(modifier, !armed[modifier]);
      // Arming means a letter comes next: focus the cursor input right here in
      // the tap handler so the on-screen keyboard opens (iOS requires the focus
      // inside the user gesture).
      if (armed[modifier]) {
        (document.querySelector(`terminal-attach[terminal-id="${CSS.escape(terminalId)}"] #terminal-cursor-input`) || document.getElementById("terminal-cursor-input"))?.focus();
      }
    });
  }

  const keyMap = {
    ArrowUp: "arrow-up",
    ArrowDown: "arrow-down",
    ArrowLeft: "arrow-left",
    ArrowRight: "arrow-right",
    Escape: "escape",
    Backspace: "backspace",
    Tab: "tab",
    Enter: "enter",
    PageUp: "page-up",
    PageDown: "page-down",
    Home: "page-top",
    End: "page-bottom",
  };
  const REPEAT_INITIAL_DELAY = 400;
  const REPEAT_INTERVAL = 60;

  // Input batching: the first payload from idle goes out immediately; anything
  // arriving while a request is in flight is buffered and flushed together in
  // the next request. Adjacent text payloads coalesce into one string; control,
  // paste and prompt payloads stay as discrete ordered items — the server is
  // the single place that maps them to tmux keys.
  let pendingInputs = [];
  let inputInFlight = false;

  const controlKeyName = (event) => {
    if (keyMap[event.key]) {
      return keyMap[event.key];
    }
    if (event.key === " ") {
      return "space";
    }
    if (event.key.length === 1) {
      return event.key.toLowerCase();
    }
    return "";
  };

  // Each successful POST reports its round trip; the swipe fling in
  // terminal-scroll-zone.js caps its velocity from this measurement.
  const performTerminalInput = async (items) => {
    const started = performance.now();
    const session = host.getAttribute("session-id") || undefined;
    await ensureOk(await postJSON(inputUrl, { items, session }), "Could not send input to the terminal.");
    document.dispatchEvent(new CustomEvent("terminal-input-latency", {
      detail: { ms: performance.now() - started },
    }));
  };

  const pumpTerminalInputs = async () => {
    if (inputInFlight) {
      return;
    }
    inputInFlight = true;
    try {
      while (pendingInputs.length > 0) {
        const items = pendingInputs;
        pendingInputs = [];
        try {
          await performTerminalInput(items);
        } catch (requestError) {
          // Surface a clean message (e.g. "Your session has expired…") through
          // the shared toast channel; dedup collapses a burst of keystrokes.
          notifyError(requestError.message);
        }
      }
    } finally {
      inputInFlight = false;
    }
  };

  const sendTerminalInput = (payload) => {
    const last = pendingInputs[pendingInputs.length - 1];
    if (payload.text && last && last.text) {
      last.text += payload.text;
    } else if (payload.raw && last && last.raw) {
      last.raw += payload.raw;
    } else {
      pendingInputs.push(payload);
    }
    void pumpTerminalInputs();
  };

  // The armed toggles take the first character typed and disarm. Ctrl reaches
  // letters and digits, the server maps them. Alt goes as the escape byte
  // before the character, the way a terminal sends it, so every character
  // keeps its case.
  const sendTyped = (text) => {
    if (!armed.ctrl && !armed.alt) {
      sendTerminalInput({ text });
      return;
    }
    const [first, ...rest] = Array.from(text);
    const lower = first.toLowerCase();
    const ctrl = armed.ctrl && /^[a-z0-9]$/.test(lower);
    const alt = armed.alt;
    disarm();
    if (ctrl) {
      sendTerminalInput({ control: `ctrl-${alt ? "alt-" : ""}${lower}` });
    } else if (alt) {
      sendTerminalInput({ raw: `\x1b${first}` });
    } else {
      sendTerminalInput({ text: first });
    }
    if (rest.length > 0) {
      sendTerminalInput({ text: rest.join("") });
    }
  };

  // A named key takes the armed toggles the same way. tmux 3.4 has no Ctrl
  // form of Enter, Backspace, Tab, Shift+Tab or Esc, it sends nothing, the
  // plain key or, with Alt, the key's name as text, so Ctrl goes only with
  // the arrows. Paging and scrolling are no keys and leave the toggles alone.
  const ARROWS = ["arrow-up", "arrow-down", "arrow-left", "arrow-right"];
  const CTRL_KEYS = new Set(ARROWS);
  const ARMED_KEYS = new Set([...ARROWS, "enter", "backspace", "tab", "shift-tab", "escape", "ctrl-c"]);
  const withArmed = (control, altHeld = false) => {
    const taken = ARMED_KEYS.has(control) && (armed.ctrl || armed.alt);
    const ctrl = taken && armed.ctrl && CTRL_KEYS.has(control);
    const alt = altHeld || (taken && armed.alt);
    if (taken) {
      disarm();
    }
    return `${ctrl ? "ctrl-" : ""}${alt ? "alt-" : ""}${control}`;
  };

  // A coder's files dialog takes a long paste as a file by cancelling the
  // offer.
  const pasteText = (text) => {
    disarm();
    const terminal = document.querySelector(`terminal-attach[terminal-id="${CSS.escape(terminalId)}"]`);
    const offer = new CustomEvent("terminal-paste", { cancelable: true, detail: { text } });
    if (terminal && !terminal.dispatchEvent(offer)) {
      return;
    }
    void sendTerminalInput({ paste: text });
  };

  const bindInputs = () => {
    listen(document, "keydown", forTerminalInputs((event) => {
      if (event.key === "Tab" && event.shiftKey && !event.ctrlKey && !event.metaKey && !event.altKey) {
        event.preventDefault();
        void sendTerminalInput({ control: "shift-tab" });
        return;
      }
      if (event.key === "Enter" && event.shiftKey && !event.ctrlKey && !event.metaKey && !event.altKey) {
        event.preventDefault();
        void sendTerminalInput({ control: "shift-enter" });
        return;
      }
      if (event.ctrlKey || event.metaKey) {
        if (event.key.toLowerCase() === "v") {
          return;
        }
        if (event.metaKey && event.key.toLowerCase() === "c") {
          return;
        }
        const key = controlKeyName(event);
        if (!key) {
          return;
        }
        const modifiers = [];
        if (event.ctrlKey) {
          modifiers.push("ctrl");
        }
        if (event.altKey) {
          modifiers.push("alt");
        }
        if (event.metaKey) {
          modifiers.push("meta");
        }
        event.preventDefault();
        void sendTerminalInput({ control: `${modifiers.join("-")}-${key}` });
        return;
      }
      const control = keyMap[event.key];
      if (control) {
        event.preventDefault();
        const mapped = mapControl(control);
        void sendTerminalInput({ control: mapped === control ? withArmed(control, event.altKey) : mapped });
      }
    }));

    listen(document, "beforeinput", forTerminalInputs((event) => {
      if (event.isComposing) {
        return;
      }
      if (event.inputType !== "insertText" || !event.data) {
        return;
      }
      event.preventDefault();
      sendTyped(event.data);
    }));

    listen(document, "compositionend", forTerminalInputs((event) => {
      event.target.value = "";
      if (event.data) {
        sendTyped(event.data);
      }
    }));

    // The cursor input stands inside xterm's element, whose own paste
    // listener would stop the event before it bubbles up here. Files go on to
    // the coder's files dialog.
    listen(document, "paste", forTerminalInputs((event) => {
      if (event.clipboardData?.files?.length) {
        return;
      }
      const pastedText = event.clipboardData?.getData("text") ?? "";
      if (!pastedText) {
        return;
      }
      event.preventDefault();
      event.stopPropagation();
      pasteText(pastedText);
    }), { capture: true });
  };
  bindInputs();

  for (const button of controlButtons) {
    const control = button.dataset.terminalControl;
    if (!control) {
      continue;
    }
    let suppressClick = false;
    const fire = () => {
      if (!isActive()) {
        return;
      }
      void sendTerminalInput({ control: withArmed(control) });
    };
    const repeater = createRepeater(fire, REPEAT_INITIAL_DELAY, REPEAT_INTERVAL);
    repeaters.push(repeater);
    const start = (event) => {
      if (event.button !== undefined && event.button !== 0) {
        return;
      }
      event.preventDefault();
      repeater.start();
      suppressClick = true;
    };
    button.dataset.ownHold = "";
    listen(button, "pointerdown", start);
    listen(button, "pointerup", repeater.stop);
    listen(button, "pointerleave", repeater.stop);
    listen(button, "pointercancel", repeater.stop);
    listen(button, "blur", repeater.stop);
    listen(button, "click", (event) => {
      if (suppressClick) {
        event.preventDefault();
        suppressClick = false;
        return;
      }
      fire();
    });
    listen(button, "keydown", (event) => {
      if (event.repeat) {
        return;
      }
      if (event.key === " " || event.key === "Enter") {
        event.preventDefault();
        repeater.start();
        suppressClick = true;
      }
    });
    listen(button, "keyup", (event) => {
      if (event.key === " " || event.key === "Enter") {
        repeater.stop();
      }
    });
  }

  const pasteFromClipboard = async () => {
    if (!navigator.clipboard?.readText) {
      notifyError("Clipboard paste is not available on this device.");
      return;
    }
    let text = "";
    try {
      text = await navigator.clipboard.readText();
    } catch (error) {
      void error;
      notifyError("Could not read the clipboard.");
      return;
    }
    if (text) {
      pasteText(text);
    }
  };
  for (const button of document.querySelectorAll("[data-terminal-paste]")) {
    listen(button, "click", () => {
      if (!isActive()) {
        return;
      }
      void pasteFromClipboard();
    });
  }

  listen(document, "terminal-control", (event) => {
    if (!accepts(event)) {
      return;
    }
    const control = event.detail?.control;
    if (typeof control === "string" && control !== "") {
      // A swipe and a desktop key send controls too, the toggles belong to the
      // bar's pads alone.
      const fromPad = event.target instanceof Element && event.target.closest("terminal-direction-pad");
      void sendTerminalInput({ control: fromPad ? withArmed(control) : control });
    }
  });

  // What xterm emits on a desktop (see terminal-attach.js). A path the files
  // dialog inserts comes as paste, not clipboard, so it is not offered again.
  listen(document, "terminal-input", (event) => {
    if (!accepts(event)) {
      return;
    }
    const raw = event.detail?.raw;
    if (typeof raw === "string" && raw !== "") {
      void sendTerminalInput({ raw });
      return;
    }
    const clipboard = event.detail?.clipboard;
    if (typeof clipboard === "string" && clipboard !== "") {
      pasteText(clipboard);
      return;
    }
    const paste = event.detail?.paste;
    if (typeof paste === "string" && paste !== "") {
      void sendTerminalInput({ paste });
    }
  });

  return () => {
    ac.abort();
    repeaters.forEach((repeater) => repeater.stop());
  };
}

class TerminalInput extends HTMLElement {
  connectedCallback() {
    if (this.inited) return;
    this.inited = true;
    this.teardown = initTerminalInput(this);
  }

  disconnectedCallback() {
    this.teardown?.();
    this.teardown = null;
    this.inited = false;
  }
}

customElements.define("terminal-input", TerminalInput);
