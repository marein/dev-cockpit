const L = require("./lib");
const { assert, BASE } = L;

// Documentation: the rail's Docs entry and the /docs page. The content
// (navigation, terminal and editor controls, gestures inline with their topic,
// notifications, push delivery, settings tips) comes from Go
// (internal/web/render/docs.go); the page renders the topics as rows of the
// list column and as one section each on the work surface, a list group of
// title/description rows per section. Built from Tabler components only.

const TOPICS = ["navigation", "assistants", "triggers", "terminals", "editor", "docker", "browser", "notifications", "push", "settings"];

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
    assert(!/\bsession\b/i.test(text.replaceAll("--session-cookie-key", "")), "user-facing terminology includes session");
  });

  await run("docs describe the global switcher, shell bell, and push settings", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    const text = await docsText(page);
    assert(/Ctrl\s*\+\s*Ctrl/.test(text), "double Ctrl shortcut missing");
    assert(text.includes("printf '\\a'"), "shell bell example missing");
    assert(/Web push/.test(text) && /Webhooks/.test(text), "push channels missing");
    assert(/Restore terminals at startup/.test(text) && /Separate history per shell/.test(text) && /Back up/.test(text), "settings tips missing");
    assert(await page.locator('#push a[href="/settings/notifications#settings-webpush"]').count() === 1, "push settings link missing");
    // The rail leads to /setup too, so the topic link is scoped to its topic.
    assert(await page.locator('#settings a[href="/setup"]').count() === 1, "the link to the settings is missing");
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

  await run("the global triggers are a topic of their own beside the assistants", async () => {
    const heads = (topic) => page.locator(`section#${topic} .dc-docs-item-head`).allTextContents();
    assert((await heads("triggers")).some((head) => head.includes("What it runs on")), "the topic does not say what a trigger runs on");
    assert(!(await heads("assistants")).some((head) => /global trigger/i.test(head)), "a global trigger is documented below the assistants");
    assert((await page.locator("section#triggers").innerText()).includes("does a task for you on a schedule or when something happens"), "the topic does not say what it is good for");
    assert(await page.locator('section#triggers a[href="/triggers"]').count() === 1, "the topic does not open the triggers");
  });

  await run("the assistants topic describes the templates sheet behind its icon with the bounds the sheet names, how a placeholder is written, and both sheets their save keys", async () => {
    await page.goto(`${BASE}/docs#assistants`, { waitUntil: "domcontentloaded" });
    const [row, memory] = await page.evaluate(() => ["Messages you send again and again", "It remembers you"].map((title) => {
      const item = [...document.querySelectorAll("section#assistants .list-group-item")].find((node) => node.textContent.includes(title));
      return item ? {
        text: item.textContent.replace(/\s+/g, " "),
        icon: !!item.querySelector("i.ti-template"),
        keys: [...item.querySelectorAll("kbd")].map((k) => k.textContent.trim()).join(" "),
      } : null;
    }));
    assert(row && row.icon && memory, "the templates row, its icon or the memory row is missing");
    for (const want of ["beside the brain", "assistant's editor tab", "read by none", "up to 60 characters", "up to 32 KB", "{{name}}", "{{name:default}}", "up to 40 letters", "anything else stays text", "deletes it after a question", "another device"]) {
      assert(row.text.includes(want), `the templates row misses ${JSON.stringify(want)}: ${row.text}`);
    }
    for (const [name, keys] of [["templates", row.keys], ["memory", memory.keys]]) {
      assert(keys.includes("Ctrl Enter") && keys.includes("Cmd Enter"), `the ${name} row names the keys ${keys}`);
    }
  });

  await run("the assistants topic describes the template picker with its icon, both shortcuts, the placeholder form and Save as template", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    const row = await page.evaluate(() => {
      const item = [...document.querySelectorAll("section#assistants .list-group-item")].find((node) => node.textContent.includes("Insert a template"));
      return item ? {
        text: item.textContent.replace(/\s+/g, " "),
        icon: !!item.querySelector("i.ti-template"),
        keys: [...item.querySelectorAll("kbd")].map((k) => k.textContent.trim()).join(" "),
      } : null;
    });
    assert(row && row.icon, "the picker's row or its icon is missing");
    assert(row.keys.includes("Ctrl Alt P") && row.keys.includes("Cmd Option P") && row.keys.includes("Ctrl Enter") && row.keys.includes("Cmd Enter"), `the picker's row names the keys ${row.keys}`);
    for (const want of ["right end of the message box", "three you inserted last first", "same order on every device", "at the cursor", "sends nothing", "one field per name", "used twice is one field", "inserts from the last", "goes back to the list", "keeps its placeholder", "nothing else on the page takes the focus", "filters by title and text", "from eight templates on", "Save as template", "no template yet", "in front of the focused group"]) {
      assert(row.text.includes(want), `the picker's row misses ${JSON.stringify(want)}: ${row.text}`);
    }
    assert(!row.text.includes("asks first"), `the picker's row still names a question before sending: ${row.text}`);
  });

  await run("the questions entry promises a red box only where a question carries one", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    const row = await page.evaluate(() => [...document.querySelectorAll(".list-group-item")].find((item) => item.textContent.includes("Questions before an action"))?.textContent || "");
    assert(row.includes("where more goes along with it, a red box spells it out"), "the questions entry does not make the red box conditional");
    assert(row.includes("In the update, approval and SSH signing dialogs, the main button starts disabled and takes focus only after a short delay so a stray Enter cannot confirm them."), "the questions entry omits the dialog delay");
    assert(!row.includes("a red box spells out what happens"), "the questions entry promises a red box on every destructive question");
  });

  await run("the notes entry folds by the chevron or the first words, every kind folded at the start", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    const row = await page.evaluate(() => [...document.querySelectorAll("section#assistants .list-group-item")].find((item) => item.textContent.includes("A note: the cockpit speaks"))?.textContent.replace(/\s+/g, " ") || "");
    assert(row.includes("The chevron or a tap on the first words folds and unfolds a note."), `the notes entry does not say what the chevron and the first words do: ${row}`);
    assert(row.includes("Notes arrive folded. Kinds switched on under Settings › Assistants › Thread arrive unfolded, on every device."), `the notes entry names other defaults: ${row}`);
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

  await run("the assistants topic describes project tags and tag delete and merge approvals", async () => {
    await page.goto(`${BASE}/docs#assistants`, { waitUntil: "domcontentloaded" });
    const [jobs, approvals] = await page.evaluate(() => ["It hands work over and steers it", "Approvals"].map((title) => {
      const item = [...document.querySelectorAll("section#assistants .list-group-item")].find((node) => node.textContent.trim().startsWith(title));
      return item ? item.textContent.replace(/\s+/g, " ") : "";
    }));
    assert(jobs.includes("manages project tags"), `jobs docs missing project tags: ${jobs}`);
    assert(approvals.includes("project tags") && approvals.includes("a tag merge") && approvals.includes("the tags with their color and projects"), `approvals docs missing tag approvals: ${approvals}`);
  });

  await run("the assistants topic describes the quote tray, per quote replies, jump highlight and narrow head fold", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    const [quote, narrow] = await page.evaluate(() => ["Quote a passage", "A narrow thread"].map((title) => {
      const item = [...document.querySelectorAll("section#assistants .list-group-item")].find((node) => node.textContent.trim().startsWith(title));
      return item ? {
        text: item.textContent.replace(/\s+/g, " "),
        quoteIcon: !!item.querySelector("i.ti-quote"),
        replyIcon: !!item.querySelector("i.ti-message-2"),
        keys: [...item.querySelectorAll("kbd")].map((k) => k.textContent.trim()).join(" "),
      } : null;
    }));
    assert(quote && quote.quoteIcon && quote.replyIcon && narrow, "the quote row, its icons or the narrow thread row is missing");
    assert(quote.keys.includes("Q") && quote.keys.includes("Esc"), `the quote row names keys ${quote.keys}`);
    for (const want of ["Quote and Copy", "turns into Quote while the selection stands", "a Markdown file open in the Files tab the same way", "a bar at the foot of the open file counts the quotes", "up to 10 per message", "pair that reply with the first quote", "add or edit its reply", "jump to the message and highlight the quoted passage", "open the file in the Files tab and highlight the passage", "A click on the file name in the card with Ctrl or Cmd opens the file in the editor in a new tab", "Show more and Show less", "A shared link shows the quote cards"]) {
      assert(quote.text.includes(want), `the quote row misses ${JSON.stringify(want)}: ${quote.text}`);
    }
    assert(narrow.text.includes("two or more of Quote, Pin and Speak"), `the narrow thread row reads: ${narrow.text}`);
  });
});
