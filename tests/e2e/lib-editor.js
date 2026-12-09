// The editor's helpers for the tests/e2e Playwright scripts: the caret of a
// text box, the voice stub and the line comment threads of a code view.
// lib.js exports them along with the rest, a script requires "./lib" alone.
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// caretShown reads whether the caret's line of a textarea stands inside the
// part of its text the box shows. The line is measured on a hidden twin
// textarea in the box's computed style that holds the text before the caret,
// so the engine wraps it the way it wraps the box, and the app's own reading
// of the caret plays no part in it.
function caretShown(target, selector) {
  return target.evaluate((sel) => {
    const box = document.querySelector(sel);
    if (!box) return { missing: true };
    const style = getComputedStyle(box);
    const twin = document.createElement("textarea");
    for (const name of style) twin.style.setProperty(name, style.getPropertyValue(name));
    Object.assign(twin.style, { position: "absolute", top: "0", left: "0", visibility: "hidden", height: "0", minHeight: "0", maxHeight: "none", width: `${box.offsetWidth}px` });
    document.body.append(twin);
    twin.value = box.value.slice(0, box.selectionDirection === "backward" ? box.selectionStart : box.selectionEnd);
    const end = twin.scrollHeight;
    twin.value += "\n";
    const line = twin.scrollHeight - end;
    twin.remove();
    const bottom = end - parseFloat(style.paddingBottom);
    const top = bottom - line;
    return {
      shown: top >= box.scrollTop - 1 && bottom <= box.scrollTop + box.clientHeight + 1,
      scrolls: style.overflowY === "auto" && box.scrollHeight > box.clientHeight,
      caret: [Math.round(top), Math.round(bottom)],
      view: [Math.round(box.scrollTop), Math.round(box.scrollTop + box.clientHeight)],
    };
  }, selector);
}

// caretWalk writes into a growing textarea past its cap the ways a hand does:
// line by line with newline (Shift+Enter where Enter sends), new lines in the
// middle, a paste of many lines and Backspace, then lines set by code with an
// input event, which no engine follows with a reveal of its own. After every
// step it reads caretShown and returns the steps that hid the caret. A page
// that may not write the clipboard pastes through the engine's text insertion.
async function caretWalk(target, selector, newline = "Enter") {
  const hidden = [];
  let steps = 0;
  const check = async (what) => {
    steps += 1;
    const got = await caretShown(target, selector);
    if (!got.shown) hidden.push(`${what}: caret ${got.caret} outside ${got.view}`);
    return got;
  };
  await target.fill(selector, "");
  await target.click(selector);
  let lines = 0;
  for (let past = 0; past < 5 && lines < 80;) {
    lines += 1;
    if (lines > 1) {
      await target.keyboard.press(newline);
      await check(`${newline} after line ${lines - 1}`);
    }
    await target.keyboard.type(`line ${lines}`);
    if ((await check(`line ${lines}`)).scrolls) past += 1;
  }
  for (let i = 0; i < 3; i += 1) await target.keyboard.press("ArrowUp");
  for (let i = 1; i <= 8; i += 1) {
    await target.keyboard.press(newline);
    await check(`${newline} ${i} in the middle`);
  }
  await target.keyboard.press("ControlOrMeta+End");
  const paste = Array.from({ length: 30 }, (_, i) => `pasted ${i + 1}`).join("\n");
  const before = await target.inputValue(selector);
  const written = await target.evaluate((text) => navigator.clipboard.writeText(text).then(() => true, () => false), paste);
  if (written) await target.keyboard.press("ControlOrMeta+V");
  else await target.keyboard.insertText(paste);
  const after = await target.inputValue(selector);
  if (after !== before + paste) throw new Error(`the paste did not land at the end: ${JSON.stringify(after.slice(-40))}`);
  await check("paste");
  for (let i = 1; i <= 12; i += 1) {
    await target.keyboard.press("Backspace");
    await check(`Backspace ${i}`);
  }
  const put = (line, text) => target.evaluate(({ sel, line, text }) => {
    const box = document.querySelector(sel);
    const at = line ? box.value.split("\n").slice(0, line).join("\n").length : box.value.length;
    box.setRangeText(text, at, at, "end");
    box.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "insertText", data: text }));
  }, { sel: selector, line, text });
  for (let i = 1; i <= 4; i += 1) {
    await put(0, `\ncoded ${i}`);
    await check(`line ${i} set by code at the end`);
  }
  await put(3, "\ncoded after line 3");
  await check("a line set by code after line 3");
  return { steps, lines, pasted: written ? "clipboard" : "insertText", hidden };
}

// stubMicrophone stands a WebAudio tone in for the microphone, so a recording
// runs in a headless browser with no device, and answerSTT answers the
// transcription route with a fixed message, so no speech engine ever starts.
async function stubMicrophone(page) {
  await page.evaluate(() => {
    navigator.mediaDevices.getUserMedia = async () => {
      const audio = new AudioContext();
      await audio.resume().catch(() => {});
      const tone = audio.createOscillator();
      const out = audio.createMediaStreamDestination();
      tone.connect(out);
      tone.start();
      return out.stream;
    };
  });
}

function answerSTT(route) {
  return route.fulfill({
    status: 200,
    contentType: "application/json",
    body: JSON.stringify({ text: "MAGIC spoken words" }),
  });
}

// The editor's line comment threads stand under their lines
// (@dc/editor-threads): a press on a line number folds the line's threads in
// or out, or opens the field of a new comment there. A click right after a
// menu closed is swallowed, so a press waits a beat first. lineThread is the
// card under a line of the thread a note with text belongs to, lineField the
// field of a new comment under line n, seen what really shows: a box and no
// style hiding it.
const lineNumber = (page, n) => page.locator(".cm-lineNumbers .cm-gutterElement:visible").filter({ hasText: new RegExp(`^${n}$`) }).first();
async function pressLine(page, n, { tap = false } = {}) {
  await sleep(400);
  if (tap) await lineNumber(page, n).tap();
  else await lineNumber(page, n).click();
}
const lineThread = (page, text) => page.locator(".cm-content [data-line-thread]").filter({ has: page.locator("[data-comment-note-text]", { hasText: text }) });
const lineField = (page, n) => page.locator(`.cm-content [data-line-block="${n}"] [data-line-comment-form]`);
const seen = (locator) => locator.first().evaluate((el) => {
  const box = el.getBoundingClientRect();
  return box.width > 0 && box.height > 0 && !!el.checkVisibility?.({ visibilityProperty: true, opacityProperty: true });
}, null, { timeout: 2000 }).catch(() => false);

// longPress holds a finger on what locator names until the row menus' long
// press opens the menu (@dc/contextmenu wireRowMenus), then lifts it. It goes
// by pointer events alone, WebKit constructs no Touch.
async function longPress(page, locator) {
  const fire = (type) => locator.evaluate((el, t) => {
    const r = el.getBoundingClientRect();
    el.dispatchEvent(new PointerEvent(t, { bubbles: true, cancelable: true, pointerId: 4, pointerType: "touch", isPrimary: true, clientX: r.x + r.width / 2, clientY: r.y + r.height / 2 }));
  }, type);
  await fire("pointerdown");
  await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 4000 });
  await fire("pointerup");
}

// threadCard reads the card of the thread a note with text belongs to, under
// its line or in the editor's dialog, every part by its box: where it stands,
// its title, Resolved, its notes (" +buttons" where a note offers any), what
// it offers (Reply, Resolve, the reply form with its button, hint and switch)
// and its forge link.
const threadCard = (page, text) => page.locator("[data-line-thread]").filter({ has: page.locator("[data-comment-note-text]", { hasText: text }) }).first();
const readThread = (page, text) => threadCard(page, text).evaluate((c) => {
  const shown = (el) => !!el && getComputedStyle(el).display !== "none" && getComputedStyle(el).visibility !== "hidden" && el.getBoundingClientRect().height > 0;
  const q = (sel) => c.querySelector(sel);
  const dialog = c.closest("[data-editor-comment-modal]");
  const row = q("[data-line-thread-reply-resolve]")?.closest("label");
  const box = c.getBoundingClientRect();
  return {
    open: shown(c), line: c.closest("[data-line-block]")?.dataset.lineBlock || "",
    title: dialog ? dialog.querySelector("[data-editor-comment-title]").textContent.trim() : q("[data-line-thread-kind]")?.textContent.trim() || "",
    place: dialog && shown(dialog.querySelector("[data-editor-comment-place]")) ? dialog.querySelector("[data-editor-comment-place]").textContent.trim() : "",
    author: shown(q("[data-line-thread-resolved]")) ? "Resolved" : "",
    notes: [...c.querySelectorAll("[data-comment-note]")].map((n) => `${n.querySelector("[data-comment-note-author]").textContent.trim()}: ${n.querySelector("[data-comment-note-text]").textContent}${n.querySelector("button") ? " +buttons" : ""}`),
    reply: shown(q("[data-line-thread-reply-open]")), resolveButton: shown(q("[data-line-thread-resolve]")), remove: shown(q("[data-line-thread-delete]")),
    field: shown(q("[data-line-thread-reply-text]")), text: q("[data-line-thread-reply-text]")?.value || "", invalid: !!q("[data-line-thread-reply-text].is-invalid"),
    save: shown(q("[data-line-thread-reply]")) ? q("[data-line-thread-reply-send]").textContent.trim() : "",
    hint: shown(q("[data-line-thread-reply] .form-hint")) ? q("[data-line-thread-reply] .form-hint").textContent.trim() : "",
    resolve: shown(row), resolveRight: row ? row.getBoundingClientRect().right : 0,
    link: shown(q("[data-line-thread-forge]")) ? { text: q("[data-line-thread-forge]").getAttribute("aria-label"), href: q("[data-line-thread-forge]").getAttribute("href"), target: q("[data-line-thread-forge]").getAttribute("target") } : null,
    left: box.left, right: box.right, inner: window.innerWidth,
  };
});

module.exports = {
  caretWalk, stubMicrophone, answerSTT,
  lineNumber, pressLine, lineThread, lineField, seen, threadCard, readThread, longPress,
};
