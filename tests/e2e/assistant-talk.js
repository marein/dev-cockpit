const L = require("./lib");
const { assert, sleep, BASE } = L;

// Not a runner of its own: assistant.js runs these. The Auto-submit recordings
// switch of Settings › Assistants › Voice: on without a stored value, off
// stored by the form and taken over by an assistant that stands open on a
// phone without a reload. Off, a held recording on the phone and a locked one
// on the desktop land in the message box after what stands there, focused
// with the caret at the end, sent by nobody and saved as the draft; a finger
// held on the send face and Alt Alt over words record more onto the text,
// while a tap on that send still sends. A recording thrown away by a tap or by
// the trash is over at once, a press right after it starts the next one, and
// no microphone stays open. An empty transcript inserts and sends nothing
// either way, and back on a recording is sent again. The recorder runs on
// lib.js's WebAudio tone and the runner answers /stt itself.

const BOX = "dc-assistant [data-assistant-input]";
const SEND = "dc-assistant [data-assistant-send]";
const SPOKEN = "MAGIC spoken words";

async function setAutoSubmit(page, on) {
  await page.goto(`${BASE}/settings/assistant/voice`, { waitUntil: "domcontentloaded" });
  const box = page.locator("#voice-auto-submit");
  await box.waitFor({ state: "visible", timeout: 10000 });
  if ((await box.isChecked()) !== on) await box.click();
  await page.click('#settings-assistant-voice button[type="submit"]');
  await page.waitForFunction(() => document.body.innerText.includes("Settings saved."), null, { timeout: 8000 });
}

function boxState(page) {
  return page.evaluate((sel) => {
    const box = document.querySelector(sel);
    return {
      value: box.value,
      focused: document.activeElement === box,
      caret: [box.selectionStart, box.selectionEnd],
      end: box.value.length,
    };
  }, BOX);
}

function userCount(page) {
  return page.locator('[data-role="user"]').count();
}

async function settledBox(page, value) {
  await page.waitForFunction(
    ({ sel, want }) => document.querySelector(sel)?.value === want,
    { sel: BOX, want: value },
    { timeout: 15000 },
  );
  await page.waitForFunction(
    (sel) => !document.querySelector(sel).disabled && !document.querySelector(`${sel} i`).className.includes("dc-icon-spinner"),
    SEND,
    { timeout: 15000 },
  );
}

async function landed(page, want, before, label) {
  await settledBox(page, want);
  const st = await boxState(page);
  assert(st.value === want, `${label}: the box holds ${JSON.stringify(st.value)}, want ${JSON.stringify(want)}`);
  assert(st.focused, `${label}: the box is not focused`);
  assert(st.caret[0] === st.end && st.caret[1] === st.end, `${label}: the caret stands at ${st.caret}, the text ends at ${st.end}`);
  await sleep(800);
  assert((await userCount(page)) === before, `${label}: a message was sent`);
}

async function idle(page) {
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 60000 });
}

async function talkChecks({ page, run, mobilePage, helpers }) {
  const { openAssistant, openConversation } = helpers;
  if (!(await page.evaluate(() => "MediaRecorder" in window))) return;
  let id = "";
  let mp = null;

  await run("auto submit stands on without a stored value, off is stored and reaches an open assistant without a reload", async () => {
    id = await openAssistant(page);
    await idle(page);
    assert(await page.locator("dc-assistant").evaluate((n) => n.hasAttribute("auto-submit")), "a fresh install renders the assistant without auto submit");
    mp = await mobilePage();
    await openConversation(mp, id);
    await idle(mp);
    await mp.evaluate(() => { window.talkMark = "kept"; });
    await page.goto(`${BASE}/settings/assistant/voice`, { waitUntil: "domcontentloaded" });
    assert(await page.locator("#voice-auto-submit").isChecked(), "the switch is off without a stored value");
    await setAutoSubmit(page, false);
    await page.reload({ waitUntil: "domcontentloaded" });
    assert(!(await page.locator("#voice-auto-submit").isChecked()), "off did not stay after a reload");
    await mp.waitForFunction(() => !document.querySelector("dc-assistant").hasAttribute("auto-submit"), null, { timeout: 15000 });
    assert((await mp.evaluate(() => window.talkMark)) === "kept", "the open assistant reloaded to take the switch");
    return "on by default, off stored, the open phone page followed without a reload";
  });

  await run("with auto submit off a held recording on a phone lands in the box focused at its end, a hold on the send adds to it, a tap sends", async () => {
    assert(mp && id, "the switch check did not run");
    await L.stubMicrophone(mp);
    await mp.route("**/stt", L.answerSTT);
    const cdp = await mp.context().newCDPSession(mp);
    const touch = (type, touchPoints) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints });
    // Both ends leave together: 400 ms between them make a hold of the tap.
    const tap = (point) => Promise.all([touch("touchStart", [point]), touch("touchEnd", [])]);
    const center = async () => {
      const b = await mp.locator(SEND).boundingBox();
      return { x: b.x + b.width / 2, y: b.y + b.height / 2 };
    };
    try {
      await mp.fill(BOX, "");
      await mp.waitForSelector(`${SEND}[aria-label="Hold to record"]`, { timeout: 8000 });
      let at = await center();
      await tap(at);
      await mp.waitForFunction(() => document.querySelector("[data-assistant-talk-hint-text]")?.textContent === "Hold to record, release to insert", null, { timeout: 5000 });
      const before = await userCount(mp);

      await touch("touchStart", [at]);
      await mp.waitForSelector(`${SEND}[aria-label="Recording, release to insert"]`, { timeout: 8000 });
      await sleep(1300);
      await touch("touchEnd", []);
      await landed(mp, SPOKEN, before, "a held recording");
      assert((await mp.locator(`${SEND} i`).getAttribute("class")).includes("ti-send"), "the box with the transcript does not show the send");

      at = await center();
      await touch("touchStart", [at]);
      await mp.waitForSelector(`${SEND}[aria-pressed="true"]`, { timeout: 8000 });
      await sleep(1300);
      await touch("touchEnd", []);
      await landed(mp, `${SPOKEN} ${SPOKEN}`, before, "a hold on the send over a draft");

      await sleep(1600);
      await openConversation(mp, id);
      assert((await mp.inputValue(BOX)) === `${SPOKEN} ${SPOKEN}`, `the draft came back as ${JSON.stringify(await mp.inputValue(BOX))}`);

      at = await center();
      await tap(at);
      await mp.waitForFunction((n) => document.querySelectorAll('[data-role="user"]').length > n, before, { timeout: 15000 });
      assert((await mp.inputValue(BOX)) === "", "a tap on the send left the words in the box");
      await idle(mp);
    } finally {
      await mp.unroute("**/stt");
      await cdp.detach().catch(() => {});
    }
    return "held lands, hold on the send adds, the draft survives a reload, a tap sends";
  });

  await run("with auto submit off a locked recording on the desktop lands after the draft and Alt Alt over words adds to them", async () => {
    await openConversation(page, id);
    await idle(page);
    await L.stubMicrophone(page);
    await page.route("**/stt", L.answerSTT);
    try {
      const before = await userCount(page);
      await page.fill(BOX, "");
      await page.click(SEND);
      await page.waitForSelector(`${SEND}[aria-label="Insert the recording"]`, { timeout: 8000 });
      assert((await page.locator(`${SEND} i`).getAttribute("class")).includes("ti-check"), "a locked recording does not wear the check");
      await sleep(1100);
      await page.click(SEND);
      await landed(page, SPOKEN, before, "a locked recording");

      await page.fill(BOX, "first line\n");
      await page.keyboard.press("Alt");
      await page.keyboard.press("Alt");
      await page.waitForSelector(`${SEND}[aria-label="Insert the recording"]`, { timeout: 8000 });
      await sleep(1100);
      await page.keyboard.press("Alt");
      await page.keyboard.press("Alt");
      await landed(page, `first line\n${SPOKEN}`, before, "Alt Alt over a draft ending in a line break");
      await page.fill(BOX, "");
    } finally {
      await page.unroute("**/stt");
    }
    return "locked lands with the check, Alt Alt over words adds after them";
  });

  // The browser reports the stop of a recorder a moment after it was asked for,
  // and a phone's microphone comes a moment after the press.
  await run("a recording thrown away is over at once: a hold right after a tap records, a click right after the trash starts anew, no microphone stays open", async () => {
    const watched = async (target, wait) => {
      await openConversation(target, id);
      await idle(target);
      await L.stubMicrophone(target);
      await target.fill(BOX, "");
      await target.evaluate((wait) => {
        window.mics = [];
        const real = navigator.mediaDevices.getUserMedia;
        navigator.mediaDevices.getUserMedia = async (asked) => {
          if (wait) await new Promise((done) => setTimeout(done, wait));
          const stream = await real(asked);
          window.mics.push(stream);
          return stream;
        };
      }, wait);
      await target.waitForSelector(`${SEND}[aria-label="Hold to record"]`, { timeout: 8000 });
    };
    const mics = (target) => target.evaluate(() => ({ asked: window.mics.length, open: window.mics.filter((stream) => stream.getTracks().some((track) => track.readyState === "live")).length }));
    const over = async (target, label) => {
      assert(!(await target.locator("dc-assistant").evaluate((n) => n.talkActive())), `${label}: a recording runs on by itself`);
      const now = await mics(target);
      assert(now.asked === 2 && now.open === 0, `${label}: ${now.open} of ${now.asked} microphones stay open`);
    };
    const cdp = await mp.context().newCDPSession(mp);
    const touch = (type, touchPoints) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints });
    for (const target of [mp, page]) await target.route("**/stt", L.answerSTT);
    try {
      for (const [label, wait] of [["a hold right after a tap", 0], ["a hold right after a tap on a slow microphone", 500]]) {
        await watched(mp, wait);
        const before = await userCount(mp);
        const b = await mp.locator(SEND).boundingBox();
        const at = [{ x: b.x + b.width / 2, y: b.y + b.height / 2 }];
        await Promise.all([touch("touchStart", at), touch("touchEnd", []), touch("touchStart", at)]);
        await sleep(1300 + 2 * wait);
        await touch("touchEnd", []);
        await landed(mp, SPOKEN, before, label);
        await over(mp, label);
        await mp.fill(BOX, "");
      }
      await watched(page, 0);
      const before = await userCount(page);
      await page.click(SEND);
      await page.waitForSelector(`${SEND}[aria-label="Insert the recording"]`, { timeout: 8000 });
      await sleep(1100);
      await page.evaluate((send) => {
        document.querySelector("[data-assistant-talk-discard]").click();
        document.querySelector(send).click();
      }, SEND);
      await sleep(1100);
      assert((await page.inputValue(BOX)) === "", `the recording in the trash landed as ${JSON.stringify(await page.inputValue(BOX))}`);
      assert((await mics(page)).open === 1, "no recording runs after the click behind the trash");
      await page.click(SEND);
      await landed(page, SPOKEN, before, "the recording after the trash");
      await over(page, "the recording after the trash");
      await page.fill(BOX, "");
    } finally {
      for (const target of [mp, page]) await target.unroute("**/stt");
      await cdp.detach().catch(() => {});
    }
    return "the hold after a tap and the recording after the trash count, both microphones closed";
  });

  await run("an empty transcript inserts nothing and sends nothing, with auto submit off and on", async () => {
    const empty = (route) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ text: "  " }) });
    const silent = async (draft, label) => {
      const before = await userCount(page);
      await page.fill(BOX, draft);
      if (draft) {
        await page.keyboard.press("Alt");
        await page.keyboard.press("Alt");
      } else {
        await page.click(SEND);
      }
      await page.waitForSelector(`${SEND}[aria-label$="the recording"]`, { timeout: 8000 });
      await sleep(1100);
      await page.click(SEND);
      await settledBox(page, draft);
      await sleep(800);
      assert((await page.inputValue(BOX)) === draft, `${label}: the box holds ${JSON.stringify(await page.inputValue(BOX))}`);
      assert((await userCount(page)) === before, `${label}: a message was sent`);
    };
    await page.route("**/stt", empty);
    try {
      await silent("", "off over an empty box");
      await silent("kept words", "off over words");
      await page.fill(BOX, "");
      await setAutoSubmit(page, true);
      await openConversation(page, id);
      await L.stubMicrophone(page);
      await silent("", "on over an empty box");
    } finally {
      await page.unroute("**/stt");
    }
    return "nothing inserted, nothing sent";
  });

  await run("back on, the open phone page sends its next recording and a hold on the send records nothing", async () => {
    await mp.waitForFunction(() => document.querySelector("dc-assistant").hasAttribute("auto-submit"), null, { timeout: 15000 });
    await idle(mp);
    await L.stubMicrophone(mp);
    await mp.route("**/stt", L.answerSTT);
    const cdp = await mp.context().newCDPSession(mp);
    const touch = (type, touchPoints) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints });
    try {
      await mp.fill(BOX, "words");
      let b = await mp.locator(SEND).boundingBox();
      await touch("touchStart", [{ x: b.x + b.width / 2, y: b.y + b.height / 2 }]);
      await sleep(700);
      assert((await mp.locator(SEND).getAttribute("aria-pressed")) === null, "a hold on the send recorded with auto submit on");
      assert(!(await mp.locator("dc-assistant").evaluate((n) => n.talkActive())), "a hold on the send started a recording with auto submit on");
      await touch("touchCancel", []);
      await mp.fill(BOX, "");
      await mp.waitForSelector(`${SEND}[aria-label="Hold to record"]`, { timeout: 8000 });
      await idle(mp);
      const spoken = await mp.locator('[data-role="user"]', { hasText: "spoken words" }).count();
      b = await mp.locator(SEND).boundingBox();
      await touch("touchStart", [{ x: b.x + b.width / 2, y: b.y + b.height / 2 }]);
      await mp.waitForSelector(`${SEND}[aria-label="Recording, release to send"]`, { timeout: 8000 });
      await sleep(1300);
      await touch("touchEnd", []);
      await mp.waitForFunction((n) => document.querySelectorAll('[data-role="user"]').length > 0
        && [...document.querySelectorAll('[data-role="user"]')].filter((x) => x.textContent.includes("spoken words")).length > n, spoken, { timeout: 15000 });
      assert((await mp.inputValue(BOX)) === "", "the sent recording stayed in the box");
      await idle(mp);
    } finally {
      await mp.unroute("**/stt");
      await cdp.detach().catch(() => {});
    }
    return "the open page sends again, no recording over words";
  });
}

module.exports = { talkChecks };
