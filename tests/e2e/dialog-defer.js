// Deferred confirm coverage for unasked gitprompt dialogs: approvals and SSH
// signing start with their main button disabled and move focus to it after a
// short delay so a stray Enter or Space cannot confirm them, while allowing
// direct Enter once ready and leaving focus alone if the user moved it. SSH
// unlock and git text or passphrase prompts keep autofocus and immediate
// confirm unchanged. Runs against any throwaway instance by intercepting GET
// and POST /git/prompt and triggering reconcile through dc:dialog-closed.
const L = require("./lib");
const { assert, BASE, sleep } = L;

const POPUP = ".swal2-popup";
const CONFIRM = ".swal2-confirm";
const DENY = ".swal2-deny";
const CANCEL = ".swal2-cancel";
const CHECKBOX = ".swal2-checkbox input";
const PASSWORD = ".swal2-popup input.swal2-input[type=password]";
const FILTER = "[data-project-filter]";

let seq = 0;
const nextId = (prefix) => `${prefix}-${++seq}`;

function approvalQuestion() {
  const id = nextId("approval");
  return {
    id,
    key: `approval:${id}`,
    project: "demo",
    kind: "approval",
    icon: "tool",
    title: "Run deploy script",
    assistant: "Release Helper",
    assistantId: "a1b2c3d4",
    waitMinutes: 15,
    remember: "Don't ask again for this kind",
    details: [
      { as: "project", label: "Project", value: "demo" },
      { label: "Target", value: "staging", as: "mono" },
    ],
  };
}

function sshSignQuestion() {
  const id = nextId("sshsign");
  return {
    id,
    key: `ssh:${id}`,
    project: "demo",
    kind: "ssh-key",
    unlock: false,
    icon: "terminal-2",
    action: "Shell session",
    details: [
      { as: "project", label: "Project", value: "demo" },
      { label: "Key", value: "id_ed25519", as: "mono" },
    ],
  };
}

function sshUnlockQuestion() {
  const id = nextId("sshunlock");
  return {
    id,
    key: `ssh:${id}`,
    project: "demo",
    kind: "ssh-key",
    unlock: true,
    icon: "terminal-2",
    action: "Shell session",
    details: [
      { as: "project", label: "Project", value: "demo" },
      { label: "Key", value: "id_ed25519", as: "mono" },
    ],
  };
}

function gitPassphraseQuestion() {
  const id = nextId("gitpass");
  return {
    id,
    key: `git:${id}`,
    project: "demo",
    kind: "git",
    action: "fetch",
    prompt: "Enter passphrase for key '/home/user/.ssh/id_ed25519':",
  };
}

async function wirePromptStub(page) {
  let queue = [];
  const posts = [];

  await page.route("**/update/check*", (route) => route.fulfill({
    status: 200,
    contentType: "application/json",
    body: JSON.stringify({
      supported: true,
      current: "dev",
      latest: "dev",
      available: false,
      writable: false,
      releases: [],
    }),
  }));

  await page.route("**/git/prompt", (route) => {
    const req = route.request();
    if (req.method() === "GET") {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ questions: queue }),
      });
    }
    if (req.method() === "POST") {
      const body = req.postDataJSON();
      posts.push(body);
      queue = queue.filter((q) => q.id !== body.id);
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ ok: true }),
      });
    }
    return route.continue();
  });

  const trigger = async (question) => {
    queue = [question];
    await page.evaluate(() => document.dispatchEvent(new CustomEvent("dc:dialog-closed")));
    await page.locator(`${POPUP} .dc-ask-title`).waitFor({ state: "visible", timeout: 8000 });
  };

  const clearPosts = () => { posts.length = 0; };
  const waitClosed = () => page.waitForSelector(".swal2-container", { state: "detached", timeout: 5000 });
  const waitPost = async (count = 1) => {
    const deadline = Date.now() + 5000;
    while (posts.length < count && Date.now() < deadline) await sleep(25);
    assert(posts.length >= count, `expected ${count} POST /git/prompt, got ${posts.length}`);
  };

  return { posts, trigger, clearPosts, waitClosed, waitPost };
}

const popupFocused = (page) => page.evaluate(() => document.activeElement === document.querySelector(".swal2-popup"));
const waitConfirmEnabled = (page) => page.waitForFunction(() => document.querySelector(".swal2-confirm")?.disabled === false, null, { timeout: 5000 });

async function assertBoxVisible(page, selector, label) {
  const box = await page.locator(selector).boundingBox();
  assert(box && box.width > 0 && box.height > 0, `${label} is not visible`);
  return box;
}

async function assertMobileFits(page) {
  await page.locator(POPUP).evaluate((popup) => Promise.all(popup.getAnimations().map((a) => a.finished)));
  const popup = await assertBoxVisible(page, POPUP, "popup");
  const confirm = await assertBoxVisible(page, CONFIRM, "confirm button");
  const deny = await assertBoxVisible(page, DENY, "deny button");
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= 390), "page overflows 390px viewport");
  assert(popup.x >= 0 && popup.x + popup.width <= 390, `popup overflows viewport: ${JSON.stringify(popup)}`);
  for (const [name, box] of [["confirm", confirm], ["deny", deny]]) {
    assert(
      box.x >= 0 && box.x + box.width <= 390
      && box.x >= popup.x && box.x + box.width <= popup.x + popup.width
      && box.y >= popup.y && box.y + box.height <= popup.y + popup.height,
      `${name} button outside popup or viewport: ${JSON.stringify(box)} vs ${JSON.stringify(popup)}`,
    );
  }
  assert(deny.x + deny.width <= confirm.x || confirm.x + confirm.width <= deny.x, "confirm and deny buttons overlap");
  return { popup, confirm, deny };
}

L.runFeature("DIALOG-DEFER", async ({ page, run, mobilePage }) => {
  let scratch = null;
  const stub = await wirePromptStub(page);
  await page.evaluate(() => localStorage.removeItem("dc-update"));

  await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  if (await page.locator(FILTER).count() === 0) {
    scratch = `defer${Date.now()}`;
    await L.createProject(page, scratch);
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  }
  assert((await L.waitUpgraded(page, ["dc-notifications"])).length === 0, "dc-notifications did not upgrade");

  try {
    await run("approval dialog defers confirm, blocks Space and Enter, Escape denies and restores focus, focuses Approve after delay without stealing focus", async () => {
      stub.clearPosts();
      await page.locator(FILTER).focus();
      assert(await page.locator(FILTER).evaluate((el) => document.activeElement === el), "project filter did not take focus");

      await stub.trigger(approvalQuestion());

      const confirm = page.locator(CONFIRM);
      const deny = page.locator(DENY);
      await assertBoxVisible(page, CONFIRM, "Approve button");
      await assertBoxVisible(page, DENY, "Deny button");
      assert((await confirm.textContent()).trim() === "Approve", `confirm label: ${await confirm.textContent()}`);
      assert((await deny.textContent()).trim() === "Deny", `deny label: ${await deny.textContent()}`);
      assert(await confirm.isDisabled(), "Approve must start disabled");
      assert(await deny.isEnabled(), "Deny must start enabled");
      assert(await popupFocused(page), "popup must take focus immediately");

      const labelled = await page.locator(POPUP).evaluate((popup) => {
        const id = popup.getAttribute("aria-labelledby");
        const heading = popup.querySelector(".dc-ask-title");
        return Boolean(id && heading && document.getElementById(id) === heading);
      });
      assert(labelled, "aria-labelledby does not point to .dc-ask-title");

      await sleep(50);
      assert(await popupFocused(page), "checkbox stole focus after 50ms");

      await page.keyboard.press("Space");
      assert(!(await page.locator(CHECKBOX).isChecked()), "Space toggled the checkbox");

      await page.keyboard.press("Enter");
      await sleep(40);
      assert(await page.isVisible(POPUP), "Enter closed approval dialog while disabled");
      assert(stub.posts.length === 0, `Enter posted while disabled: ${JSON.stringify(stub.posts)}`);

      await page.click(DENY);
      await stub.waitClosed();
      await stub.waitPost(1);

      stub.clearPosts();
      await page.locator(FILTER).focus();
      await stub.trigger(approvalQuestion());
      assert(await confirm.isDisabled(), "fresh Approve must start disabled");

      for (let i = 0; i < 3; i += 1) {
        await page.keyboard.press("Tab");
        assert(await page.evaluate(() => {
          const btn = document.querySelector(".swal2-confirm");
          const pop = document.querySelector(".swal2-popup");
          return btn && btn.disabled && document.activeElement !== btn && pop.contains(document.activeElement);
        }), `Tab ${i + 1} left popup or landed on disabled confirm`);
      }

      assert(await confirm.isDisabled(), "confirm unlocked before Escape test");
      await page.keyboard.press("Escape");
      await stub.waitClosed();
      await stub.waitPost(1);
      assert(stub.posts[0].approve === false && stub.posts[0].remember === false, `Escape posted ${JSON.stringify(stub.posts[0])}`);
      await page.waitForSelector(`${FILTER}:focus`, { timeout: 500 });

      stub.clearPosts();
      await stub.trigger(approvalQuestion());
      const openedAt = Date.now();
      assert(await confirm.isDisabled(), "reopened Approve must start disabled");
      assert(await popupFocused(page), "reopened popup did not take focus");

      await waitConfirmEnabled(page);
      const elapsed = Date.now() - openedAt;
      assert(elapsed >= 300 && elapsed < 2500, `Approve unlocked after ${elapsed} ms`);
      assert(await page.evaluate(() => document.activeElement === document.querySelector(".swal2-confirm")), "unlock did not move focus to Approve");

      await page.keyboard.press("Enter");
      await stub.waitClosed();
      await stub.waitPost(1);
      assert(stub.posts[0].approve === true && stub.posts[0].remember === false, `confirm posted ${JSON.stringify(stub.posts[0])}`);

      stub.clearPosts();
      await stub.trigger(approvalQuestion());
      assert(await confirm.isDisabled(), "third Approve must start disabled");
      assert(await popupFocused(page), "third popup did not take focus");

      let denyFocused = false;
      for (let i = 0; i < 10; i += 1) {
        await page.keyboard.press("Tab");
        if (await page.evaluate(() => document.activeElement === document.querySelector(".swal2-deny"))) {
          denyFocused = true;
          break;
        }
      }
      assert(denyFocused, "Tab did not reach Deny before unlock");
      assert(await confirm.isDisabled(), "Approve unlocked before Tab reached Deny");

      await waitConfirmEnabled(page);
      assert(await page.evaluate(() => document.activeElement === document.querySelector(".swal2-deny")), "unlock stole focus from Deny");

      await page.keyboard.press("Enter");
      await stub.waitClosed();
      await stub.waitPost(1);
      assert(stub.posts[0].approve === false && stub.posts[0].remember === false, `Deny via Enter posted ${JSON.stringify(stub.posts[0])}`);
      return `unlocked after ${elapsed} ms`;
    });

    await run("SSH signing dialog without unlock defers confirm, blocks Enter, Escape cancels and restores focus, focuses Allow after delay", async () => {
      stub.clearPosts();
      await page.locator(FILTER).focus();
      assert(await page.locator(FILTER).evaluate((el) => document.activeElement === el), "project filter did not take focus");

      await stub.trigger(sshSignQuestion());

      const confirm = page.locator(CONFIRM);
      const deny = page.locator(DENY);
      await assertBoxVisible(page, CONFIRM, "Allow button");
      await assertBoxVisible(page, DENY, "Deny button");
      assert((await confirm.textContent()).trim() === "Allow", `confirm label: ${await confirm.textContent()}`);
      assert((await deny.textContent()).trim() === "Deny", `deny label: ${await deny.textContent()}`);
      assert(await confirm.isDisabled(), "Allow must start disabled");
      assert(await deny.isEnabled(), "Deny must start enabled");
      assert(await popupFocused(page), "SSH signing popup did not take focus");

      await page.keyboard.press("Enter");
      await sleep(40);
      assert(await page.isVisible(POPUP), "Enter closed SSH signing dialog while disabled");
      assert(stub.posts.length === 0, `Enter posted while disabled: ${JSON.stringify(stub.posts)}`);

      assert(await confirm.isDisabled(), "Allow unlocked before Escape test");
      await page.keyboard.press("Escape");
      await stub.waitClosed();
      await stub.waitPost(1);
      assert(stub.posts[0].cancel === true, `Escape posted ${JSON.stringify(stub.posts[0])}`);
      await page.waitForSelector(`${FILTER}:focus`, { timeout: 500 });

      stub.clearPosts();
      await stub.trigger(sshSignQuestion());
      const openedAt = Date.now();
      assert(await confirm.isDisabled(), "reopened Allow must start disabled");
      assert(await popupFocused(page), "reopened SSH signing popup did not take focus");

      await waitConfirmEnabled(page);
      const elapsed = Date.now() - openedAt;
      assert(elapsed >= 300 && elapsed < 2500, `Allow unlocked after ${elapsed} ms`);
      assert(await page.evaluate(() => document.activeElement === document.querySelector(".swal2-confirm")), "unlock did not move focus to Allow");

      await page.keyboard.press("Enter");
      await stub.waitClosed();
      await stub.waitPost(1);
      assert(stub.posts[0].cancel === false, `Allow confirm posted ${JSON.stringify(stub.posts[0])}`);
      return `unlocked after ${elapsed} ms`;
    });

    await run("SSH unlock dialog keeps confirm enabled immediately and autofocuses the password field", async () => {
      stub.clearPosts();
      await stub.trigger(sshUnlockQuestion());

      const confirm = page.locator(CONFIRM);
      assert((await confirm.textContent()).trim() === "Unlock and sign", `confirm label: ${await confirm.textContent()}`);
      assert(await confirm.isEnabled(), "Unlock and sign must be enabled immediately");

      await page.waitForFunction(
        (sel) => document.activeElement === document.querySelector(sel),
        PASSWORD,
        { timeout: 3000 },
      );

      await page.click(DENY);
      await stub.waitClosed();
      await stub.waitPost(1);
      assert(stub.posts[0].cancel === true, `Deny posted ${JSON.stringify(stub.posts[0])}`);
    });

    await run("git passphrase prompt keeps confirm enabled immediately and autofocuses the password field", async () => {
      stub.clearPosts();
      await stub.trigger(gitPassphraseQuestion());

      const confirm = page.locator(CONFIRM);
      assert((await confirm.textContent()).trim() === "Unlock", `confirm label: ${await confirm.textContent()}`);
      assert(await confirm.isEnabled(), "Unlock must be enabled immediately");

      await page.waitForFunction(
        (sel) => document.activeElement === document.querySelector(sel),
        PASSWORD,
        { timeout: 3000 },
      );

      await page.click(CANCEL);
      await stub.waitClosed();
      await stub.waitPost(1);
      assert(stub.posts[0].cancel === true, `Cancel posted ${JSON.stringify(stub.posts[0])}`);
    });

    await run("390px touch viewport defers approval and SSH signing cleanly with no overflow or width shift", async () => {
      const mp = await mobilePage();
      const mStub = await wirePromptStub(mp);
      await mp.evaluate(() => localStorage.removeItem("dc-update"));
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      assert((await L.waitUpgraded(mp, ["dc-notifications"])).length === 0, "dc-notifications did not upgrade on mobile");

      mStub.clearPosts();
      await mStub.trigger(approvalQuestion());
      assert(await mp.locator(CONFIRM).isDisabled(), "mobile Approve must start disabled");
      assert(await mp.locator(DENY).isEnabled(), "mobile Deny must start enabled");
      assert(await popupFocused(mp), "mobile approval popup did not take focus");
      await sleep(50);
      assert(await popupFocused(mp), "mobile checkbox stole focus after 50ms");

      const before = await assertMobileFits(mp);
      await waitConfirmEnabled(mp);
      const after = await assertBoxVisible(mp, CONFIRM, "unlocked mobile Approve");
      assert(Math.abs(after.width - before.confirm.width) <= 1, `confirm width shifted from ${before.confirm.width} to ${after.width}`);
      await mp.tap(DENY);
      await mStub.waitClosed();
      await mStub.waitPost(1);

      mStub.clearPosts();
      await mStub.trigger(approvalQuestion());
      assert(await mp.locator(CONFIRM).isDisabled(), "second mobile Approve must start disabled");
      await mp.tap(DENY);
      await mStub.waitClosed();
      await mStub.waitPost(1);
      assert(mStub.posts[0].approve === false, `mobile Deny posted ${JSON.stringify(mStub.posts[0])}`);

      mStub.clearPosts();
      await mStub.trigger(sshSignQuestion());
      assert(await mp.locator(CONFIRM).isDisabled(), "mobile SSH Allow must start disabled");
      assert(await mp.locator(DENY).isEnabled(), "mobile SSH Deny must start enabled");
      await assertMobileFits(mp);
      await mp.tap(DENY);
      await mStub.waitClosed();
      await mStub.waitPost(1);
      assert(mStub.posts[0].cancel === true, `mobile SSH Deny posted ${JSON.stringify(mStub.posts[0])}`);
      return `confirm width ${before.confirm.width} then ${after.width} px`;
    });
  } finally {
    if (scratch) await L.deleteProject(page, scratch);
  }
});
