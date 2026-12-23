const L = require("./lib");
const { assert, sleep, BASE } = L;

// Not a runner of its own: assistant-quotes-ux.js runs these checks on its 390px
// touch phone. While a finger's selection stands in a message, the button at the
// end of the message box is Quote (@dc/chat-quote, @dc/send-face), and what the
// finger went down on counts. Headless Chromium selects no text by touch and
// draws no handles, so a real tap comes first and the script sets the selection.
// iOS drops a selection at the touch of the button, the checks play that.
// assistant-share-act.js holds the guest's button.

const HOST = "dc-assistant";
const ANSWER = ["Firstline stands alone.", "", "Second passage with more words in it.", "", "Thirdline closes the answer."];

const look = (page, host = HOST) => page.evaluate((host) => {
  const root = document.querySelector(host);
  const button = root.querySelector("[data-assistant-send]");
  const input = root.querySelector("[data-assistant-input]");
  const [b, i] = [button, input].map((el) => el.getBoundingClientRect());
  return {
    face: `${button.getAttribute("aria-label")} | ${button.querySelector("i").className} | ${button.title} | ${button.getAttribute("aria-pressed")} | ${button.className} | ${button.disabled}`,
    label: button.getAttribute("aria-label"),
    icon: button.querySelector("i").className,
    disabled: button.disabled,
    box: [b.left, b.top, b.width, b.height, i.left, i.top, i.width, i.height].map(Math.round).join(),
    size: [b.width, b.height, i.height].map(Math.round).join(),
    value: input.value.length > 99 ? String(input.value.length) : input.value,
    focused: document.activeElement === input,
    pop: getComputedStyle(root.querySelector("[data-assistant-quote-pop]")).display !== "none",
    selected: getSelection().toString(),
    tray: [...root.querySelectorAll("[data-quote-tray-body]")].map((el) => el.textContent),
    mic: window.dcMic || 0,
  };
}, host);

const select = (page, from, to = from, host = HOST) => page.evaluate(({ from, to, host }) => {
  const find = (text) => {
    for (const body of document.querySelectorAll(`${host} [data-role="assistant"] [data-assistant-text]`)) {
      const walk = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
      for (let node = walk.nextNode(); node; node = walk.nextNode()) {
        const at = node.data.indexOf(text);
        if (at >= 0) return [node, at];
      }
    }
    throw new Error(`no ${text}`);
  };
  const [a, b] = [find(from), find(to)];
  getSelection().setBaseAndExtent(a[0], a[1], b[0], b[1] + to.length);
}, { from, to, host }).then(() => sleep(100));

// drop plays iOS, which takes the selection away on its own.
const drop = (page) => page.evaluate(() => getSelection().removeAllRanges());

async function sendChecks({ page, run, mobilePage, fx, helpers }) {
  const { postJSON, openAssistant, sendEcho } = helpers;
  let p = null;
  let cdp = null;
  let id = "";
  let sent = 0;

  const touch = (type, points) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points });
  const center = async (selector, host = HOST) => {
    const b = await p.locator(`${host} ${selector}`).boundingBox();
    return { x: b.x + b.width / 2, y: b.y + b.height / 2 };
  };
  const down = async (host) => touch("touchStart", [await center("[data-assistant-send]", host)]);
  const up = () => touch("touchEnd", []);
  const tapSend = async (host) => {
    await down(host);
    await up();
    await sleep(150);
  };
  const tapWords = async (host = HOST) => {
    const b = await p.locator(`${host} [data-role="assistant"] [data-assistant-text] p`).first().boundingBox();
    await p.touchscreen.tap(b.x + b.width - 6, b.y + b.height / 2);
    await sleep(80);
  };
  const open = async (which = id) => {
    await openAssistant(p, which);
    await L.stubMicrophone(p);
    await p.evaluate(() => {
      const ask = navigator.mediaDevices.getUserMedia;
      window.dcMic = 0;
      navigator.mediaDevices.getUserMedia = (...args) => {
        window.dcMic += 1;
        return ask(...args);
      };
    });
  };
  const write = async (words) => {
    await p.fill(`${HOST} [data-assistant-input]`, words);
    await p.evaluate(() => document.activeElement.blur());
    await sleep(80);
  };
  const untray = async (host = HOST) => {
    const remove = p.locator(`${host} [data-quote-tray-remove]`);
    while (await remove.count()) await remove.first().tap();
  };
  const clear = async () => {
    await untray();
    await write("");
    await sleep(400);
  };
  const isQuote = (got, name) => assert(got.label === "Quote" && got.icon === "ti ti-quote" && !got.disabled && !got.pop, `${name}: the button is not Quote: ${JSON.stringify(got)}`);
  // still says that nothing was sent or recorded since before.
  const still = (got, before, name) => assert(got.mic === before.mic && sent === before.sent, `${name}: it sent or recorded: ${JSON.stringify([before, got, sent])}`);
  // A box as high as the thread lets it grow gives the tray its room.
  const quoteOnce = async (name, words = "Second passage", host = HOST, full = false) => {
    const before = { ...(await look(p, host)), sent };
    await select(p, words, words, host);
    const on = await look(p, host);
    isQuote(on, name);
    assert(on.box === before.box, `${name}: the button or the box moved from ${before.box} to ${on.box}`);
    await tapSend(host);
    const after = await look(p, host);
    still(after, before, name);
    assert(after.tray.length === before.tray.length + 1 && after.tray.at(-1) === words, `${name}: the tray holds ${JSON.stringify(after.tray)}`);
    assert(!after.selected && !after.focused && after.value === before.value && (full || after.size === before.size), `${name}: after the tap ${JSON.stringify([before, after])}`);
    assert(after.face === before.face, `${name}: the face went from ${before.face} to ${after.face}`);
    return before.face.split(" | ").slice(0, 2).join(" ");
  };

  await run("quote on the send button: one tap of a finger quotes over the microphone, over words, over two lines, over a text too long to send, while an answer runs and with the voice off, and gives the face back", async () => {
    id = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    fx.assistants.push(id);
    await sendEcho(page, id, ANSWER);
    await sendEcho(page, id, ["Another answer below."]);
    p = await mobilePage();
    cdp = await p.context().newCDPSession(p);
    p.on("request", (req) => { if (req.method() === "POST" && (req.postData() || "").includes("form=message")) sent += 1; });
    await open();
    await tapWords();
    const seen = [];
    seen.push(await quoteOnce("the microphone"));
    await clear();
    await write("kept words");
    seen.push(await quoteOnce("words"));
    await clear();
    await write("kept words\nin two lines");
    seen.push(await quoteOnce("two lines"));
    await clear();
    await write("x".repeat(33000));
    assert((await look(p)).disabled, "a text too long can be sent");
    seen.push(await quoteOnce("a text too long", "Second passage", HOST, true));
    await clear();
    await postJSON(page, `/assistants/${id}`, { form: "message", message: "SLOW" });
    await p.waitForSelector(`${HOST}[running]`, { timeout: 15000 });
    await sleep(300);
    await write("for the queue");
    seen.push(await quoteOnce("a running answer"));
    assert(await p.locator(`${HOST} [data-assistant-cancel]`).isVisible() && await p.locator(`${HOST}[running]`).count(), "the running answer or its stop went");
    await clear();
    await postJSON(page, `/assistants/${id}`, { form: "cancel" });
    await p.waitForSelector(`${HOST}:not([running])`, { timeout: 15000 });
    const voice = (stt) => postJSON(page, "/settings/assistant/voice", { stt, "auto-submit": "on" }).catch(() => {});
    await voice("off");
    try {
      await open();
      await tapWords();
      assert((await look(p)).label === "Send message", "the voice is not off");
      seen.push(await quoteOnce("the voice off"));
      await clear();
    } finally {
      await voice("auto");
    }
    return seen.join(", ");
  });

  await run("quote on the send button: the face goes with the selection, tapped away, on Esc, for words outside a message, with its message and with the page, and is the one that is true then", async () => {
    await open();
    await tapWords();
    const rest = await look(p);
    assert(rest.label === "Hold to record", `the box starts with ${rest.face}`);
    const back = async (name, want = rest.face) => {
      const got = await look(p);
      assert(got.face === want, `${name}: the button stays ${got.face}`);
      await sleep(400);
    };
    await select(p, "Second passage");
    isQuote(await look(p), "a selection");
    await tapWords();
    await back("tapped away");
    await select(p, "Second passage");
    await p.keyboard.press("Escape");
    await sleep(80);
    await back("Esc");
    await select(p, "Second passage");
    await p.evaluate(() => getSelection().selectAllChildren(document.querySelector("[data-assistant-title]")));
    await sleep(80);
    await back("the head selected");
    await select(p, "Second passage", "Another answer");
    await back("two messages selected");
    await select(p, "Second passage");
    await p.evaluate(() => {
      const input = document.querySelector("dc-assistant [data-assistant-input]");
      input.value = "came meanwhile";
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    isQuote(await look(p), "words that came meanwhile");
    await drop(p);
    await sleep(80);
    assert((await look(p)).label === "Send message", `words came meanwhile, the button is ${(await look(p)).face}`);
    await clear();
    await select(p, "Second passage");
    await p.evaluate(() => {
      const body = [...document.querySelectorAll('dc-assistant [data-role="assistant"]')].find((el) => el.textContent.includes("Second passage"));
      window.dcGone = [body, body.nextSibling, body.parentNode];
      body.remove();
    });
    await sleep(80);
    await back("the message gone");
    await p.evaluate(() => window.dcGone[2].insertBefore(window.dcGone[0], window.dcGone[1]));
    await select(p, "Second passage");
    await p.evaluate(() => {
      const body = [...document.querySelectorAll('dc-assistant [data-role="assistant"]')].find((el) => el.textContent.includes("Second passage"));
      body.replaceWith(body.cloneNode(true));
    });
    await sleep(200);
    isQuote(await look(p), "the message drawn again");
    await p.waitForFunction((want) => document.querySelector("dc-assistant [data-assistant-send]").getAttribute("aria-label") === want, rest.label, { timeout: 5000 });
    await select(p, "Second passage");
    await p.evaluate((to) => window.app.navigate(to), `/assistants/${fx.id}`);
    await p.waitForSelector(`${HOST}[assistant-id="${fx.id}"][ready]`, { timeout: 15000 });
    await sleep(200);
    assert((await look(p)).label !== "Quote", "another assistant's button is Quote");
    return "seven ends, the state of the moment each time";
  });

  await run("quote on the send button: what the finger went down on counts, a selection iOS drops still quotes, a hold records nothing, a late and a second tap send nothing, the handles do not flicker it", async () => {
    await open();
    for (const [name, words] of [["over the microphone", ""], ["over words", "do not send"]]) {
      await write(words);
      await tapWords();
      const rest = await look(p);
      const ends = async (label, quotes, before) => {
        await sleep(150);
        const got = await look(p);
        still(got, before, `${label} ${name}`);
        assert(got.tray.length === before.tray.length + quotes && (!quotes || got.tray.at(-1) === before.want), `${label} ${name}: the tray holds ${JSON.stringify(got.tray)}`);
        assert(got.face === rest.face && got.value === words && !got.focused, `${label} ${name}: ${JSON.stringify(got)}`);
        await sleep(400);
      };
      const start = async (want) => {
        const before = { ...(await look(p)), sent, want };
        await select(p, want);
        isQuote(await look(p), want);
        return before;
      };
      let before = await start("Second");
      await down();
      await drop(p);
      await sleep(80);
      isQuote(await look(p), "under the finger");
      await up();
      await ends("dropped under the finger", 1, before);
      before = await start("passage");
      await drop(p);
      await sleep(40);
      await tapSend();
      await ends("dropped right before the finger", 1, before);
      before = await start("more");
      await down();
      await sleep(900);
      await up();
      await sleep(500);
      const held = await look(p);
      still(held, before, `a hold ${name}`);
      await p.keyboard.press("Escape");
      await sleep(450);
      before = await start("words");
      await tapSend();
      await down();
      await up();
      await ends("a second tap", 1, before);
      before = await start("Thirdline");
      await p.keyboard.press("Escape");
      await sleep(40);
      await down();
      await sleep(600);
      await up();
      await ends("a hold right after Esc", 0, before);
      before = await start("closes");
      const at = await center("[data-assistant-send]");
      await down();
      await drop(p);
      await touch("touchMove", [{ x: at.x - 60, y: at.y - 90 }]);
      await touch("touchMove", [{ x: at.x - 120, y: at.y - 200 }]);
      await up();
      await sleep(600);
      await ends("a finger that slid off", 0, before);
      await clear();
    }
    await p.evaluate(() => {
      window.dcFlips = 0;
      window.dcWatch = new MutationObserver((list) => { window.dcFlips += list.filter((m) => m.oldValue !== m.target.getAttribute(m.attributeName)).length; });
      window.dcWatch.observe(document.querySelector("dc-assistant [data-assistant-send]"), { attributes: true, attributeOldValue: true, subtree: true });
    });
    await select(p, "Second");
    await sleep(200);
    const first = await p.evaluate(() => window.dcFlips);
    for (const to of ["passage", "with", "more", "words", "Thirdline", "closes", "answer.", "words", "with", "Second"]) await select(p, "Second", to);
    await p.evaluate(() => { document.querySelector("dc-assistant [data-assistant-scroll]").scrollTop += 20; });
    await sleep(100);
    const flips = await p.evaluate(() => window.dcFlips);
    assert(first > 0 && flips === first, `the button changed ${flips - first} times under the handles`);
    await drop(p);
    return `${first} changes on, none under ten steps of a handle`;
  });

  await run("quote on the send button: while a clip records the button is the recorder's, the form's submit still sends", async () => {
    await p.route("**/stt", (route) => route.fulfill({ json: { text: "" } }));
    await open();
    await tapWords();
    await p.evaluate(() => document.querySelector("dc-assistant").toggleTalk());
    await p.waitForFunction(() => document.querySelector("dc-assistant").talkState === "recording");
    const recording = await look(p);
    await select(p, "Second passage");
    let got = await look(p);
    assert(got.face === recording.face && got.label === "Send the recording", `a clip records, the button is ${got.face}`);
    await sleep(1200);
    await tapSend();
    await p.waitForFunction(() => !document.querySelector("dc-assistant").talkState && !document.querySelector("dc-assistant").talkActive());
    got = await look(p);
    assert(!got.tray.length, `the tap on the recorder quoted ${JSON.stringify(got.tray)}`);
    isQuote(got, "the clip is over");
    await p.unroute("**/stt");
    await drop(p);
    await sleep(450);
    await write("MAGIC by submit");
    await select(p, "Second passage");
    isQuote(await look(p), "words to submit");
    const before = sent;
    await p.evaluate(() => document.querySelector("dc-assistant [data-assistant-form]").requestSubmit());
    await sleep(500);
    got = await look(p);
    assert(sent === before + 1 && !got.value && !got.tray.length, `the form's submit: ${JSON.stringify([before, sent, got])}`);
    await p.waitForSelector(`${HOST}:not([running])`, { timeout: 15000 });
    await drop(p);
    return "the recorder keeps its button, the submit sent";
  });

  await run("quote on the send button: an assistant as an editor tab on the phone", async () => {
    await p.goto(`${BASE}/projects/${fx.project}/editor`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(p);
    await p.waitForSelector('.editor-file[data-path="notes.txt"]', { state: "attached", timeout: 15000 });
    await p.keyboard.press("Control+i");
    await p.waitForSelector(`[data-editor-sheet]:not([hidden]) [data-asst-pick="${id}"]`, { timeout: 10000 });
    await L.openPicked(p, `[data-asst-pick="${id}"]`);
    const host = `.editor-assistant-box dc-assistant[assistant-id="${id}"]`;
    await p.waitForSelector(`${host}[ready]`, { timeout: 15000 });
    await sleep(400);
    await p.evaluate(() => document.activeElement.blur());
    const face = await quoteOnce("the editor tab", "Another answer", host);
    await untray(host);
    await p.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    return face;
  });
}

module.exports = { sendChecks };
