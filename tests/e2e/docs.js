const L = require("./lib");
const { assert, BASE } = L;

// Documentation: the rail's Docs entry and the /docs page. The content
// (navigation, terminal and editor controls, gestures inline with their topic,
// notifications, push delivery, settings tips) comes from Go
// (internal/web/render/docs.go); the page renders the topics as rows of the
// list column and as one section each on the work surface, a list group of
// title/description rows per section. Built from Tabler components only.

const TOPICS = ["navigation", "terminals", "editor", "docker", "browser", "notifications", "push", "settings", "loading"];

const docsText = (page) => page.locator(".dc-work-body").evaluate((el) => el.textContent);

// A throwaway instance built from a dev tree offers an update on first visit;
// the modal would swallow the panel click. Deny it, never confirm.
async function dismissUpdate(page) {
  const cancel = page.locator(".swal2-cancel");
  // The check runs against the network, so the modal can still be on its way.
  try {
    await cancel.waitFor({ state: "visible", timeout: 2000 });
  } catch {
    return;
  }
  await cancel.click();
  await page.waitForSelector(".swal2-container", { state: "detached", timeout: 5000 });
}

L.runFeature("DOCS", async ({ page, run }) => {
  await run("the docs page lists every topic in the list column and as a section", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    assert(await page.locator('.dc-rail a[href="/docs"].active').count() === 1, "Docs rail entry is not active");
    assert(await page.locator("h1", { hasText: "Documentation" }).count() === 1, "documentation heading missing");
    for (const topic of TOPICS) {
      assert(await page.locator(`section#${topic}`).count() === 1, `missing topic ${topic}`);
      assert(await page.locator(`.dc-ctx a[href="#${topic}"]`).count() === 1, `topic ${topic} missing from the list column`);
    }
    await dismissUpdate(page);
    assert(await page.locator("section#editor").getByText("Quick open").count() >= 1, "the editor topic has no rows");
    const text = await docsText(page);
    assert(!/\bsession\b/i.test(text), "user-facing terminology includes session");
  });

  await run("docs describe the global switcher, shell bell, and push settings", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    const text = await docsText(page);
    assert(/Ctrl\s*\+\s*Ctrl/.test(text), "double Ctrl shortcut missing");
    assert(text.includes("printf '\\a'"), "shell bell example missing");
    assert(/Web push/.test(text) && /Webhooks/.test(text), "push channels missing");
    assert(/Restore terminals at startup/.test(text) && /Separate history per shell/.test(text) && /Back up/.test(text), "settings tips missing");
    assert(await page.locator('#push a[href="/settings/notifications#settings-webpush"]').count() === 1, "push settings link missing");
    // The main nav carries /settings/general too, so the topic link is scoped
    // to the settings topic.
    assert(await page.locator('#settings a[href="/settings/general"]').count() === 1, "general settings link missing");
  });

  await run("the plus menu names Cmd+T, the assistants Ctrl+T and Cmd+T, deleting the open assistant Ctrl+Shift+X", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(page);
    for (const [topic, title, want] of [
      ["terminals", "Open the plus menu", ["Cmd+T"]],
      ["assistants", "Start a new assistant", ["Ctrl+T", "Cmd+T"]],
      ["assistants", "Delete the open assistant", ["Ctrl+Shift+X"]],
    ]) {
      const keys = await page.evaluate(([topic, title]) => {
        const row = [...document.querySelectorAll(`section#${topic} .list-group-item`)].find((item) => item.textContent.includes(title));
        return row ? [...row.querySelectorAll(".text-nowrap")].filter((alt) => alt.querySelector("kbd")).map((alt) => [...alt.querySelectorAll("kbd")].map((cap) => cap.textContent.trim()).join("+")) : null;
      }, [topic, title]);
      assert(JSON.stringify(keys) === JSON.stringify(want), `${topic} "${title}" names ${JSON.stringify(keys)}`);
    }
  });

  await run("named controls carry their own icon", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    // One control per topic, each one named in the text beside its icon: the
    // coder's files button, the stream refresh, the editor's preview, and the
    // git button on a project row.
    for (const [topic, icon] of [["terminals", "ti-upload"], ["terminals", "ti-refresh"], ["editor", "ti-eye"], ["navigation", "ti-brand-git"]]) {
      assert(await page.locator(`#${topic} .list-group-item i.${icon}`).count() >= 1, `${icon} missing in ${topic}`);
    }
  });

  await run("the questions entry promises a red box only where a question carries one", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    const row = await page.evaluate(() => [...document.querySelectorAll(".list-group-item")].find((item) => item.textContent.includes("Questions before an action"))?.textContent || "");
    assert(row.includes("where more goes along with it, a red box spells it out"), "the questions entry does not make the red box conditional");
    assert(!row.includes("a red box spells out what happens"), "the questions entry promises a red box on every destructive question");
  });

  await run("the browser extension's install part stands as one block per browser, headed by its name, and says once in bold that it is not signed", async () => {
    await page.goto(`${BASE}/docs#browser`, { waitUntil: "domcontentloaded" });
    const seen = await page.evaluate(() => {
      const topic = document.querySelector("section#browser");
      return {
        heads: [...topic.querySelectorAll(".list-group-item .dc-docs-item-head")].slice(0, 4).map((head) => head.textContent.trim()),
        bold: [...topic.querySelectorAll("b")].map((b) => b.textContent.trim()),
      };
    });
    assert(JSON.stringify(seen.heads) === JSON.stringify(["Chrome and Edge", "Firefox", "Safari", "Setup"]), `the blocks are ${JSON.stringify(seen.heads)}`);
    assert(JSON.stringify(seen.bold) === JSON.stringify(["The extension is not signed, signing can be added if it is wanted."]), `the bold text is ${JSON.stringify(seen.bold)}`);
    assert(!/Xcode|developer account|addons\.mozilla\.org/.test(await docsText(page)), "the docs still explain signing");
  });

  await run("how a page loads draws its before and after as inline diagrams in the page's colors, loading nothing", async () => {
    const fetched = [];
    page.on("request", (request) => fetched.push(request.url()));
    await page.goto(`${BASE}/docs#loading`, { waitUntil: "load" });
    const seen = await page.evaluate(() => {
      const topic = document.querySelector("section#loading");
      const rows = [...topic.querySelectorAll(".list-group-item")];
      const svg = (title) => rows.find((row) => row.querySelector(".dc-docs-item-head").textContent.trim() === title)?.querySelector("svg");
      const read = (node) => {
        if (!node) return null;
        const box = node.getBoundingClientRect();
        const label = node.querySelector("text");
        return {
          width: box.width,
          height: box.height,
          external: [...node.querySelectorAll("[href], [src], image, use, script, foreignObject")].length,
          texts: [...node.querySelectorAll("text")].map((text) => text.textContent),
          ink: label && getComputedStyle(label).fill,
          paper: getComputedStyle(document.body).color,
        };
      };
      return { before: read(svg("Before")), after: read(svg("Now")) };
    });
    for (const [name, diagram] of Object.entries(seen)) {
      assert(diagram, `the ${name} diagram is missing`);
      assert(diagram.width > 300 && diagram.height > 100, `the ${name} diagram is ${diagram.width}x${diagram.height}`);
      assert(diagram.external === 0, `the ${name} diagram refers to something outside it`);
      assert(diagram.ink === diagram.paper, `the ${name} diagram's names wear ${diagram.ink}, the page ${diagram.paper}`);
    }
    assert(seen.before.texts.some((text) => text.includes("git")) && seen.before.texts.includes("the page swaps only now"), `before reads ${JSON.stringify(seen.before.texts)}`);
    for (const want of ["GET /assistants/projects", "GET /assistants/jobs", "GET /terminal-tabs", "fingerprint held: no git", "one read per round"]) {
      assert(seen.after.texts.includes(want), `the after diagram lacks ${want}: ${JSON.stringify(seen.after.texts)}`);
    }
    const foreign = fetched.filter((url) => !url.startsWith(BASE) && !url.includes("cdn.jsdelivr.net") && !url.startsWith("data:"));
    assert(!foreign.length, `the docs fetched ${foreign.join(", ")}`);
  });
});
