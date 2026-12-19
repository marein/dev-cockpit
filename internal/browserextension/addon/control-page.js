// Runs in a tab opened for control, in the extension's own world: the page
// sees none of it. It goes into the tab as its source, so it holds no outside
// name.
export async function controlPage(op, arg) {
  "use strict";
  // The owner's session stands in the cockpit's tabs under every address it
  // answers on: its pages carry the meta, and the mark they leave in their
  // origin's storage names its fragments and JSON answers too. Checked in the
  // call that acts, so a redirect just before counts. Storage closed to a page
  // means a sandbox, whose forms send no session, or blocked cookies.
  function cockpit() {
    if (location.origin === arg.cockpit || document.querySelector('meta[name="dc-cockpit"]')) return true;
    try {
      return localStorage.getItem("dc-cockpit") !== null;
    } catch {
      return false;
    }
  }
  if (cockpit()) return { cockpit: true };
  // The worker asked the server of this origin whether it is a cockpit.
  if (arg.origin && location.origin !== arg.origin) return { moved: true };

  const ENTRIES = "__dcControlEntries";
  const FRESH = 250;
  const TEXT_TYPES = ["text", "search", "email", "url", "tel", "number", "password"];
  const BUTTON_TYPES = ["button", "submit", "reset", "image"];
  const ROLES = ["button", "link", "tab", "menuitem", "menuitemcheckbox", "menuitemradio", "checkbox", "radio", "switch", "option", "combobox", "textbox", "searchbox"];
  const ENTRY = "a[href], area[href], button, input, select, textarea, summary, [contenteditable], [role]";
  const FOCUSABLE = "a[href], area[href], button, input, select, textarea, iframe, summary, [tabindex], [contenteditable]";

  const squash = (value) => String(value == null ? "" : value).replace(/\s+/g, " ").trim();
  const cut = (text, n) => (text.length > n ? `${text.slice(0, n - 1)}…` : text);
  const seen = (el) => el.getClientRects().length > 0 && (typeof el.checkVisibility !== "function" || el.checkVisibility({ visibilityProperty: true }));
  const roleOf = (el) => squash(el.getAttribute("role")).split(" ")[0].toLowerCase();
  const textField = (el) => (el.localName === "input" && TEXT_TYPES.includes(el.type)) || el.localName === "textarea";
  const writable = (el) => textField(el) && !el.disabled && !el.readOnly;

  function host(el) {
    if (!el || !el.isContentEditable) return null;
    let top = el;
    while (top.parentElement && top.parentElement.isContentEditable) top = top.parentElement;
    return top;
  }

  function kindOf(el) {
    const tag = el.localName;
    if (tag === "a" || tag === "area") return el.hasAttribute("href") ? "link" : tag;
    if (tag === "input") {
      if (el.type === "password") return "password field";
      if (TEXT_TYPES.includes(el.type)) return "field";
      if (el.type === "checkbox" || el.type === "radio") return el.type;
      if (BUTTON_TYPES.includes(el.type)) return "button";
      return `${el.type} field`;
    }
    if (tag === "textarea") return "text area";
    if (tag === "select") return "select";
    if (tag === "button" || tag === "summary") return "button";
    const role = roleOf(el);
    if (role === "textbox" || role === "searchbox") return "field";
    if (ROLES.includes(role)) return role;
    if (host(el) === el) return "editable";
    if (el === document.body || el === document.documentElement) return "page";
    return tag;
  }

  function nameOf(el) {
    const by = squash(el.getAttribute("aria-label")) || squash((el.getAttribute("aria-labelledby") || "").split(/\s+/).filter(Boolean).map((id) => document.getElementById(id)?.innerText || "").join(" "));
    if (by) return by;
    if (el.labels && el.labels.length) {
      const label = squash([...el.labels].map((one) => one.innerText).join(" "));
      if (label) return label;
    }
    if (el.localName === "input" && BUTTON_TYPES.includes(el.type)) return squash(el.type === "image" ? el.alt : el.value);
    if (!textField(el) && el.localName !== "select" && el !== document.body && el !== document.documentElement) {
      const text = squash(el.innerText);
      if (text) return text;
    }
    return squash(el.getAttribute("placeholder")) || squash(el.getAttribute("title")) || squash(el.querySelector?.("img[alt]")?.getAttribute("alt")) || squash(el.getAttribute("name"));
  }

  const describe = (el) => ({ kind: kindOf(el), name: cut(nameOf(el), arg.maxName) });

  function entryOf(el) {
    const out = describe(el);
    if (typeof el.href === "string" && el.href) out.href = el.href.slice(0, arg.maxHref);
    if (el.disabled || el.getAttribute("aria-disabled") === "true") out.disabled = true;
    if (el.localName === "input" && (el.type === "checkbox" || el.type === "radio")) out.checked = el.checked;
    else if (el.getAttribute("aria-checked") === "true") out.checked = true;
    // A password's value never leaves the page, only whether it holds one.
    if (el.localName === "input" && el.type === "password") out.filled = el.value !== "";
    else if (el.localName === "select") out.value = cut([...el.selectedOptions].map((one) => squash(one.label || one.text)).join(", "), arg.maxValue);
    else if ((el.localName === "input" && !BUTTON_TYPES.includes(el.type) && el.type !== "checkbox" && el.type !== "radio") || el.localName === "textarea") out.value = cut(String(el.value), arg.maxValue);
    return out;
  }

  function read() {
    const all = document.body ? document.body.innerText || "" : "";
    const list = [];
    const entries = [];
    let more = false;
    for (const el of document.querySelectorAll(ENTRY)) {
      if ((el.localName === "input" && el.type === "hidden") || !seen(el)) continue;
      if (kindOf(el) === el.localName && el.localName !== "button" && el.localName !== "select") continue;
      if (list.length >= arg.maxEntries) {
        more = true;
        break;
      }
      list.push(el);
      entries.push(entryOf(el));
    }
    globalThis[ENTRIES] = list;
    return { url: location.href, title: String(document.title || "").slice(0, 500), text: all.slice(0, arg.maxText), entries, cut: more || all.length > arg.maxText };
  }

  function find() {
    if (arg.selector) {
      let found;
      try {
        found = [...document.querySelectorAll(arg.selector)];
      } catch {
        return { error: "The selector is not valid CSS, nothing was done." };
      }
      const shown = found.filter(seen);
      if (!shown.length) return { error: found.length ? "The element the selector finds is not shown, nothing was done." : "No element matches the selector, nothing was done." };
      if (shown.length > 1) return { error: `${shown.length} shown elements match the selector, nothing was done. Give one that finds a single element, or a number from your read.` };
      return { el: shown[0] };
    }
    const list = globalThis[ENTRIES];
    if (!Array.isArray(list)) return { error: "There is no read of the page the tab shows now, nothing was done. Read it again with extension-tab-read." };
    const el = list[arg.entry - 1];
    if (!el) return { error: `Your last read lists no element ${arg.entry}, nothing was done.` };
    if (!el.isConnected) return { error: `Element ${arg.entry} of your last read is gone from the page, nothing was done. Read it again.` };
    if (!seen(el)) return { error: `Element ${arg.entry} of your last read is not shown now, nothing was done.` };
    return { el };
  }

  function inView(el) {
    const box = () => [...el.getClientRects()].find((r) => r.width > 0 && r.height > 0);
    let r = box();
    if (!r || r.top < 0 || r.left < 0 || r.bottom > innerHeight || r.right > innerWidth) {
      el.scrollIntoView({ block: "center", inline: "center", behavior: "instant" });
      r = box();
    }
    return r;
  }

  function focused() {
    let el = document.activeElement || document.body;
    while (el && el.shadowRoot && el.shadowRoot.activeElement) el = el.shadowRoot.activeElement;
    return el || document.documentElement;
  }

  // The worker's yes holds for a moment. A pause past it means the page held
  // this script, behind a dialog for one, so it asks again before it goes on.
  const ext = typeof globalThis.browser?.runtime?.sendMessage === "function" ? globalThis.browser : globalThis.chrome;
  let confirmed = -Infinity;
  const fresh = () => Date.now() - confirmed < FRESH;

  async function live() {
    let yes = false;
    try {
      yes = (await ext.runtime.sendMessage({ type: "control-live", command: arg.command })) === true;
    } catch {
      yes = false;
    }
    confirmed = yes ? Date.now() : -Infinity;
    return yes;
  }

  // After the answer, so a dialog the page opens holds the page and not the
  // call.
  function later(work) {
    const channel = new MessageChannel();
    channel.port1.onmessage = () => {
      channel.port1.close();
      work();
    };
    channel.port2.postMessage(null);
  }

  function mouse(target, type, x, y, buttons) {
    const init = { bubbles: true, cancelable: true, composed: true, view: window, clientX: x, clientY: y, button: 0, buttons, detail: 1 };
    if (type.startsWith("pointer")) target.dispatchEvent(new PointerEvent(type, { ...init, pointerId: 1, pointerType: "mouse", isPrimary: true }));
    else target.dispatchEvent(new MouseEvent(type, init));
  }

  // A click lands where the user's would: on what lies at the middle of the
  // element, the answer names it.
  function click(el) {
    const r = inView(el);
    if (!r) return { error: "The element is not shown, nothing was clicked." };
    const x = Math.min(Math.max(r.left + r.width / 2, 0), innerWidth - 1);
    const y = Math.min(Math.max(r.top + r.height / 2, 0), innerHeight - 1);
    let hit = document.elementFromPoint(x, y);
    if (!hit) return { error: "Nothing lies at the middle of the element, nothing was clicked." };
    if (/^dc-extension-/.test(hit.localName)) return { error: "The user picks or draws in this tab now, nothing was clicked. Ask again once they are done." };
    while (hit.shadowRoot) {
      const inner = hit.shadowRoot.elementFromPoint(x, y);
      if (!inner || inner === hit) break;
      hit = inner;
    }
    later(async () => {
      if (!fresh() && !(await live())) return;
      for (const type of ["pointerover", "pointerenter", "mouseover", "mouseenter", "pointermove", "mousemove"]) mouse(hit, type, x, y, 0);
      mouse(hit, "pointerdown", x, y, 1);
      mouse(hit, "mousedown", x, y, 1);
      const takes = hit.closest(FOCUSABLE);
      if (takes && takes.isConnected) takes.focus({ preventScroll: true });
      mouse(hit, "pointerup", x, y, 0);
      mouse(hit, "mouseup", x, y, 0);
      mouse(hit, "click", x, y, 0);
    });
    const inside = hit === el || el.contains(hit) || (el.shadowRoot && el.shadowRoot.contains(hit));
    return { element: describe(hit), covered: inside ? null : describe(el) };
  }

  const CODES = { " ": "Space", Enter: "Enter", Tab: "Tab", Escape: "Escape", Backspace: "Backspace", Delete: "Delete", ArrowUp: "ArrowUp", ArrowDown: "ArrowDown", ArrowLeft: "ArrowLeft", ArrowRight: "ArrowRight", Home: "Home", End: "End", PageUp: "PageUp", PageDown: "PageDown" };
  const KEY_CODES = { Enter: 13, Tab: 9, Escape: 27, Backspace: 8, Delete: 46, ArrowUp: 38, ArrowDown: 40, ArrowLeft: 37, ArrowRight: 39, Home: 36, End: 35, PageUp: 33, PageDown: 34, " ": 32 };

  function keyInit(key) {
    const char = [...key.key].length === 1;
    const code = CODES[key.key] || (/^[a-z]$/i.test(key.key) ? `Key${key.key.toUpperCase()}` : /^[0-9]$/.test(key.key) ? `Digit${key.key}` : "");
    const keyCode = KEY_CODES[key.key] || (char ? key.key.toUpperCase().charCodeAt(0) : 0);
    return { key: key.key, code, keyCode, which: keyCode, bubbles: true, cancelable: true, composed: true, view: window, shiftKey: key.shift, ctrlKey: key.ctrl, altKey: key.alt, metaKey: key.meta };
  }

  function insert(el, text) {
    if (document.execCommand("insertText", false, text)) return true;
    if (!textField(el)) return false;
    const start = el.selectionStart ?? el.value.length;
    const end = el.selectionEnd ?? el.value.length;
    const value = el.value.slice(0, start) + text + el.value.slice(end);
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), "value").set.call(el, value);
    el.dispatchEvent(new InputEvent("input", { bubbles: true, composed: true, inputType: "insertText", data: text }));
    return true;
  }

  // One key as a user's: keydown, keypress for a character or Enter, what the
  // browser does with it unless the page prevents it, keyup. Returns whether
  // it went in.
  function stroke(key, act) {
    const init = keyInit(key);
    const at = focused();
    let go = at.dispatchEvent(new KeyboardEvent("keydown", init));
    if (go && ([...key.key].length === 1 || key.key === "Enter") && !key.ctrl && !key.meta) go = at.dispatchEvent(new KeyboardEvent("keypress", { ...init, charCode: init.keyCode }));
    if (go) act(at);
    focused().dispatchEvent(new KeyboardEvent("keyup", init));
    return go;
  }

  async function typeIn(el) {
    const field = el.localName === "label" && el.control ? el.control : el;
    const edit = host(field);
    if (!textField(field) && !edit) return { error: "The element takes no text, nothing was typed." };
    if (!edit && !writable(field)) return { error: "The field is disabled or read only, nothing was typed." };
    if (field.localName === "input" && /[\r\n]/.test(arg.text)) return { error: "A field of one line takes no line break, nothing was typed. Press Enter with extension-tab-press." };
    const target = edit || field;
    if (!inView(target)) return { error: "The field is not shown, nothing was typed." };
    target.focus({ preventScroll: true });
    if (focused() !== target && !(edit && edit.contains(focused()))) return { error: "The field does not take the focus, nothing was typed." };
    if (edit) {
      const range = document.createRange();
      range.selectNodeContents(edit);
      if (!arg.clear) range.collapse(false);
      const selection = getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
    } else if (arg.clear) {
      field.select();
    } else {
      try {
        field.setSelectionRange(field.value.length, field.value.length);
      } catch {
        // Email and number fields have no caret to set, insert puts the text at the end.
      }
    }
    if (arg.clear && (edit ? edit.textContent : field.value)) document.execCommand("delete");
    let typed = 0;
    for (const char of arg.text) {
      if (!fresh() && !(await live())) return { calledOff: true, typed };
      const key = { key: char === "\n" ? "Enter" : char === "\t" ? "Tab" : char, shift: /^[A-Z]$/.test(char), ctrl: false, alt: false, meta: false };
      if (stroke(key, () => insert(target, char))) typed += 1;
    }
    return { element: describe(field), typed };
  }

  function moveFocus(step) {
    let scope = document;
    try {
      scope = document.querySelector("dialog:modal") || document;
    } catch {
      scope = document;
    }
    const order = [];
    const rest = [];
    for (const el of scope.querySelectorAll(FOCUSABLE)) {
      const index = el.isContentEditable && host(el) === el && !el.hasAttribute("tabindex") ? 0 : el.tabIndex;
      if (index < 0 || el.disabled || (el.localName === "input" && el.type === "hidden") || el.closest("[inert]") || !seen(el)) continue;
      (index > 0 ? order : rest).push({ el, index });
    }
    order.sort((a, b) => a.index - b.index);
    const all = [...order, ...rest].map((one) => one.el);
    if (!all.length) return;
    const now = all.indexOf(focused());
    const next = all[now < 0 ? (step > 0 ? 0 : all.length - 1) : (now + step + all.length) % all.length];
    next.focus();
    if (writable(next)) next.select();
  }

  function submit(el) {
    const form = el.form;
    const button = [...form.elements].find((one) => one.type === "submit" && (one.localName === "button" || one.localName === "input"));
    if (button) {
      if (!button.disabled) button.click();
      return;
    }
    const blocking = [...form.elements].filter((one) => one.localName === "input" && !BUTTON_TYPES.includes(one.type) && !["checkbox", "radio", "hidden", "file", "range", "color"].includes(one.type));
    if (blocking.length <= 1) form.requestSubmit();
  }

  function caret(el, key) {
    const edit = host(el);
    const selection = getSelection();
    if (edit && selection.modify) {
      const back = key.key === "ArrowLeft" || key.key === "ArrowUp" || key.key === "Home";
      const unit = key.key === "Home" || key.key === "End" ? "lineboundary" : key.key === "ArrowUp" || key.key === "ArrowDown" ? "line" : key.ctrl || key.alt ? "word" : "character";
      selection.modify(key.shift ? "extend" : "move", back ? "backward" : "forward", unit);
      return true;
    }
    if (!textField(el) || el.selectionStart === null || key.key === "ArrowUp" || key.key === "ArrowDown") return false;
    const backward = el.selectionDirection === "backward";
    const anchor = backward ? el.selectionEnd : el.selectionStart;
    let point = backward ? el.selectionStart : el.selectionEnd;
    const length = el.value.length;
    if (key.key === "Home") point = 0;
    else if (key.key === "End") point = length;
    else if (!key.shift && el.selectionStart !== el.selectionEnd) point = key.key === "ArrowLeft" ? el.selectionStart : el.selectionEnd;
    else point = Math.min(length, Math.max(0, point + (key.key === "ArrowLeft" ? -1 : 1)));
    if (key.shift) el.setSelectionRange(Math.min(anchor, point), Math.max(anchor, point), point < anchor ? "backward" : "forward");
    else el.setSelectionRange(point, point);
    return true;
  }

  function choose(el, step) {
    if (el.localName !== "select" || el.multiple) return false;
    let i = el.selectedIndex + step;
    while (i >= 0 && i < el.options.length && el.options[i].disabled) i += step;
    if (i < 0 || i >= el.options.length) return true;
    el.selectedIndex = i;
    el.dispatchEvent(new Event("input", { bubbles: true, composed: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
    return true;
  }

  function scroll(key) {
    const page = Math.max(40, innerHeight * 0.875);
    const by = { ArrowUp: [0, -40], ArrowDown: [0, 40], ArrowLeft: [-40, 0], ArrowRight: [40, 0], PageUp: [0, -page], PageDown: [0, page], " ": [0, key.shift ? -page : page] }[key.key];
    if (by) window.scrollBy({ left: by[0], top: by[1], behavior: "instant" });
    else if (key.key === "Home") window.scrollTo({ top: 0, behavior: "instant" });
    else if (key.key === "End") window.scrollTo({ top: document.documentElement.scrollHeight, behavior: "instant" });
  }

  function escape() {
    let open = null;
    try {
      open = document.querySelector("dialog:modal");
    } catch {
      open = null;
    }
    if (open) {
      if (open.dispatchEvent(new Event("cancel", { cancelable: true }))) open.close();
      return;
    }
    const pops = [...document.querySelectorAll("[popover]")].filter((one) => one.getAttribute("popover") !== "manual" && one.matches(":popover-open"));
    if (pops.length) pops[pops.length - 1].hidePopover();
  }

  // What the browser does with a key it was not kept from.
  function act(el, key) {
    const mod = key.ctrl || key.meta;
    const editing = writable(el) || Boolean(host(el));
    switch (key.key) {
      case "Enter":
        if (mod) return;
        if (el.localName === "textarea" || (host(el) && !textField(el))) {
          if (el.localName === "textarea") insert(el, "\n");
          else document.execCommand(key.shift ? "insertLineBreak" : "insertParagraph");
        } else if (el.localName === "input" && el.form && !BUTTON_TYPES.includes(el.type)) submit(el);
        else if (el.matches("a[href], area[href], button, summary, input")) el.click();
        return;
      case "Tab":
        return moveFocus(key.shift ? -1 : 1);
      case "Escape":
        return escape();
      case "Backspace":
      case "Delete":
        if (editing) document.execCommand(key.key === "Backspace" ? "delete" : "forwardDelete");
        return;
      case "ArrowUp":
      case "ArrowDown":
        if (choose(el, key.key === "ArrowUp" ? -1 : 1) || caret(el, key) || editing) return;
        return scroll(key);
      case "ArrowLeft":
      case "ArrowRight":
      case "Home":
      case "End":
        if (caret(el, key) || editing) return;
        return scroll(key);
      case "PageUp":
      case "PageDown":
        if (!editing) scroll(key);
        return;
      case " ":
        if (editing) insert(el, " ");
        else if (el.matches("button, summary, input[type=checkbox], input[type=radio], input[type=button], input[type=submit], input[type=reset]")) el.click();
        else scroll(key);
        return;
      default:
        if (mod && !key.alt && key.key.toLowerCase() === "a") {
          if (textField(el)) el.select();
          else getSelection().selectAllChildren(host(el) || document.body);
        } else if (!mod && !key.alt && editing && [...key.key].length === 1) insert(el, key.shift && /^[a-z]$/.test(key.key) ? key.key.toUpperCase() : key.key);
    }
  }

  function press() {
    const first = focused();
    later(async () => {
      for (const key of arg.keys) {
        if (!fresh() && !(await live())) return;
        stroke(key, (el) => act(el, key));
      }
    });
    return { element: describe(first) };
  }

  // One look, the worker asks again. A text counts as the page shows it,
  // without case or how its lines break, and names the innermost element
  // that holds it.
  function waitCheck() {
    if (!document.body) return { met: false };
    const norm = (value) => squash(value).toLowerCase();
    let el = null;
    let met;
    if (arg.selector) {
      try {
        el = [...document.querySelectorAll(arg.selector)].find(seen) || null;
      } catch {
        return { error: "The selector is not valid CSS, nothing was waited for." };
      }
      met = Boolean(el);
    } else {
      const needle = norm(arg.text);
      const holds = (one) => norm(one.innerText).includes(needle);
      met = holds(document.body);
      if (met) {
        el = document.body;
        for (let next = el; next; ) {
          next = [...el.children].find((one) => seen(one) && holds(one)) || null;
          if (next) el = next;
        }
      }
    }
    if (arg.gone) met = !met;
    const named = met && !arg.gone && el && el !== document.body ? describe(el) : null;
    return { met, element: named, url: location.href, title: String(document.title || "").slice(0, 500) };
  }

  // What the wheel turns over the middle of the window: the innermost element
  // there that can still scroll that way, else the page.
  function scroller() {
    let el = document.elementFromPoint(innerWidth / 2, innerHeight / 2);
    while (el && el !== document.documentElement) {
      const overflow = getComputedStyle(el).overflowY;
      const room = arg.up ? el.scrollTop > 0 : el.scrollTop + el.clientHeight < el.scrollHeight - 1;
      if ((overflow === "auto" || overflow === "scroll" || overflow === "overlay") && room) return el;
      el = el.parentElement || el.getRootNode().host || null;
    }
    return null;
  }

  function place(el) {
    if (el) return { top: Math.round(el.scrollTop), height: el.scrollHeight, view: el.clientHeight };
    const root = document.scrollingElement || document.documentElement;
    return { top: Math.round(scrollY), height: root.scrollHeight, view: innerHeight };
  }

  function scrollPage() {
    const at = { url: location.href, title: String(document.title || "").slice(0, 500) };
    if (arg.entry || arg.selector) {
      const found = find();
      if (found.error) return found;
      found.el.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" });
      return { ...at, element: describe(found.el) };
    }
    const el = scroller();
    const before = place(el).top;
    const by = Math.max(40, (el ? el.clientHeight : innerHeight) * 0.875);
    (el || window).scrollBy({ top: arg.up ? -by : by, behavior: "instant" });
    const now = place(el);
    return { ...at, element: el ? describe(el) : null, scroll: { ...now, moved: now.top - before } };
  }

  function shown() {
    return new Promise((resolve) => {
      const t0 = Date.now();
      const done = () => resolve({ visible: document.visibilityState === "visible" });
      const wait = () => {
        if (document.visibilityState === "visible") {
          const bound = setTimeout(done, 1000);
          requestAnimationFrame(() => requestAnimationFrame(() => {
            clearTimeout(bound);
            done();
          }));
        } else if (Date.now() - t0 > 3000) done();
        else setTimeout(wait, 50);
      };
      wait();
    });
  }

  switch (op) {
    case "look": {
      const at = focused();
      return { focus: at === document.body || at === document.documentElement ? null : describe(at) };
    }
    case "read":
      return read();
    case "wait":
      return waitCheck();
    case "scroll":
      if (!(await live())) return { calledOff: true };
      return scrollPage();
    case "click":
    case "type":
    case "press": {
      if (!(await live())) return { calledOff: true };
      if (op === "press") return press();
      const found = find();
      if (found.error) return found;
      return op === "click" ? click(found.el) : typeIn(found.el);
    }
    case "probe":
      return fetch(new URL(arg.path, location.origin), { credentials: "omit", redirect: "manual", cache: "no-store", referrerPolicy: "no-referrer", signal: AbortSignal.timeout(arg.wait) }).then(
        (response) => ({ realm: response.headers.get("WWW-Authenticate") || "" }),
        () => ({ error: "The server did not answer." }),
      );
    case "shown":
      return shown();
    case "flush":
      dispatchEvent(new Event("dc-extension-console-flush"));
      return ext.runtime.sendMessage({ type: "console-landed" }).then(() => ({}), () => ({}));
    default:
      return { error: "The extension does not know that command. Ask the user to update it." };
  }
}
