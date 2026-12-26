// The code editor over a script's text field (dc-script-field), for the runners
// that write a script. It runs nowhere on its own.
const editorOf = (field) => `${field} + dc-script-field .cm-content`;

// writeScript replaces the whole script through the editor, by a paste as a user
// does it, and waits until the field of the form holds it.
async function writeScript(page, field, text, { touch = false } = {}) {
  const editor = page.locator(editorOf(field));
  if (touch) await editor.tap();
  else await editor.click();
  await page.keyboard.press("ControlOrMeta+A");
  if (text) {
    await editor.evaluate((el, value) => {
      const clipboardData = new DataTransfer();
      clipboardData.setData("text/plain", value);
      el.dispatchEvent(new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true }));
    }, text);
  } else {
    await page.keyboard.press("Delete");
  }
  await page.waitForFunction(([sel, value]) => document.querySelector(sel).value === value, [field, text]);
}

// scriptLook reads what the user sees of the field: the editor, or the text field.
const scriptLook = (page, field) => page.evaluate((sel) => {
  const text = document.querySelector(sel);
  const host = text.nextElementSibling.querySelector("[data-script-editor]");
  const content = host.querySelector(".cm-content");
  const probe = document.createElement("i");
  probe.style.color = "var(--tblr-form-invalid-border-color)";
  text.parentElement.append(probe);
  const red = getComputedStyle(probe).color;
  probe.remove();
  const editor = !!content?.getClientRects().length;
  // The border fades to its color.
  for (const el of [text, host]) for (const fade of el.getAnimations()) fade.finish();
  const box = (editor ? host : text).getBoundingClientRect();
  return {
    editor,
    field: text.getBoundingClientRect().width > 1,
    red: getComputedStyle(editor ? host : text).borderTopColor === red,
    invalid: (editor ? content : text).getAttribute("aria-invalid") === "true",
    colors: new Set([...host.querySelectorAll(".cm-line span")].map((el) => getComputedStyle(el).color)).size,
    height: Math.round(box.height),
  };
}, field);

module.exports = { editorOf, writeScript, scriptLook };
