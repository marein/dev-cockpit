const L = require("./lib");
const { relay } = require("./relay");
const { assert, sleep } = L;

// Not a runner of its own: assistant-follow.js runs these on new assistants of
// their own, on the owner's page and on a guest's who may write. A phone reads
// an answer over a connection that is cut for real (relay.js), the rest happens
// on the desktop. Back online the phone has to show what the server holds:
// - the context ring and Compact of an answer whose end it never heard,
// - the retry alone, of an answer stopped and retried meanwhile: over by then,
//   still running, or of a stopped card it had shown before.

const LOG = ":is([data-assistant-log], [data-share-log])";

async function lostChecks({ browser, engine, bag, page, run, forms, h }) {
  if (engine !== "chromium") return;
  const answer = (words, lines) => ["ECHO_ANSWER", ...Array.from({ length: lines }, (_, i) => `- ${words} ${i + 1} of ${lines}`)].join("\n");
  // held is what a page shows, or a render the server just made.
  const held = (p, url = "") => p.evaluate(async ({ log, url }) => {
    const doc = url ? new DOMParser().parseFromString(await (await fetch(url)).text(), "text/html") : document;
    return {
      ring: doc.querySelector("[data-assistant-ring-fill]").getAttribute("stroke-dasharray"),
      compact: doc.querySelector("[data-assistant-compact]").disabled ? "off" : "on",
      running: doc.querySelector("dc-assistant, dc-share-chat").hasAttribute("running"),
      thread: [...doc.querySelectorAll(`${log} > [data-message-id]`)].map((n) => `${n.dataset.messageId} ${n.dataset.state}`).join(", "),
    };
  }, { log: LOG, url });

  for (const who of ["owner", "guest"]) {
    const name = who === "owner" ? "phone" : "guest phone";
    const made = [];
    const on = async (body) => {
      const { id } = await h.postJSON(page, "/assistants/new", { form: "new", coder: "claude" });
      made.push(["assistants", id, "delete"]);
      let link = "";
      if (who === "guest") {
        const res = await h.postAs(page, "/settings/sharing/new", [["amount", "1"], ["unit", "hours"], ["name", `lost-${h.TAG}-${id}`], ["assistant", id], ["grant:write", id]]);
        link = new URL((res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1]).pathname;
        made.push(["settings/sharing", (res.text.match(/\/settings\/sharing\/([0-9a-z-]+)/) || [])[1], "revoke"]);
      }
      const line = await relay();
      // The console of a page without a connection is full of errors.
      const { ctx, page: phone } = await h.opened(browser, engine, { consoleErrors: [], pageErrors: bag.pageErrors }, forms[1][1], { owner: who === "owner" });
      try {
        if (who === "owner") await ctx.addCookies((await page.context().cookies()).map((cookie) => ({ ...cookie, domain: "localhost" })));
        await h.landed(phone, `${line.origin}${link}/assistants/${id}`, h.READY[who]);
        const does = (form) => h.postJSON(page, `/assistants/${id}`, { form });
        const reads = async (words, lines = 12) => {
          await h.postJSON(page, `/assistants/${id}`, { form: "message", message: answer(words, lines) });
          await phone.waitForFunction(({ log, words }) => document.querySelector(log).lastElementChild?.dataset.state === "streaming" && document.querySelector(log).innerText.includes(`${words} 2 of`), { log: LOG, words }, { timeout: 20000 });
        };
        // same waits for the phone to show what the server holds and then for
        // it to stay so. While an answer runs that is the thread alone.
        const same = async (what, running = false) => {
          let now, want;
          const right = async () => {
            [now, want] = [await held(phone), await held(page, `/assistants/${id}`)];
            return now.running === running && now.thread === want.thread && (running || JSON.stringify(now) === JSON.stringify(want));
          };
          for (const end = Date.now() + 12000; Date.now() < end && !(await right()); await sleep(200));
          await sleep(500);
          assert(await right(), `${what} the phone shows ${JSON.stringify(now)}, the server holds ${JSON.stringify(want)}`);
          return now;
        };
        await body({ id, line, phone, does, reads, same });
      } finally {
        await h.postJSON(page, `/assistants/${id}`, { form: "cancel" }).catch(() => {});
        await ctx.close();
        line.close();
      }
    };

    await run(`${name}: the ring and Compact read an answer whose end was lost with the connection`, () => on(async ({ id, line, phone, reads, same }) => {
      const before = await held(phone);
      assert(before.compact === "off", "Compact is on before any answer, the check says nothing");
      await reads("first");
      line.drop();
      await h.waitIdle(page, id);
      line.restore();
      const now = await same("back after the end");
      assert(now.compact === "on" && now.ring !== before.ring, `the answer moved nothing: ${JSON.stringify(now)}, the check says nothing`);
      return now.ring;
    }));

    await run(`${name}: an answer stopped and retried elsewhere while the connection was gone leaves the retry alone`, () => on(async ({ id, line, phone, does, reads, same }) => {
      const again = async () => {
        await does("cancel");
        await h.waitIdle(page, id);
        await does("retry");
      };
      const lost = async () => assert((await held(phone)).thread !== (await held(page, `/assistants/${id}`)).thread, "the phone heard of the retry, the check says nothing");
      await reads("first");
      line.drop();
      await again();
      await h.waitIdle(page, id);
      await lost();
      line.restore();
      await same("back after the retry");

      await reads("second", 30);
      line.drop();
      await again();
      await sleep(600);
      await lost();
      line.restore();
      await same("back under the retry", true);
      await h.waitIdle(page, id);
      await same("after the retry it came back under");

      await reads("third");
      await does("cancel");
      await phone.waitForFunction((log) => document.querySelector(log).lastElementChild.dataset.state === "cancelled", LOG, { timeout: 10000 });
      await h.waitIdle(page, id);
      line.drop();
      await does("retry");
      await sleep(600);
      await lost();
      line.restore();
      await h.waitIdle(page, id);
      await same("with a stopped card from before, after the retry");
    }));

    for (const [where, id, form] of made.reverse()) await h.postAs(page, `/${where}/${id}`, { form });
  }
}

module.exports = { lostChecks };
