const L = require("./lib");
const { assert, BASE, sleep } = L;

// Settings › Trust (GET and POST /settings/trust, trust_list.gohtml over
// dc-trust-list, internal/web/trustsettings.go), chromium, a 390x844 touch phone
// beside a desktop: what the owner and the guests of each link trust, one Remove
// per entry, and the pages that stop with it (@dc/trust, @dc/html-preview) in the
// editor and in the Files tab. The question itself is checked in
// editor-html-preview.js.
//
// Needs a fresh throwaway instance of assistant.js, where nothing is trusted yet.
// The runner makes and deletes what it uses.

const TRUST = "/settings/trust";
const TAG = Math.random().toString(36).slice(2, 7);
const ONE = `trust-one-${TAG}`;
const TWO = `trust-two-${TAG}`;
const PANE = "[data-editor-preview-pane]";
const COCKPIT = '.dc-tabbar button[data-ctx-area="cockpit"]';
const PAGE = '<!doctype html><link rel="stylesheet" href="page.css"><h1>Page</h1><script>document.querySelector("h1").textContent = "ran"; setInterval(() => { window.ticks = (window.ticks || 0) + 1; }, 50);</script>';

const until = async (what, test, ms = 10000) => {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    if (await test().catch(() => false)) return;
    await sleep(100);
  }
  throw new Error(`waited in vain for ${what}`);
};
const frames = (page) => page.frames().filter((f) => f.url().includes("/html-preview/"));
const runs = (page) => until("the page to run", async () => frames(page).length === 1 && await frames(page)[0].evaluate(() => document.querySelector("h1").textContent === "ran" && window.ticks > 0));
const asks = (page, kind) => page.locator(`${PANE}, [data-file-page]`).getByRole("button", { name: `Trust ${kind}`, exact: true });
const stopped = async (page, kind) => {
  await asks(page, kind).waitFor({ state: "visible", timeout: 10000 });
  assert(!frames(page).length && !await page.locator("iframe.dc-html-page").count(), "the page still stands beside the question");
};
const row = (page, key, guest = "") => page.locator(`[data-trust-row="${key}"]`, { has: page.locator(`input[name="guest"][value="${guest}"]`) });
const rows = (page) => page.$$eval("[data-trust-row]", (all) => all.map((el) => `${el.querySelector('[name="guest"]').value ? "guest " : ""}${el.dataset.trustRow}`));

async function open(page, path) {
  await page.goto(`${BASE}${path}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
}

// A template that fails answers 200 with a page that breaks off, only a full load
// shows it.
async function openWhole(page, { phone = false } = {}) {
  await open(page, TRUST);
  assert(await page.locator("dc-form-modal").count() === 1 && await page.locator("dc-status-links [data-links-menu]").count() === 1, "the page breaks off before its end");
  if (!phone) return;
  const bar = await page.locator(".dc-tabbar").boundingBox();
  const { height } = page.viewportSize();
  assert(bar && bar.height > 0 && Math.abs(bar.y + bar.height - height) <= 1, `no tab bar at the foot of the phone: ${JSON.stringify(bar)}`);
}

async function post(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams({ ...values, csrf_token: document.querySelector('meta[name="csrf-token"]').content });
    const res = await fetch(target, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" }, body: body.toString() });
    const text = await res.text();
    let answer = {};
    try { answer = JSON.parse(text); } catch {}
    return { status: res.status, body: answer, text };
  }, [url, fields]);
}

async function put(page, base, dir) {
  for (const [name, content] of [["page.html", PAGE], ["page.css", "h1 { color: rgb(1, 2, 3) }"]]) {
    const res = await post(page, `${base}/file`, { path: dir + name, content });
    assert(res.status === 200, `${dir}${name} is not written: ${JSON.stringify(res)}`);
  }
}

async function preview(page, base, dir = "") {
  await open(page, `${base}?file=${encodeURIComponent(`${dir}page.html`)}`);
  await page.waitForSelector(`.editor-tab.active[data-path="${dir}page.html"]`);
  await page.waitForSelector(".cm-editor", { state: "attached" });
  if (!await page.locator(PANE).first().isVisible()) await page.keyboard.press("Control+Alt+KeyP");
  await page.locator(PANE).first().waitFor({ state: "visible" });
}

async function trust(page, base, kind, dir) {
  await preview(page, base, dir);
  await asks(page, kind).tap();
  await runs(page);
}

async function remove(page, entry, { tap = false } = {}) {
  await entry.locator("[data-trust-remove]")[tap ? "tap" : "click"]();
  await L.confirmSwal(page);
  // The message of an earlier removal may still be there.
  await entry.waitFor({ state: "detached", timeout: 8000 });
  await page.waitForSelector('.alert-success:has-text("Trust removed.")', { timeout: 8000 });
}

L.runFeature("settings trust", async ({ browser, page, run, mobilePage, bag }) => {
  await L.createProject(page, ONE);
  await L.createProject(page, TWO);
  const phone = await mobilePage();
  const one = `/projects/${ONE}/editor`;
  const two = `/projects/${TWO}/editor`;
  await open(page, "/assistants");
  const assistant = (await post(page, "/assistants/new", { form: "new", coder: "claude" })).body.id;
  assert(assistant, "no assistant");
  const title = `Trusted helper ${TAG}`;
  await post(page, `/assistants/${assistant}`, { form: "rename", title });
  const nightly = `Nightly over all shops ${TAG}`;
  const trigger = (await post(page, "/triggers", { form: "new", name: nightly, event: "cron", spec: "0 5 * * *", timezone: "UTC", task: "Say hello", coder: "claude", model: "cli" })).body.id;
  assert(trigger, "no trigger");
  const helper = `/assistants/${assistant}/editor`;
  const bolt = `/triggers/${trigger}/editor`;
  for (const [base, dir] of [[one, ""], [two, ""], [helper, "assistant-files/"], [bolt, "trigger-files/"]]) await put(page, base, dir);
  const contexts = [];
  const tab = async (make) => {
    const context = await make();
    contexts.push(context);
    const made = await context.newPage();
    made.setDefaultTimeout(10000);
    L.wirePage(made, bag);
    return made;
  };
  const link = async (name, targets) => {
    const made = await post(page, "/settings/sharing/new", { amount: "1", unit: "hours", name, ...targets });
    const token = (made.text.match(/\/share\/([\w-]+)"/) || [])[1];
    assert(token, `no link: ${made.status}`);
    const id = await page.evaluate(async (wanted) => [...new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html").querySelectorAll("[data-share-row]")]
      .find((el) => el.querySelector("[data-share-name]").textContent === wanted).dataset.shareRow, name);
    return { id, name, base: `/share/${token}` };
  };
  const list = await page.context().newPage();
  L.wirePage(list, bag);
  let anna;
  let guest;

  try {
    await run("phone: Trust stands in the Cockpit sheet and says that nothing is trusted and what trust is for", async () => {
      await open(phone, "/projects");
      await phone.tap(COCKPIT);
      await phone.locator(`dc-ctx-sheet a[href="${TRUST}"]`).tap();
      await phone.waitForURL(`${BASE}${TRUST}`);
      await phone.getByText("Nothing is trusted", { exact: true }).waitFor({ state: "visible" });
      assert(await phone.getByText("Some features run code from the files of a project, an assistant or a global trigger.").isVisible(), "nothing says what trust is for");
      assert(!await phone.locator("[data-trust-row], [data-trust-remove]").count(), "there is something to remove");
      await openWhole(phone, { phone: true });
      await phone.tap(COCKPIT);
      await phone.locator(`dc-ctx-sheet a.active[href="${TRUST}"]`).waitFor({ state: "visible" });
      await openWhole(list);
      assert(await list.locator(`.dc-ctx a.active[href="${TRUST}"]`).isVisible(), "the column does not mark the page");
    });

    await run("an open list follows every yes given elsewhere, each by its name with its icon and since when", async () => {
      await trust(phone, two, "project");
      await row(list, TWO).waitFor({ state: "visible" });
      assert(!await list.locator("[data-trust-empty]").count(), "the list still says that nothing is trusted");
      await trust(phone, one, "project");
      await trust(phone, helper, "assistant", "assistant-files/");
      await trust(phone, bolt, "global trigger", "trigger-files/");
      const wants = [[`assistant/${assistant}`, "ti-sparkles", title, "Assistant", `/assistants/${assistant}`], [ONE, "ti-folder", ONE, "Project", one], [TWO, "ti-folder", TWO, "Project", two], [`trigger/${trigger}`, "ti-bolt", nightly, "Global trigger", `/triggers/${trigger}`]];
      for (const [key, icon, name, kind, href] of wants) {
        await row(list, key).waitFor({ state: "visible" });
        const got = await row(list, key).evaluate((el) => [el.querySelector("i").className.includes("ti-") && el.querySelector("i").classList[1], el.querySelector("[data-trust-name]").textContent, el.querySelector(".small").textContent, el.querySelector("a").getAttribute("href")]);
        assert(JSON.stringify(got) === JSON.stringify([icon, name, `${kind}, trusted just now`, href]), JSON.stringify(got));
      }
      const got = await rows(list);
      assert(got.join() === wants.map(([key]) => key).join(), got.join());
    });

    await run("phone: a guest's yes stands apart under the name of its link", async () => {
      anna = await link(`Anna <b>${TAG}</b>`, { project: ONE });
      guest = await tab(() => L.newMobile(browser));
      await trust(guest, anna.base + one, "project");
      const section = list.locator(`[data-trust-link="${anna.id}"]`);
      await section.waitFor({ state: "visible" });
      assert((await section.locator("h3").textContent()) === anna.name && await section.locator("[data-trust-row]").count() === 1, await section.textContent());
      assert(await list.locator("[data-trust-owner] [data-trust-row]").count() === 4, "the guest's yes stands among the owner's");
      await openWhole(phone, { phone: true });
      await phone.locator(`[data-trust-link="${anna.id}"]`).waitFor();
      const boxes = await phone.$$eval("[data-trust-remove]", (all) => all.map((el) => { const r = el.getBoundingClientRect(); return [r.left >= 0 && r.right <= innerWidth, r.height >= 28]; }));
      assert(boxes.length === 5 && boxes.flat().every(Boolean) && await phone.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `the rows do not fit the phone: ${JSON.stringify(boxes)}`);
    });

    await run("phone: Remove asks first, then stops that one page on the desktop, every other one runs on", async () => {
      const other = await page.context().newPage();
      L.wirePage(other, bag);
      await preview(page, one);
      await preview(other, two);
      for (const target of [page, other, guest]) await runs(target);
      const file = new URL("page.css", frames(page)[0].url()).href;
      assert((await page.request.get(file)).status() === 200, "the file beside the page is not there");
      await row(phone, ONE).locator("[data-trust-remove]").tap();
      await phone.waitForSelector(".swal2-confirm", { state: "visible" });
      const words = await phone.locator(".swal2-popup").innerText();
      assert(words.includes(`Remove your trust in "${ONE}"?`) && words.includes("What runs on this trust stops on every device."), words);
      await sleep(200);
      await phone.locator(".swal2-cancel").tap();
      await sleep(400);
      assert(frames(page).length === 1 && await row(phone, ONE).count() === 1, "Cancel removed it");
      await remove(phone, row(phone, ONE), { tap: true });
      assert(await row(phone, ONE).count() === 0 && await row(phone, ONE, anna.id).count() === 1, (await rows(phone)).join());
      await stopped(page, "project");
      await until("the row to leave the open list", async () => await row(list, ONE).count() === 0);
      assert((await page.request.get(file)).status() === 404, "the files beside the page still open");
      await sleep(500);
      for (const target of [other, guest]) await runs(target);
      await page.reload({ waitUntil: "domcontentloaded" });
      await stopped(page, "project");
      await other.close();
      await asks(page, "project").click();
      await runs(page);
      await row(list, ONE).waitFor({ state: "visible" });
    });

    await run("a page whose first ask after the removal got lost asks again and stops", async () => {
      await preview(page, two);
      await runs(page);
      const quiet = bag.consoleErrors.length;
      let lost = 0;
      await page.route(`**${two}/trust`, (route) => {
        lost += 1;
        return lost === 1 ? route.abort() : route.continue();
      });
      await remove(phone, row(phone, TWO), { tap: true });
      await stopped(page, "project");
      assert(lost > 1, `asked ${lost} times`);
      await page.unroute(`**${two}/trust`);
      bag.consoleErrors.length = quiet;
      await asks(page, "project").click();
      await runs(page);
      await preview(page, one);
      await runs(page);
    });

    await run("a guest's entry stops the guests of that link alone and asks them again", async () => {
      await runs(guest);
      await list.bringToFront();
      await row(list, ONE, anna.id).locator("[data-trust-remove]").click();
      await list.waitForSelector(".swal2-confirm", { state: "visible" });
      const words = await list.locator(".swal2-popup").innerText();
      assert(words.includes(`Remove the trust of "${anna.name}" in "${ONE}"?`) && words.includes("The guests are asked again."), words);
      await L.confirmSwal(list);
      await list.waitForSelector('.alert-success:has-text("Trust removed.")');
      await stopped(guest, "project");
      assert(!await list.locator("[data-trust-link]").count(), "the link stands without an entry");
      await runs(page);
      await guest.reload({ waitUntil: "domcontentloaded" });
      await stopped(guest, "project");
      await asks(guest, "project").tap();
      await runs(guest);
      await row(list, ONE, anna.id).waitFor({ state: "visible" });
    });

    await run("phone: the page of the Files tab stops too, a global trigger's as well", async () => {
      await open(page, `/assistants/${assistant}`);
      await page.waitForSelector("dc-assistant[ready]");
      await page.locator("[data-assistant-files-tab]").click();
      await page.locator('[data-assistant-listed-file="assistant-files/page.html"] [data-file-open]').click();
      await runs(page);
      await open(phone, TRUST);
      await remove(phone, row(phone, `assistant/${assistant}`), { tap: true });
      await stopped(page, "assistant");
      await preview(page, bolt, "trigger-files/");
      await runs(page);
      await remove(phone, row(phone, `trigger/${trigger}`), { tap: true });
      await stopped(page, "global trigger");
      assert((await rows(phone)).join() === [ONE, TWO, `guest ${ONE}`].join(), (await rows(phone)).join());
    });

    await run("an entry removed elsewhere while its question stands goes without an error", async () => {
      await list.bringToFront();
      await row(list, TWO).locator("[data-trust-remove]").click();
      await list.waitForSelector(".swal2-confirm", { state: "visible" });
      await remove(phone, row(phone, TWO), { tap: true });
      await until("the row to leave behind the question", async () => await row(list, TWO).count() === 0);
      await L.confirmSwal(list);
      await list.waitForSelector('.alert-success:has-text("Trust removed.")');
      assert((await rows(list)).join() === [ONE, `guest ${ONE}`].join(), (await rows(list)).join());
    });

    await run("a guest and somebody without a session reach neither the page nor its write", async () => {
      const fields = { form: "remove", guest: "", key: ONE };
      const missing = await guest.evaluate(async (url) => (await fetch(url)).status, `${anna.base}${TRUST}`);
      const refused = await post(guest, `${anna.base}${TRUST}`, fields);
      assert(missing === 404 && refused.status === 404, `below the link: ${missing}, ${refused.status}`);
      const away = await guest.evaluate(async (url) => (await fetch(url)).url, TRUST);
      const direct = await post(guest, TRUST, fields);
      assert(away.includes("/login") && direct.status >= 400, `${away}, ${direct.status}`);
      const forged = await page.evaluate(async ([url, values]) => (await fetch(url, { method: "POST", body: new URLSearchParams(values) })).status, [TRUST, fields]);
      assert(forged === 403, `without the CSRF token: ${forged}`);
      assert((await rows(list)).join() === [ONE, `guest ${ONE}`].join(), "one of them removed it");
    });

    await run("a revoked link and a deleted project leave the open list", async () => {
      await open(page, "/projects");
      await post(page, `/settings/sharing/${anna.id}`, { form: "revoke" });
      await until("the link to leave", async () => !await list.locator("[data-trust-link]").count());
      await L.deleteProject(page, ONE);
      await list.getByText("Nothing is trusted", { exact: true }).waitFor({ state: "visible" });
    });
  } finally {
    for (const context of contexts) await context.close();
    await open(page, "/projects");
    if (anna) await post(page, `/settings/sharing/${anna.id}`, { form: "revoke" }).catch(() => {});
    await post(page, `/assistants/${assistant}`, { form: "delete" }).catch(() => {});
    await post(page, "/triggers", { form: "remove", id: trigger }).catch(() => {});
    await L.deleteProject(page, ONE).catch(() => {});
    await L.deleteProject(page, TWO).catch(() => {});
  }
});
