// The copy button of a fenced code block in a thread (codeCopy in
// internal/markdown). The listeners are on the document and serve every
// thread on the page.

import { copyText } from "@dc/dom";
import { notifyError } from "@dc/toast";

const BUTTON = "[data-code-copy]";
const COPIED_MS = 1500;

let pressed = null;

const buttonAt = (target) => (target instanceof Element ? target.closest(BUTTON) : null);

function codeOf(button) {
  const box = button.closest("pre");
  const code = box.querySelector("code");
  const tail = code.querySelector("[data-assistant-tail]");
  const text = tail && box.dataset.codeOpen ? openCode(JSON.parse(box.dataset.codeOpen), tail) : code.textContent;
  return text.replace(/\n$/, "");
}

// While an answer is written, the text since the last render stands as raw
// Markdown in the open block. openCode reads it from the start of the line the
// render ended in, with what the server says about the block (openCode in
// internal/markdown). It takes the marks of the quotes and lists around the
// block off each line. The code ends at the closing fence, at a last line that
// can still become one, or where a quote or a list ends.
function openCode({ in: around, fence, indent, line }, tail) {
  const rendered = tail.previousSibling?.data ?? "";
  const closing = new RegExp(`^ {0,3}${fence[0]}{${fence.length},}\\s*$`);
  const closingSoon = new RegExp(`^ {0,3}${fence[0]}+$`);
  const lines = (line + tail.textContent).split("\n");
  let text = rendered.slice(0, rendered.lastIndexOf("\n") + 1);
  for (const [i, raw] of lines.entries()) {
    const last = i === lines.length - 1;
    const rest = inside(raw, around);
    if (!rest || closing.test(rest.text) || (last && closingSoon.test(rest.text))) break;
    text += dedent(rest, Math.min(indent, indentOf(rest))).text + (last ? "" : "\n");
  }
  return text;
}

// inside returns a raw line without the marks of the quotes and lists around the
// block, null when the line stands outside of them. In around, a quote is 0 and a
// list item the width of its indent.
function inside(raw, around) {
  let line = { text: raw, at: 0 };
  for (const width of around) {
    const indent = indentOf(line);
    if (width) {
      if (!line.text.trim()) return { text: "", at: 0 };
      if (indent < width) return null;
      line = dedent(line, width);
    } else {
      line = dedent(line, indent);
      if (indent > 3 || line.text[0] !== ">") return null;
      line = { text: line.text.slice(1), at: line.at + 1 };
      line = dedent(line, Math.min(1, indentOf(line)));
    }
  }
  return line;
}

const tabWidth = (at) => 4 - (at % 4);

function indentOf({ text, at }) {
  let width = 0;
  for (const char of text) {
    if (char === "\t") width += tabWidth(at + width);
    else if (char === " ") width += 1;
    else break;
  }
  return width;
}

function dedent({ text, at }, width) {
  const end = at + width;
  while (at < end) {
    const step = text[0] === "\t" ? tabWidth(at) : 1;
    text = " ".repeat(Math.max(0, at + step - end)) + text.slice(1);
    at = Math.min(end, at + step);
  }
  return { text, at };
}

function show(button, copied) {
  const label = copied ? "Copied" : "Copy code";
  button.toggleAttribute("data-copied", copied);
  button.title = label;
  button.setAttribute("aria-label", label);
  button.querySelector("i").className = copied ? "ti ti-check" : "ti ti-copy";
}

function showCopied(button) {
  window.clearTimeout(button.copiedTimer);
  show(button, true);
  button.copiedTimer = window.setTimeout(() => show(button, false), COPIED_MS);
}

async function copy(button) {
  if (await copyText(codeOf(button))) showCopied(button);
  else notifyError("Clipboard is not available.");
}

export function keepCopied(old, fresh) {
  const buttons = fresh.querySelectorAll(BUTTON);
  old?.querySelectorAll(BUTTON).forEach((button, i) => {
    if (buttons[i] && button.hasAttribute("data-copied")) showCopied(buttons[i]);
  });
}

document.addEventListener("click", (event) => {
  const button = buttonAt(event.target);
  if (button) void copy(button);
});
// A press keeps the selection and the focus of the message box.
document.addEventListener("mousedown", (event) => {
  if (buttonAt(event.target)) event.preventDefault();
});
// The end of an answer replaces its bubble. A press that began on the old
// button then gets no click, so its pointerup copies.
document.addEventListener("pointerdown", (event) => { pressed = buttonAt(event.target); }, { capture: true });
document.addEventListener("pointerup", (event) => {
  const button = pressed && !pressed.isConnected ? buttonAt(document.elementFromPoint(event.clientX, event.clientY)) : null;
  pressed = null;
  if (button) void copy(button);
}, { capture: true });
