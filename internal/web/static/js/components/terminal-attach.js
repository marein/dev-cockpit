import { notifyError, notifySuccess, notifyInfo, showToast } from "@dc/toast";
import { copyText } from "@dc/dom";
import { appPath, ensureOk, getJSON, postForm, postJSON } from "@dc/http";
import { get, set } from "@dc/store";
import { linkHolds, markFileLinks, openFileLink } from "@dc/termlinks";
import { AUTO_THEMES, decodeChunk, terminalTheme } from "@dc/terminal";
import { isDark } from "@dc/theme";

const OSC52_MAX_BASE64 = 4 * Math.ceil(1048576 / 3);

function initTerminalAttach(host) {
  const streamUrl = host.getAttribute("stream-url");
  const resizeUrl = host.getAttribute("resize-url");
  const scrollHistory = host.hasAttribute("scroll-history");
  const embedded = host.hasAttribute("embedded");
  // Without a resize address the terminal follows the pane at the size it has
  // and fits its font into the box instead, a guest's, who never sizes a pane
  // and never sets its colours. A read-only one types nowhere.
  const follow = !resizeUrl;
  const readOnly = host.hasAttribute("read-only");

  const ac = new AbortController();
  const signal = ac.signal;
  const listen = (target, type, handler, opts) => {
    if (target) target.addEventListener(type, handler, { ...opts, signal });
  };

  const terminalElement = host;

  const terminalId = host.getAttribute("terminal-id") || "";
  const splitGroup = host.getAttribute("split-group") || "";
  if (window.matchMedia("(pointer: coarse)").matches
    && host.closest(".attach-split-pane") && !host.hasAttribute("active")) {
    return () => {};
  }
  const view = host.closest("[data-terminal-view]");
  const syncFooters = () => {
    for (const footer of document.querySelectorAll("[data-terminal-footer]")) {
      if (footer.closest("[data-terminal-view]")) continue;
      footer.toggleAttribute("hidden", footer.getAttribute("data-terminal-footer") !== terminalId);
    }
    for (const badge of document.querySelectorAll("[data-terminal-badge]")) {
      badge.toggleAttribute("hidden", badge.getAttribute("data-terminal-badge") !== terminalId);
    }
  };
  const rememberActive = () => {
    if (splitGroup && terminalId) {
      set("dc-split-active-" + splitGroup, terminalId);
    }
  };
  const activate = () => {
    for (const other of document.querySelectorAll("terminal-attach[active]")) {
      if (other !== host) other.removeAttribute("active");
    }
    host.setAttribute("active", "");
    syncFooters();
    rememberActive();
    document.dispatchEvent(new CustomEvent("dc:terminal-activated", { detail: { id: terminalId } }));
  };
  const claimActive = () => {
    if (host.hasAttribute("active")) return;
    activate();
  };
  // Group ids are ephemeral UUIDs, so remembered-pane keys of dissolved
  // groups would pile up forever. Sweep them against the groups the page
  // knows (strip + quick nav render every live group), keys are only ever
  // written on split pages so sweeping here catches every writer.
  if (splitGroup) {
    try {
      const prefix = "dc-split-active-";
      const live = new Set([...document.querySelectorAll(".terminal-tab-split[data-tab-id], [data-qn-block]")]
        .map((el) => el.getAttribute("data-tab-id") || el.getAttribute("data-qn-block")));
      live.add(splitGroup);
      for (let i = window.localStorage.length - 1; i >= 0; i -= 1) {
        const key = window.localStorage.key(i);
        if (key && key.startsWith(prefix) && !live.has(key.slice(prefix.length))) {
          window.localStorage.removeItem(key);
        }
      }
    } catch (error) {
      void error;
    }
  }
  const explicitFocus = document.querySelector("terminal-attach[split-focused]");
  if (!explicitFocus && splitGroup && terminalId && get("dc-split-active-" + splitGroup, "") === terminalId) {
    activate();
  } else if (!document.querySelector("terminal-attach[active]")) {
    activate();
  } else if (explicitFocus === host) {
    rememberActive();
  }
  listen(document, "dc:activate-pane", (event) => {
    if (!terminalId || event.detail?.id !== terminalId) return;
    claimActive();
    if (event.detail?.focus === false) return;
    if (interactiveInput) term.focus();
    followCursor();
  });
  listen(view || host.closest(".attach-split-pane") || host, "pointerdown", (event) => {
    const fromHead = event.target instanceof Element
      && event.target.closest("[data-pane-head]") && !event.target.closest("[data-pane-close]");
    const wasActive = host.hasAttribute("active");
    claimActive();
    if (fromHead) {
      window.requestAnimationFrame(() => {
        if (interactiveInput) term.focus();
        if (!wasActive) followCursor();
      });
    }
  }, { capture: true });
  listen(host, "focusin", () => {
    claimActive();
    if (interactiveInput) window.requestAnimationFrame(() => followCursor());
  });
  const streamRefreshButtons = document.querySelectorAll("[data-terminal-refresh]");

  const fontSizeSetting = document.querySelector('terminal-setting-select[setting="font-size"]');
  const themeSetting = document.querySelector('terminal-setting-select[setting="theme"]');

  const DEFAULT_FONT_SIZE = 14;
  const FALLBACK_ROWS = 24;
  const DEFAULT_THEME = "auto";
  let themeOverride = themeSetting
    ? (get(themeSetting.getAttribute("storage-key") || "", "") || themeSetting.getAttribute("default-value") || DEFAULT_THEME)
    : DEFAULT_THEME;
  const resolveTheme = () => terminalTheme(themeOverride, isDark());
  // The current scheme colors ride every server request (theme POST, resize
  // POST, stream connect), so the session picks up this client's scheme on
  // every path, not only the dedicated POST.
  const themeColors = () => {
    const t = resolveTheme();
    return { bg: t.background, fg: t.foreground };
  };

  // Touch clients keep the read-only mirror: input comes from the on-screen
  // controls and the prompt box, so stdin stays disabled and the terminal never
  // takes focus. Pointer-precise (desktop) clients type straight into the
  // terminal: xterm encodes every keystroke, paste and composed accent into the
  // exact terminal byte stream, which we forward through the controls module.
  const interactiveInput = !readOnly && (!window.matchMedia("(pointer: coarse)").matches
    || (embedded && window.matchMedia("(any-pointer: fine), not all and (any-pointer: coarse)").matches));
  const term = new Terminal({
    allowTransparency: true,
    disableStdin: !interactiveInput,
    fontFamily: "ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, Liberation Mono, monospace",
    fontSize: DEFAULT_FONT_SIZE,
    scrollback: 0,
    theme: resolveTheme(),
  });
  const fitAddon = new FitAddon.FitAddon();
  term.loadAddon(fitAddon);
  term.open(terminalElement);

  // The host carries the terminal's own background, not a colour of its own:
  // the canvas covers whole cells only, so a partial row at the bottom and a
  // partial column at the right leave the host showing through, and any second
  // colour would draw an edge there.
  const applyTheme = () => {
    const entry = resolveTheme();
    term.options.theme = entry;
    terminalElement.style.background = entry.background;
  };
  // A live theme change (menu, OS flip) has no resize or stream connect to ride,
  // so it pushes the colors itself. On mount and reconnect the stream connect
  // carries them, so no post is needed there.
  const pushTheme = () => {
    const { bg, fg } = themeColors();
    postJSON("/terminal-theme", { bg, fg }).catch(() => {});
  };
  applyTheme();

  // ---- Direct keyboard input (desktop) ---------------------------------------
  // xterm.onData yields the terminal byte sequence the program expects for every
  // key, modifier combo, paste and dead-key/IME accent (é, ñ, …). We post it as
  // raw input; the server injects the bytes verbatim via `tmux send-keys -H`.
  if (interactiveInput) {
    // The read-only stylesheet hides xterm's helper textarea; un-hide it (via a
    // class) so the terminal can take focus and receive keystrokes.
    terminalElement.classList.add("attach-terminal-interactive");
    // Ctrl/Cmd+C with a selection copies through the browser instead of sending
    // ^C; everything else goes to the program (Ctrl+C with no selection stays
    // SIGINT, and paste keeps flowing through xterm's own paste handling).
    term.attachCustomKeyEventHandler((event) => {
      if (event.type === "keydown" && event.key === "Enter" && event.shiftKey
        && !event.ctrlKey && !event.metaKey && !event.altKey && !event.isComposing) {
        event.preventDefault();
        host.dispatchEvent(new CustomEvent("terminal-control", { bubbles: true, detail: { control: "shift-enter" } }));
        followCursor();
        return false;
      }
      // Ctrl+Home and Ctrl+End go as controls like Shift+Enter: the server
      // sends what the program understands as the jump to the start or the end.
      if (event.type === "keydown" && event.ctrlKey && !event.shiftKey && !event.metaKey && !event.altKey
        && (event.key === "Home" || event.key === "End")) {
        event.preventDefault();
        host.dispatchEvent(new CustomEvent("terminal-control", { bubbles: true, detail: { control: event.key === "Home" ? "ctrl-page-top" : "ctrl-page-bottom" } }));
        followCursor();
        return false;
      }
      if (event.type === "keydown" && (event.ctrlKey || event.metaKey)
        && (event.key === "c" || event.key === "C") && term.hasSelection()) {
        return false;
      }
      return true;
    });
    term.onData((data) => {
      if (data) {
        host.dispatchEvent(new CustomEvent("terminal-input", { bubbles: true, detail: { raw: data } }));
        followCursor();
      }
    });
    // A paste never reaches xterm: it would send the text as plain bytes with
    // every newline as Enter, so a coder submits the first line and eats the
    // rest. The text goes to the server as a paste instead, where tmux writes
    // it into the pane as one buffer and brackets it for programs that asked
    // for bracketed paste. Capture beats xterm's own handler on the textarea.
    listen(terminalElement, "paste", (event) => {
      if (event.clipboardData?.files?.length) return;
      const text = event.clipboardData?.getData("text") ?? "";
      if (!text) return;
      event.preventDefault();
      event.stopPropagation();
      host.dispatchEvent(new CustomEvent("terminal-input", { bubbles: true, detail: { clipboard: text } }));
      followCursor();
    }, { capture: true });
    if (host.hasAttribute("active") && !embedded) {
      term.focus();
    }
  }

  const cursorMetrics = () => {
    const textarea = terminalElement.querySelector(".xterm-helper-textarea");
    const textareaRect = textarea ? textarea.getBoundingClientRect() : null;
    if (textareaRect && textareaRect.height > 0) {
      return { top: textareaRect.top, bottom: textareaRect.bottom, cell: textareaRect.height };
    }
    const screen = terminalElement.querySelector(".xterm-screen");
    if (screen && term.rows >= 1) {
      const rect = screen.getBoundingClientRect();
      const cell = rect.height / term.rows;
      const top = rect.top + term.buffer.active.cursorY * cell;
      return { top, bottom: top + cell, cell };
    }
    return null;
  };
  const isTerminalFocused = () => Boolean(terminalElement.querySelector(".xterm.focus"));
  // The view is brought to the cursor when a person acts: on the first snapshot
  // of a page, on focus, when a pane is come to, and while typing. Never
  // because the cursor moved. A program redrawing its screen walks its cursor
  // all over a pane that, with rows past the fit, is taller than the box, and a
  // cursor move cannot say whether a person or a redraw caused it, so following
  // it pulls the view back and forth under whoever is reading. What a person
  // did is known on this side, and that is what this hangs on.
  const followCursor = () => {
    const cursor = cursorMetrics();
    if (!cursor) {
      return;
    }
    const band = terminalElement.getBoundingClientRect();
    if (cursor.top >= band.top && cursor.bottom <= band.bottom) {
      return;
    }
    const margin = cursor.cell * 2;
    terminalElement.scrollTop += cursor.bottom > band.bottom
      ? cursor.bottom + margin - band.bottom
      : cursor.top - margin - band.top;
  };

  // Terminal modes the wheel handler needs. xterm tracks them live once it sees
  // the program's escape sequences, but those are absent from a screen snapshot,
  // so when attaching to an already-running program the server fills these in
  // from tmux (see the terminal-size event). We OR the two at use time.
  const serverModes = { altScreen: false, appCursor: false };

  // Canvas renderer: box-drawing and block glyphs are drawn from xterm's
  // built-in customGlyphs (pixel-aligned, seamless) instead of the browser font,
  // which renders them with gaps/offsets that differ between browsers. Renderer
  // addons must be loaded after term.open; fall back to the DOM renderer.
  try {
    if (window.CanvasAddon && window.CanvasAddon.CanvasAddon) {
      term.loadAddon(new window.CanvasAddon.CanvasAddon());
    }
  } catch (rendererError) {
    void rendererError;
  }

  const openWebLink = (event, uri) => {
    event.preventDefault();
    window.open(uri, "_blank", "noopener,noreferrer");
  };
  if (window.WebLinksAddon && window.WebLinksAddon.WebLinksAddon) {
    term.loadAddon(new window.WebLinksAddon.WebLinksAddon(openWebLink));
  }
  const activateLink = (event, uri, range) => {
    const scheme = uri.slice(0, uri.indexOf(":") + 1).toLowerCase();
    if (scheme === "http:" || scheme === "https:") {
      openWebLink(event, uri);
    } else if (scheme === "file:" && linkHolds(term, range)) {
      event.preventDefault();
      getJSON(appPath("/terminal-link?url=") + encodeURIComponent(uri))
        .then(({ href }) => openFileLink(href, event))
        .catch(() => {});
    }
  };
  let hoveredLink = "";
  let hoveredRange = null;
  term.options.linkHandler = {
    allowNonHttpProtocols: true,
    activate: (event, uri, range) => { if (!term.hasSelection()) activateLink(event, uri, range); },
    hover: (event, uri, range) => { hoveredLink = uri; hoveredRange = range; },
    leave: () => { hoveredLink = ""; },
  };
  // The scroll zone cancels a touch at touchstart, so xterm never sees the
  // mouse events of a tap, only the click the zone replays. Moving xterm's
  // pointer there makes it report the link under the finger.
  listen(host, "click", (event) => {
    if (event.isTrusted) return;
    terminalElement.querySelector(".xterm-screen")?.dispatchEvent(new MouseEvent("mousemove", {
      bubbles: true, clientX: event.clientX, clientY: event.clientY,
    }));
    if (hoveredLink) activateLink(event, hoveredLink, hoveredRange);
  });

  // ---- Mouse reporting -------------------------------------------------------
  // When a full-screen CLI enables mouse tracking (DECSET ?1000/1002/1003 and
  // friends, which tmux forwards because its own `mouse` option is off), xterm
  // would start capturing mouse-down and wheel events — breaking text selection
  // and turning the cursor into a pointer. We swallow the mouse-mode set/reset
  // sequences so xterm never activates mouse reporting, keeping the mirror
  // selectable. But we record the program's intent: a program that asked for
  // mouse reporting (e.g. claude) scrolls via wheel events, so the wheel handler
  // below synthesizes those itself instead of sending cursor keys. One sequence
  // may mix these with modes that must apply (?25;1004h). The public parser
  // hook only sees a copy of the parameters, so the core hook blanks the input
  // modes in xterm's own list and leaves the rest to xterm.
  const MOUSE_MODES = new Set([9, 1000, 1001, 1002, 1003, 1004, 1005, 1006, 1015, 1016]);
  const mouse = { tracking: false, sgr: false };
  const handleMouseMode = (on) => (params) => {
    for (let i = 0; i < params.length; i++) {
      const code = params.params[i];
      if (!MOUSE_MODES.has(code)) {
        continue;
      }
      if (code === 1000 || code === 1002 || code === 1003) {
        mouse.tracking = on;
      } else if (code === 1006) {
        mouse.sgr = on;
      }
      params.params[i] = 0;
    }
    return false;
  };
  term._core.registerCsiHandler({ prefix: "?", final: "h" }, handleMouseMode(true));
  term._core.registerCsiHandler({ prefix: "?", final: "l" }, handleMouseMode(false));

  // This terminal is a display mirror; tmux is the pane's terminal and answers
  // every query (CPR, DA, DSR, DECRQM, DECRQSS, window and color reports)
  // itself. Swallow everything xterm would answer, so it never sends its own
  // duplicate reply back through onData, which, arriving a round trip late
  // after the querying program already read tmux's answer, would land as
  // ;<n>R garbage on the shell prompt. Color changes are swallowed with their
  // queries, the page keeps its own theme.
  const swallowReport = () => true;
  term.parser.registerCsiHandler({ final: "n" }, swallowReport);
  term.parser.registerCsiHandler({ prefix: "?", final: "n" }, swallowReport);
  term.parser.registerCsiHandler({ final: "c" }, swallowReport);
  term.parser.registerCsiHandler({ prefix: ">", final: "c" }, swallowReport);
  term.parser.registerCsiHandler({ prefix: "=", final: "c" }, swallowReport);
  term.parser.registerCsiHandler({ intermediates: "$", final: "p" }, swallowReport);
  term.parser.registerCsiHandler({ prefix: "?", intermediates: "$", final: "p" }, swallowReport);
  term.parser.registerCsiHandler({ final: "t" }, swallowReport);
  term.parser.registerDcsHandler({ intermediates: "$", final: "q" }, swallowReport);
  for (const ident of [4, 10, 11, 12, 104, 110, 111, 112]) {
    term.parser.registerOscHandler(ident, swallowReport);
  }

  // A program's copy reaches the page as OSC 52, tmux keeps it from its own
  // clipboard. Coders in tmux send it bare and wrapped in tmux passthrough,
  // which xterm's parser opens on its own since the DCS ends at the first
  // ESC, so the second of an identical pair is dropped.
  let lastCopy = { text: "", at: 0 };
  term.parser.registerOscHandler(52, (data) => {
    const split = data.indexOf(";");
    const payload = data.slice(split + 1);
    if (split < 0 || !/^[cs]*$/.test(data.slice(0, split)) || payload.length > OSC52_MAX_BASE64
      || !/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(payload)) {
      return true;
    }
    let text;
    try {
      text = new TextDecoder("utf-8", { fatal: true }).decode(Uint8Array.from(atob(payload), (c) => c.charCodeAt(0)));
    } catch {
      return true;
    }
    const now = Date.now();
    if (!text || (text === lastCopy.text && now - lastCopy.at < 1000)) {
      return true;
    }
    lastCopy = { text, at: now };
    copyText(text).then((copied) => {
      if (copied) return;
      const button = document.createElement("button");
      button.type = "button";
      button.className = "btn btn-sm btn-primary mt-2";
      button.textContent = "Copy";
      const toast = showToast({ icon: "info", title: "The terminal copied text", detail: button, timer: 10000 });
      button.addEventListener("click", () => {
        toast.close();
        copyText(text).then((ok) => { if (!ok) notifyError("Clipboard is not available."); });
      });
    });
    return true;
  });

  // ---- Scrolling (desktop wheel + mobile swipe) ------------------------------
  // We own scrolling and reproduce, per step, exactly what the program would
  // receive from a terminal emulator over SSH:
  //   - mouse-reporting programs (claude): a mouse-wheel event (one line);
  //   - other alternate-screen TUIs: a cursor key (vim/less) or PageUp/PageDown
  //     (copilot, which uses the cursor keys for prompt history);
  //   - a shell prompt: drive the tmux history (arrow keys would walk history).
  // The desktop wheel and the mobile swipe both feed the same per-program step,
  // so they scroll identically — pixel travel (finger or trackpad) maps to steps
  // at the same per-program rate, legacy line and page wheel deltas step per notch.
  if (!readOnly) {
    const WHEEL_LINES_PER_NOTCH = 3;
    const WHEEL_GESTURE_GAP_MS = 300;
    let wheelAccum = 0;
    let wheelPixels = 0;
    let wheelPixelsAt = 0;

    const sendRaw = (seq) =>
      host.dispatchEvent(new CustomEvent("terminal-input", { bubbles: true, detail: { raw: seq } }));
    const sendControl = (control) =>
      host.dispatchEvent(new CustomEvent("terminal-control", { bubbles: true, detail: { control } }));

    const scrollCell = (clientX, clientY) => {
      const screen = terminalElement.querySelector(".xterm-screen");
      if (!screen || term.cols < 1 || term.rows < 1 || typeof clientX !== "number" || typeof clientY !== "number") {
        return { col: 1, row: 1 };
      }
      const rect = screen.getBoundingClientRect();
      const col = Math.min(term.cols, Math.max(1, Math.floor((clientX - rect.left) / (rect.width / term.cols)) + 1));
      const row = Math.min(term.rows, Math.max(1, Math.floor((clientY - rect.top) / (rect.height / term.rows)) + 1));
      return { col, row };
    };

    const scrollStep = (down, clientX, clientY) => {
      if (mouse.tracking) {
        const { col, row } = scrollCell(clientX, clientY);
        const button = down ? 65 : 64; // SGR/legacy wheel-down / wheel-up
        const seq = mouse.sgr
          ? "\x1b[<" + button + ";" + col + ";" + row + "M"
          : "\x1b[M" + String.fromCharCode(32 + button, 32 + Math.min(col, 223), 32 + Math.min(row, 223));
        sendRaw(seq);
        return;
      }
      const alt = serverModes.altScreen || term.buffer.active.type === "alternate";
      if (alt) {
        if (scrollHistory) {
          const app = serverModes.appCursor || Boolean(term.modes && term.modes.applicationCursorKeysMode);
          sendRaw(down ? (app ? "\x1bOB" : "\x1b[B") : (app ? "\x1bOA" : "\x1b[A"));
        } else {
          sendRaw(down ? "\x1b[6~" : "\x1b[5~");
        }
        return;
      }
      if (scrollHistory) {
        sendControl(down ? "scroll-line-down" : "scroll-line-up");
      }
    };

    // One step moves one line of content, so a line step costs one cell height
    // of travel; the page-per-step pager (copilot) moves a screen per step and
    // costs half a screen of travel per page.
    const scrollStepPx = () => {
      const screen = terminalElement.querySelector(".xterm-screen");
      const cell = screen && term.rows >= 1 ? screen.clientHeight / term.rows : 17;
      const alt = serverModes.altScreen || term.buffer.active.type === "alternate";
      if (!mouse.tracking && alt && !scrollHistory && screen) {
        return Math.max(cell, screen.clientHeight / 2);
      }
      return Math.max(cell, 4);
    };

    if (interactiveInput) {
      listen(terminalElement, "wheel", (event) => {
        if (event.ctrlKey) {
          return;
        }
        // A wheel event without a vertical part, or one whose horizontal part
        // dominates, is a trackpad swipe, the browser's back and forward
        // gesture. Preventing it would tell the browser the page consumed the
        // gesture, so it is left to the browser. The terminal never scrolls
        // sideways, so nothing is lost. Propagation still stops: xterm has no
        // scrollback and would turn the vertical remainder into cursor keys.
        event.stopPropagation();
        if (event.deltaY === 0 || Math.abs(event.deltaX) > Math.abs(event.deltaY)) {
          return;
        }
        event.preventDefault();
        if (event.deltaMode === 0) {
          if (event.timeStamp - wheelPixelsAt > WHEEL_GESTURE_GAP_MS) {
            wheelPixels = 0;
          }
          wheelPixelsAt = event.timeStamp;
          wheelPixels += event.deltaY;
          const stepPx = scrollStepPx();
          while (wheelPixels >= stepPx) {
            wheelPixels -= stepPx;
            scrollStep(true, event.clientX, event.clientY);
          }
          while (wheelPixels <= -stepPx) {
            wheelPixels += stepPx;
            scrollStep(false, event.clientX, event.clientY);
          }
          return;
        }
        wheelAccum += event.deltaMode === 1 ? event.deltaY / WHEEL_LINES_PER_NOTCH : event.deltaY;
        while (wheelAccum >= 1) {
          wheelAccum -= 1;
          scrollStep(true, event.clientX, event.clientY);
        }
        while (wheelAccum <= -1) {
          wheelAccum += 1;
          scrollStep(false, event.clientX, event.clientY);
        }
      }, { capture: true, passive: false });
    }

    // Mobile swipe (terminal-scroll-zone): the zone streams finger travel as
    // pixel deltas (drag and fling alike), accumulated here and converted into
    // per-program steps so content tracks the finger 1:1.
    // Anchor the synthesized wheel at the content centre rather than the finger,
    // so mouse-reporting programs (claude) always get it over their scrollable
    // area like a desktop wheel — a finger near the input row would otherwise
    // land the first reversal event on a non-scrolling cell and swallow it.
    const contentCentre = () => {
      const screen = terminalElement.querySelector(".xterm-screen");
      if (!screen) {
        return null;
      }
      const rect = screen.getBoundingClientRect();
      return { x: rect.left + rect.width / 2, y: rect.top + rect.height / 2 };
    };
    let swipeAccum = 0;
    listen(document, "terminal-scroll", (event) => {
      if (!(event.target instanceof Element) || !host.contains(event.target)) {
        return;
      }
      const detail = event.detail || {};
      if (detail.begin) {
        swipeAccum = 0;
      }
      const dy = Number(detail.dy) || 0;
      if (dy === 0) {
        return;
      }
      swipeAccum -= dy; // finger up = toward newer output = scroll down
      const stepPx = scrollStepPx();
      const centre = contentCentre() || { x: detail.clientX, y: detail.clientY };
      while (swipeAccum >= stepPx) {
        swipeAccum -= stepPx;
        scrollStep(true, centre.x, centre.y);
      }
      while (swipeAccum <= -stepPx) {
        swipeAccum += stepPx;
        scrollStep(false, centre.x, centre.y);
      }
    });
  }

  // ---- Cursor ----------------------------------------------------------------
  // The canvas renderer only paints the terminal cursor while the element is
  // focused, which the read-only mirror never is. Both supported CLIs use the
  // hardware cursor (they never draw their own), so we render a single block
  // that mirrors xterm's cursor cell. The server positions the cursor in every
  // snapshot, and the program's own escapes keep it current in the live stream.
  // When a desktop client focuses the terminal to type, xterm paints the real
  // cursor and the stylesheet hides this overlay so the two never double up.
  const cursorOverlay = document.createElement("div");
  cursorOverlay.className = "attach-cursor";
  const syncCursor = () => {
    const screen = terminalElement.querySelector(".xterm-screen");
    if (!screen || term.cols < 1 || term.rows < 1) {
      return;
    }
    if (cursorOverlay.parentElement !== screen) {
      screen.appendChild(cursorOverlay);
    }
    const cellWidth = screen.clientWidth / term.cols;
    const cellHeight = screen.clientHeight / term.rows;
    cursorOverlay.style.width = cellWidth + "px";
    cursorOverlay.style.height = cellHeight + "px";
    cursorOverlay.style.transform =
      "translate(" + term.buffer.active.cursorX * cellWidth + "px, " +
      term.buffer.active.cursorY * cellHeight + "px)";
  };
  term.onCursorMove(syncCursor);
  term.onRender(syncCursor);

  let onInitialSnapshot = null;
  if (!interactiveInput) {
    const cursorInput = document.createElement("input");
    cursorInput.type = "text";
    cursorInput.id = "terminal-cursor-input";
    cursorInput.className = "attach-cursor-input";
    cursorInput.setAttribute("autocomplete", "off");
    cursorInput.setAttribute("autocorrect", "off");
    cursorInput.setAttribute("autocapitalize", "none");
    cursorInput.setAttribute("spellcheck", "false");
    cursorInput.setAttribute("aria-hidden", "true");
    cursorInput.tabIndex = -1;

    const placeCursorInput = () => {
      const screen = terminalElement.querySelector(".xterm-screen");
      if (!screen || term.cols < 1 || term.rows < 1) {
        return;
      }
      if (cursorInput.parentElement !== screen) {
        screen.appendChild(cursorInput);
      }
      const cellWidth = screen.clientWidth / term.cols;
      const cellHeight = screen.clientHeight / term.rows;
      const footer = view?.querySelector(".attach-footer") || document.querySelector(".attach-footer");
      cursorInput.style.width = cellWidth + "px";
      cursorInput.style.height = cellHeight + "px";
      cursorInput.style.left = term.buffer.active.cursorX * cellWidth + "px";
      cursorInput.style.top = Math.min(term.buffer.active.cursorY + 2, term.rows - 1) * cellHeight + "px";
      cursorInput.style.scrollMarginBottom = (footer ? footer.offsetHeight : 0) + "px";
    };
    placeCursorInput();
    term.onRender(placeCursorInput);

    let anchorScheduled = false;
    const scheduleAnchorIntoView = () => {
      if (anchorScheduled || document.activeElement !== cursorInput) {
        return;
      }
      anchorScheduled = true;
      window.requestAnimationFrame(() => {
        anchorScheduled = false;
        cursorInput.scrollIntoView({ block: "nearest", behavior: "instant" });
      });
    };
    term.onCursorMove(() => {
      placeCursorInput();
      scheduleAnchorIntoView();
    });
    if (window.visualViewport) {
      listen(window.visualViewport, "resize", scheduleAnchorIntoView);
    }

    listen(cursorInput, "focus", () => {
      placeCursorInput();
      scheduleAnchorIntoView();
    });

    let initialScrolled = false;
    onInitialSnapshot = () => {
      if (initialScrolled) {
        return;
      }
      initialScrolled = true;
      window.requestAnimationFrame(() => {
        placeCursorInput();
        cursorInput.scrollIntoView({ block: "nearest", behavior: "instant" });
      });
    };
  }

  // ---- Selection layer -------------------------------------------------------
  // The canvas renderer draws glyphs to a bitmap, so nothing on the screen is
  // text anything can read. The visible buffer is mirrored into a transparent
  // text layer that follows the cell grid (line height per row, letter-spacing
  // so each glyph occupies one cell), and that layer is what the page reads the
  // screen from. Copying does not go through it, that is the copy view's job,
  // on real text; the layer stays inert, it is never selectable and never takes
  // a pointer.
  const selectionLayer = document.createElement("div");
  selectionLayer.className = "attach-selection";
  selectionLayer.setAttribute("aria-hidden", "true");
  let advanceWidth = 0;
  let advanceFontSize = 0;
  const measureAdvance = (fontSize) => {
    if (advanceFontSize === fontSize && advanceWidth > 0) {
      return advanceWidth;
    }
    const probe = document.createElement("span");
    probe.style.cssText = "position:absolute;visibility:hidden;white-space:pre;" +
      "letter-spacing:0;font-size:" + fontSize + "px;";
    probe.style.fontFamily = term.options.fontFamily;
    probe.textContent = "0".repeat(64);
    terminalElement.appendChild(probe);
    advanceWidth = probe.getBoundingClientRect().width / 64;
    advanceFontSize = fontSize;
    probe.remove();
    return advanceWidth;
  };
  const syncSelection = () => {
    const screen = terminalElement.querySelector(".xterm-screen");
    if (!screen || term.cols < 1 || term.rows < 1) {
      return;
    }
    if (selectionLayer.parentElement !== screen) {
      screen.appendChild(selectionLayer);
    }
    const cellWidth = screen.clientWidth / term.cols;
    const cellHeight = screen.clientHeight / term.rows;
    const fontSize = term.options.fontSize;
    selectionLayer.style.fontFamily = term.options.fontFamily;
    selectionLayer.style.fontSize = fontSize + "px";
    selectionLayer.style.lineHeight = cellHeight + "px";
    selectionLayer.style.letterSpacing = (cellWidth - measureAdvance(fontSize)) + "px";
    // Never rewrite the text while it holds the user's active selection, or the
    // next frame of output would discard the range they are about to copy.
    const selection = window.getSelection ? window.getSelection() : null;
    if (selection && !selection.isCollapsed && selectionLayer.contains(selection.anchorNode)) {
      return;
    }
    const buffer = term.buffer.active;
    const lines = [];
    for (let row = 0; row < term.rows; row += 1) {
      const line = buffer.getLine(buffer.viewportY + row);
      lines.push(line ? line.translateToString(true) : "");
    }
    const text = lines.join("\n");
    if (selectionLayer.textContent !== text) {
      selectionLayer.textContent = text;
    }
  };
  term.onRender(syncSelection);

  // ---- Copy ------------------------------------------------------------------
  const terminalSelection = () => {
    if (!term.hasSelection()) {
      return "";
    }
    const domSelection = window.getSelection ? window.getSelection().toString() : "";
    if (domSelection) {
      return "";
    }
    return term.getSelection();
  };

  listen(document, "copy", (event) => {
    const selection = terminalSelection();
    if (!selection) {
      return;
    }
    event.clipboardData?.setData("text/plain", selection);
    event.preventDefault();
  });

  listen(terminalElement, "contextmenu", (event) => {
    const selection = terminalSelection();
    if (!selection || !navigator.clipboard) {
      return;
    }
    void navigator.clipboard.writeText(selection).catch(() => {});
    event.preventDefault();
  });

  // ---- Sizing ----------------------------------------------------------------
  // Read the persisted value straight from storage: terminal-setting-select is
  // lazy loaded and may not have upgraded yet, so its .value getter can be absent.
  const settingValue = (el, fallback) => {
    if (!el) return fallback;
    return (parseInt(get(el.getAttribute("storage-key") || "", ""), 10)
      || parseInt(el.getAttribute("default-value") || "", 10)
      || fallback);
  };
  let fontSizeOverride = settingValue(fontSizeSetting, DEFAULT_FONT_SIZE);
  // Every terminal fits the box it is given, a solo page, a split pane, the
  // editor's tab and a phone alike, and nothing is ever drawn outside that
  // box. Text that has scrolled away is reached in the copy view, on real
  // text, instead of by making the pane taller than the window somebody has.
  let lastClientCols = 0;
  let lastFitRows = 0;
  let asked = { cols: 0, rows: 0 };
  let measureElementObserver = null;

  // xterm appends offscreen measurement <div>s to document.body; reparent them
  // into the terminal so they inherit its font and measure cells correctly.
  const isOffscreenMeasureElement = (element) => (
    element instanceof HTMLDivElement
    && element.parentElement === document.body
    && element.style.position === "absolute"
    && element.style.top === "-50000px"
    && element.style.width === "50000px"
    && element.style.whiteSpace === "pre"
  );
  const hostMeasureElement = (element) => {
    if (isOffscreenMeasureElement(element)) {
      terminalElement.appendChild(element);
    }
  };
  const hostMeasureElements = () => {
    for (const child of document.body.children) {
      hostMeasureElement(child);
    }
  };

  const waitForLayout = async () => {
    if (document.fonts?.ready) {
      try {
        await Promise.race([
          document.fonts.ready,
          new Promise((resolve) => window.setTimeout(resolve, 250)),
        ]);
      } catch (error) {
        void error;
      }
    }
    await new Promise((resolve) => window.requestAnimationFrame(() => window.requestAnimationFrame(resolve)));
    if (signal.aborted) throw new Error("The terminal left the page.");
  };

  const resolveClientSize = async () => {
    term.options.fontSize = fontSizeOverride;
    await waitForLayout();
    const dims = fitAddon.proposeDimensions();
    const cols = Math.max(2, (dims && dims.cols) ? dims.cols : lastClientCols || term.cols || 2);
    const fit = (dims && dims.rows) ? dims.rows : lastFitRows || FALLBACK_ROWS;
    lastClientCols = cols;
    lastFitRows = fit;
    return { cols, rows: Math.max(2, fit) };
  };

  // ---- Stream ----------------------------------------------------------------
  let followOutput = true;
  let source = null;
  let resizeTimer = null;
  let refreshTimer = null;
  let followSettingResize = 0;
  const followAfterSettingSnapshot = () => {
    if (!followSettingResize) {
      return;
    }
    const fresh = Date.now() - followSettingResize <= 5000;
    followSettingResize = 0;
    if (fresh) {
      followCursor();
    }
  };
  const setRefreshing = (on) => {
    for (const button of streamRefreshButtons) {
      if (on) {
        button.dataset.refreshing = "true";
      } else {
        delete button.dataset.refreshing;
      }
    }
  };
  const clearRefreshTimer = () => {
    if (refreshTimer !== null) {
      window.clearTimeout(refreshTimer);
      refreshTimer = null;
    }
    setRefreshing(false);
  };

  const scrollPanelToBottom = () => {
    terminalElement.scrollTop = terminalElement.scrollHeight;
  };
  const syncFollowOutput = () => {
    followOutput = terminalElement.scrollTop + terminalElement.clientHeight >= terminalElement.scrollHeight - 4;
  };

  let cursorRevealed = false;
  const revealCursorOnce = () => {
    if (cursorRevealed || !interactiveInput) return;
    cursorRevealed = true;
    window.requestAnimationFrame(() => followCursor());
  };
  const writeChunk = (encodedChunk, reset) => {
    const shouldFollow = followOutput;
    if (reset) {
      term.reset();
    }
    const chunk = decodeChunk(encodedChunk);
    if (chunk.length === 0) {
      if (shouldFollow) {
        scrollPanelToBottom();
      }
      if (reset) {
        onInitialSnapshot?.();
        followAfterSettingSnapshot();
        revealCursorOnce();
      }
      return;
    }
    term.write(chunk, () => {
      if (shouldFollow) {
        scrollPanelToBottom();
      }
      if (reset) {
        onInitialSnapshot?.();
        followAfterSettingSnapshot();
        revealCursorOnce();
      }
    });
  };

  const sessionPath = streamUrl.replace(/\/stream$/, "");
  markFileLinks(term, {
    ask: (request) => postJSON(sessionPath + "/file-links", request).then((res) => ensureOk(res)).then((res) => res.json()),
    signal,
  });
  let userEndedAt = 0;
  listen(window, "pe:form", (event) => {
    const path = new URL(event.detail.form.action, window.location.origin).pathname;
    if (path === sessionPath + "/stop" || path === sessionPath + "/delete") {
      userEndedAt = Date.now();
    }
  });
  listen(window, "dc:terminal-closing", (event) => {
    if (sessionPath.endsWith("/" + event.detail.id)) {
      userEndedAt = Date.now();
    }
  });

  const connectStream = (cols, rows, userRefresh) => {
    if (source) {
      source.close();
    }
    clearRefreshTimer();
    const stream = new URL(streamUrl, window.location.href);
    if (cols && rows) {
      stream.searchParams.set("cols", String(cols));
      stream.searchParams.set("rows", String(rows));
    }
    const { bg, fg } = themeColors();
    if (bg && fg && !follow) {
      stream.searchParams.set("bg", bg);
      stream.searchParams.set("fg", fg);
    }
    source = new EventSource(stream);
    let ended = false; // the server told us the session is gone; suppress the follow-up onerror
    let connected = false; // a first successful open happened; later opens are reconnects
    let lostConnection = false; // currently in a dropped/reconnecting state, toast pending recovery
    const armReconnectTimer = (stillFailing, message) => {
      clearRefreshTimer();
      setRefreshing(true);
      refreshTimer = window.setTimeout(() => {
        refreshTimer = null;
        setRefreshing(false);
        if (stillFailing()) {
          notifyError(message);
        }
      }, 8000);
    };
    if (userRefresh) {
      armReconnectTimer(() => !connected, "Refresh failed. Could not reconnect to the terminal.");
    }
    source.onopen = () => {
      clearRefreshTimer();
      if (userRefresh && !connected) {
        notifySuccess("Terminal reconnected.");
      } else if (lostConnection) {
        lostConnection = false;
        notifySuccess("Reconnected to the terminal.");
      }
      connected = true;
    };
    source.addEventListener("terminal-size", (event) => {
      const size = JSON.parse(event.data);
      if (size.cols && size.rows && (term.cols !== size.cols || term.rows !== size.rows)) {
        term.resize(size.cols, size.rows);
        if (follow) scheduleResize();
        else keepRows(size);
      }
      // The program's modes from tmux (covers attaching to an already running
      // session, where we never saw the enable sequences); xterm's own parser
      // keeps the live state current for changes while attached.
      if (typeof size.mouseTracking === "boolean") {
        mouse.tracking = size.mouseTracking;
        mouse.sgr = size.mouseSgr;
        serverModes.altScreen = size.altScreen;
        serverModes.appCursor = size.appCursor;
      }
    });
    source.addEventListener("snapshot", (event) => {
      writeChunk(event.data, true);
    });
    source.addEventListener("delta", (event) => {
      writeChunk(event.data, false);
    });
    // The server signals a gone/ended session (e.g. "Session has ended.").
    source.addEventListener("terminal-error", (event) => {
      ended = true;
      clearRefreshTimer();
      source?.close();
      notifyError(event.data || "The terminal connection was lost.");
    });
    source.addEventListener("terminal-ended", (event) => {
      ended = true;
      clearRefreshTimer();
      source?.close();
      if (Date.now() - userEndedAt > 15000) {
        notifyInfo(event.data || "Terminal has ended.");
      }
    });
    source.onerror = () => {
      // Skip when the session already ended cleanly (reported via terminal-error).
      if (ended || !source) {
        return;
      }
      // A permanent failure (CLOSED: session gone or auth expired) won't reconnect.
      if (source.readyState === EventSource.CLOSED) {
        clearRefreshTimer();
        lostConnection = false;
        notifyError("Lost connection to the terminal. Use the refresh button to reconnect.");
        return;
      }
      // CONNECTING means the browser is auto-reconnecting after an unclean drop;
      // flag it once so onopen can confirm recovery, and onerror can't spam.
      if (connected && !lostConnection) {
        lostConnection = true;
        notifyError("Connection to the terminal lost. Reconnecting…");
        armReconnectTimer(() => lostConnection, "Could not reconnect to the terminal. Use the refresh button to retry.");
      }
    };
  };

  const performResize = async (cap = null) => {
    if (embedded && host.clientWidth === 0) {
      return;
    }
    if (follow) return followPane();
    const fit = await resolveClientSize();
    const cols = cap?.cols || fit.cols;
    const rows = cap ? Math.min(fit.rows, cap.rows) : fit.rows;
    if (cap && cols === asked.cols && rows === asked.rows) return;
    asked = { cols, rows };
    const hadSource = Boolean(source);
    if (term.cols !== cols || term.rows !== rows) {
      term.resize(cols, rows);
    }
    if (!hadSource) {
      connectStream(Math.max(term.cols, 2), Math.max(term.rows, 2));
      return;
    }
    const { bg, fg } = themeColors();
    const response = await postForm(resizeUrl, {
      cols: String(Math.max(term.cols, 2)),
      rows: String(Math.max(term.rows, 2)),
      bg,
      fg,
    });
    const responseText = await response.text();
    if (!response.ok) {
      let payload = {};
      if (responseText) {
        try {
          payload = JSON.parse(responseText);
        } catch (parseError) {
          void parseError;
        }
      }
      throw new Error(payload.error || responseText || "Failed to resize terminal.");
    }
  };

  let pendingCap = null;
  const scheduleResize = (cap = null) => {
    pendingCap = cap;
    if (resizeTimer !== null) {
      window.clearTimeout(resizeTimer);
    }
    resizeTimer = window.setTimeout(() => {
      resizeTimer = null;
      const next = pendingCap;
      pendingCap = null;
      // Best-effort: a failed resize means the session is gone, which the stream
      // itself reports — no need for a second toast on every window resize.
      void performResize(next).catch(() => {}).finally(() => {
        if (isTerminalFocused()) {
          followCursor();
        }
      });
    }, 120);
  };

  // A followed pane keeps its size: the font shrinks until the pane fits the
  // box, never above the size setting.
  const followPane = async () => {
    let size = fontSizeOverride;
    for (let round = 0; round < 4; round += 1) {
      term.options.fontSize = size;
      await waitForLayout();
      const dims = fitAddon.proposeDimensions();
      const scale = dims && dims.cols && dims.rows ? Math.min(dims.cols / term.cols, dims.rows / term.rows) : 1;
      if (scale >= 1) break;
      size = Math.max(4, Math.floor(size * scale * 4) / 4);
    }
    if (!source) connectStream(0, 0);
  };

  const refreshStream = async () => {
    if (follow) return connectStream(0, 0, true);
    const { cols, rows } = await resolveClientSize();
    asked = { cols, rows };
    if (term.cols !== cols || term.rows !== rows) {
      term.resize(cols, rows);
    }
    connectStream(cols, rows, true);
  };

  const keepRows = (size) => {
    if (!lastFitRows) return;
    const rows = Math.max(2, lastFitRows);
    const wide = interactiveInput && size.cols > lastClientCols;
    if (size.rows <= rows && !wide) return;
    scheduleResize({ cols: interactiveInput ? 0 : size.cols, rows: Math.min(size.rows, rows) });
  };

  // ---- Wiring ----------------------------------------------------------------
  listen(terminalElement, "scroll", syncFollowOutput);

  for (const button of streamRefreshButtons) {
    listen(button, "click", (event) => {
      if (embedded && !host.hasAttribute("active")) return;
      event.preventDefault();
      setRefreshing(true);
      notifyInfo("Reconnecting to the terminal…");
      void refreshStream().catch(() => {
        setRefreshing(false);
        notifyError("Could not reconnect to the terminal.");
      });
    });
  }

  listen(window, "resize", () => scheduleResize());
  let observedWidth = 0;
  let observedHeight = 0;
  const widthObserver = new ResizeObserver(() => {
    // The rows come from the box, so the height is as much a resize as the
    // width is. The mount's own first measurement is not one, an embedded
    // island starts on it.
    const width = host.clientWidth;
    const height = host.clientHeight;
    if (width === observedWidth && height === observedHeight) return;
    const initial = observedWidth === 0 && observedHeight === 0;
    observedWidth = width;
    observedHeight = height;
    if (width > 0 && (!initial || embedded)) scheduleResize();
  });
  widthObserver.observe(host);
  listen(document, "dc:theme", () => {
    if (AUTO_THEMES[themeOverride]) {
      applyTheme();
      if (!follow) pushTheme();
    }
  });
  listen(document, "terminal-setting-change", (event) => {
    if (event.detail?.setting === "theme") {
      themeOverride = String(event.detail.value || DEFAULT_THEME);
      applyTheme();
      if (!follow) pushTheme();
      return;
    }
    if (event.detail?.setting === "font-size") {
      fontSizeOverride = Number(event.detail.value) || DEFAULT_FONT_SIZE;
    } else {
      return;
    }
    followSettingResize = Date.now();
    scheduleResize();
  });

  measureElementObserver = new MutationObserver((records) => {
    for (const record of records) {
      for (const node of record.addedNodes) {
        hostMeasureElement(node);
      }
    }
  });
  measureElementObserver.observe(document.body, { childList: true });
  hostMeasureElements();

  listen(window, "beforeunload", () => {
    source?.close();
    if (resizeTimer !== null) {
      window.clearTimeout(resizeTimer);
    }
    measureElementObserver?.disconnect();
    widthObserver.disconnect();
  });

  syncFollowOutput();
  // Initial connect; a real failure surfaces through the stream's own handlers.
  if (!embedded) void performResize().catch(() => {});

  return () => {
    ac.abort();
    source?.close();
    measureElementObserver?.disconnect();
    widthObserver.disconnect();
    if (resizeTimer !== null) window.clearTimeout(resizeTimer);
    if (refreshTimer !== null) window.clearTimeout(refreshTimer);
    window.setTimeout(() => term.dispose());
  };
}

class TerminalAttach extends HTMLElement {
  connectedCallback() {
    if (this.inited) return;
    this.inited = true;
    this.teardown = initTerminalAttach(this);
  }

  disconnectedCallback() {
    queueMicrotask(() => {
      if (this.isConnected) return;
      this.teardown?.();
      this.teardown = null;
      this.inited = false;
    });
  }
}

customElements.define("terminal-attach", TerminalAttach);
