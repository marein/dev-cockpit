const L = require("./lib");
const { assert, sleep } = L;

// Not a runner of its own: assistant-quotes-ux.js runs these checks. Where
// Quote stands on the screen for a mouse (@dc/chat-quote), on a scratch
// assistant with one answer longer than the screen. The button at the end of the
// message box stays what it is, a finger's is in assistant-quote-send.js.

const POP = "[data-assistant-quote-pop]";
const words = (n, count) => `Part ${n} from${n} ${Array.from({ length: count }, (_, i) => `w${n}x${i}`).join(" ")} upto${n}.`;

const scrollTo = (page, where) => page.evaluate((where) => {
  const scroller = document.querySelector("dc-assistant [data-assistant-scroll]");
  if (where === "top") scroller.scrollTop = 0;
  else if (where === "end") scroller.scrollTop = scroller.scrollHeight;
  else {
    const range = window.dcFind(where.text);
    for (let i = 0; i < 4; i += 1) {
      const view = scroller.getBoundingClientRect();
      const rect = range.getBoundingClientRect();
      scroller.scrollTop += where.up === undefined ? rect.top - view.top - where.down : rect.bottom - view.bottom + where.up;
    }
  }
}, where).then(() => sleep(200));

const install = (page) => page.evaluate(() => {
  window.dcFind = (text) => {
    for (const body of document.querySelectorAll('dc-assistant [data-role="assistant"] [data-assistant-text]')) {
      const walk = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
      for (let node = walk.nextNode(); node; node = walk.nextNode()) {
        const at = node.data.indexOf(text);
        if (at < 0) continue;
        const range = document.createRange();
        range.setStart(node, at);
        range.setEnd(node, at + text.length);
        return range;
      }
    }
    throw new Error(`no ${text}`);
  };
});

const select = (page, from, to, back = false) => page.evaluate(({ from, to, back }) => {
  const [a, b] = [window.dcFind(from), window.dcFind(to)];
  const ends = [[a.startContainer, a.startOffset], [b.endContainer, b.endOffset]];
  if (back) ends.reverse();
  getSelection().setBaseAndExtent(...ends[0], ...ends[1]);
}, { from, to, back }).then(() => sleep(120));

const measure = (page) => page.evaluate((popSel) => {
  const host = document.querySelector("dc-assistant");
  const pop = host.querySelector(popSel);
  const button = pop.querySelector("[data-assistant-quote]");
  const scroller = host.querySelector("[data-assistant-scroll]");
  const end = host.querySelector("[data-chat-end]").getBoundingClientRect();
  const view = scroller.getBoundingClientRect();
  const pill = pop.getBoundingClientRect();
  const range = getSelection().getRangeAt(0);
  const rects = [...range.getClientRects()].filter((r) => r.width > 0);
  const top = Math.min(...rects.map((r) => r.top));
  const bottom = Math.max(...rects.map((r) => r.bottom));
  const meets = (r) => r.height > 0 && r.left < pill.right && r.right > pill.left && r.top < pill.bottom && r.bottom > pill.top;
  const b = button.getBoundingClientRect();
  const open = [[0.5, 0.5], [0.05, 0.5], [0.95, 0.5], [0.5, 0.1], [0.5, 0.9]].every(([x, y]) => button.contains(document.elementFromPoint(b.left + b.width * x, b.top + b.height * y)));
  return {
    pill: [pill.left, pill.top, pill.right, pill.bottom].map(Math.round),
    sel: [top, bottom].map(Math.round),
    view: [view.top, view.bottom].map(Math.round),
    shown: getComputedStyle(pop).display !== "none" && pill.height > 0,
    open,
    covers: rects.some((r) => meets({ left: r.left, right: r.right, top: Math.max(r.top, view.top), bottom: Math.min(r.bottom, view.bottom), height: r.height })),
    coversEnd: meets(end),
    endShown: end.height > 0,
    send: host.querySelector("[data-assistant-send]").getAttribute("aria-label"),
  };
}, POP);

async function placeChecks({ page, run, fx, helpers }) {
  const { postJSON, openAssistant, sendEcho } = helpers;
  let id = "";

  const right = async (name) => {
    const got = await measure(page);
    assert(got.shown && got.open, `${name}: Quote is not open to a tap: ${JSON.stringify(got)}`);
    assert(!got.covers, `${name}: Quote covers the selection: ${JSON.stringify(got)}`);
    assert(!got.coversEnd, `${name}: Quote covers the jump to the end: ${JSON.stringify(got)}`);
    assert(got.send !== "Quote", `${name}: a mouse turned the send button into Quote`);
    return got;
  };

  await run("quote placement: an assistant with an answer longer than the screen", async () => {
    id = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    fx.assistants.push(id);
    await sendEcho(page, id, ["Firstline stands alone.", "", words(1, 12)]);
    await sendEcho(page, id, Array.from({ length: 14 }, (_, i) => [words(20 + i, 24), ""]).flat());
    await sendEcho(page, id, [words(50, 20), "", "Lastline of all."]);
  });

  await run("quote placement with a mouse: in view, the send button as it was, and off the selection and the jump to the end while the selection fills the view, runs out of it or ends beside the button, on a wide and a narrow page", async () => {
    let count = 0;
    try {
      for (const size of [{ width: 1360, height: 900 }, { width: 1000, height: 620 }]) {
        await page.setViewportSize(size);
        await openAssistant(page, id);
        await install(page);
        const check = async (name) => {
          count += 1;
          return right(`${size.width}px, ${name}`);
        };
        for (const back of [false, true]) {
          const way = back ? "backwards" : "forwards";
          await scrollTo(page, { text: "from25", down: 200 });
          await select(page, "from25", "w25x2", back);
          const near = await check(`one line ${way}`);
          assert(Math.min(Math.abs(near.pill[1] - near.sel[1]), Math.abs(near.pill[3] - near.sel[0])) <= 8, `Quote left the selection's side: ${JSON.stringify(near)}`);
          await select(page, "from20", "upto33", back);
          for (const text of ["from20", "from27"]) {
            await scrollTo(page, { text, down: 100 });
            await check(`longer than the view ${way}, at ${text}`);
          }
          await scrollTo(page, { text: "upto33", up: 100 });
          await check(`longer than the view ${way}, at its end`);
          await scrollTo(page, "top");
          await select(page, "Firstline", "alone.", back);
          await check(`the first line ${way}`);
          await scrollTo(page, "end");
          await select(page, "Lastline", "of all.", back);
          await check(`the last line ${way}`);
        }
        await scrollTo(page, { text: "from25", down: 200 });
        const spot = await page.evaluate(() => {
          const end = document.querySelector("dc-assistant [data-chat-end]").getBoundingClientRect();
          return { x: end.left - 20, top: end.top };
        });
        for (const y of [-30, -10, 12]) {
          await page.evaluate(() => getSelection().removeAllRanges());
          await page.mouse.dblclick(spot.x, spot.top + y);
          await sleep(500);
          if (!(await page.evaluate(() => getSelection().toString().trim()))) continue;
          const got = await check(`a word beside the jump button, ${y}`);
          assert(got.endShown, "the jump to the end is not in view");
        }
      }
    } finally {
      await page.setViewportSize({ width: 1360, height: 900 });
    }
    return `${count} selections`;
  });
}

module.exports = { placeChecks };
