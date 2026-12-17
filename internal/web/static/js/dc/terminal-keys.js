import { get } from "@dc/store";

const OPTION_MODES = new Set(["off", "left", "both"]);

// isMac follows xterm.js, which reads the Option key as a Mac's by this rule.
export function isMac() {
  return ["Macintosh", "MacIntel", "MacPPC", "Mac68K"].includes(navigator.platform);
}

// xterm.js turns Option into Meta only for both keys at once, and the event of
// a letter does not tell which Option key is down. The keydown and keyup of
// the Option key itself do, so they are followed on the window, where every
// terminal of the page sees them. A key without Alt, a blur or a switch away
// drops them, so a missed keyup never leaves Option sending Alt.
function optionAsAlt(term, signal) {
  if (!isMac()) {
    return () => {};
  }
  const setting = document.querySelector('terminal-setting-select[setting="option-alt"]');
  const readMode = (value) => (OPTION_MODES.has(value) ? value : "off");
  let mode = setting ? readMode(get(setting.getAttribute("storage-key") || "", "") || setting.getAttribute("default-value")) : "off";
  const down = new Set();
  const track = (event) => {
    if (event.code === "AltLeft" || event.code === "AltRight") {
      if (event.type === "keydown") down.add(event.code);
      else down.delete(event.code);
    } else if (!event.altKey) {
      down.clear();
    }
  };
  window.addEventListener("keydown", track, { capture: true, signal });
  window.addEventListener("keyup", track, { capture: true, signal });
  window.addEventListener("blur", () => down.clear(), { signal });
  document.addEventListener("terminal-setting-change", (event) => {
    if (event.detail?.setting === "option-alt") mode = readMode(String(event.detail.value));
  }, { signal });
  return (event) => {
    term.options.macOptionIsMeta = event.altKey && (mode === "both" || (mode === "left" && down.has("AltLeft")));
  };
}

// keyHandler reads a key before xterm.js encodes it, false keeps it from xterm.
export function keyHandler(term, host, signal, followCursor) {
  const optionKey = optionAsAlt(term, signal);
  const control = (event, name) => {
    event.preventDefault();
    host.dispatchEvent(new CustomEvent("terminal-control", { bubbles: true, detail: { control: name } }));
    followCursor();
    return false;
  };
  return (event) => {
    if (event.type !== "keydown") {
      return true;
    }
    optionKey(event);
    if (event.key === "Enter" && event.shiftKey
      && !event.ctrlKey && !event.metaKey && !event.altKey && !event.isComposing) {
      return control(event, "shift-enter");
    }
    // Ctrl+Home and Ctrl+End go as controls like Shift+Enter: the server
    // sends what the program understands as the jump to the start or the end.
    if (event.ctrlKey && !event.shiftKey && !event.metaKey && !event.altKey
      && (event.key === "Home" || event.key === "End")) {
      return control(event, event.key === "Home" ? "ctrl-page-top" : "ctrl-page-bottom");
    }
    // Ctrl/Cmd+C with a selection copies through the browser instead of sending
    // ^C; everything else goes to the program (Ctrl+C with no selection stays
    // SIGINT, and paste keeps flowing through xterm's own paste handling).
    if ((event.ctrlKey || event.metaKey) && (event.key === "c" || event.key === "C") && term.hasSelection()) {
      return false;
    }
    return true;
  };
}
