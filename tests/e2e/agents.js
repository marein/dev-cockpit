const L = require("./lib");
const { assert, sleep, submitBtn, confirmSwal, BASE } = L;

// Agents: agent definitions list, create, edit (identifier move), delete. Fields
// agent_id, agent_description, agent_instructions; edit carries hidden
// original_agent_id. Routes: GET /agents(/new|/:id/edit), POST /agents,
// POST /agents/:id, POST /agents/:id/delete. Agents feed the session agent select.
// Where the coder's CLI reads them the form also has the tools as rows (tool,
// opencode's with tool_on) added and removed in dc-rows, and a model input. A
// refused save answers 422 with the form, its reason and what was typed.

L.runFeature("AGENTS", async ({ page, run }) => {
  const tag = `ag-${Date.now().toString(36)}`;
  const id = `tcagent-${tag.slice(-5)}`;
  const id2 = `${id}-x`;
  await run("create -> appears -> edit moves id -> delete", async () => {
    await page.goto(`${BASE}/agents/new`, { waitUntil: "domcontentloaded" });
    await page.fill('input[name="agent_id"]', id); await page.fill('input[name="agent_description"]', "throwaway"); await page.fill('textarea[name="agent_instructions"]', "test only");
    await Promise.all([page.waitForURL(/\/agents(\?coder=\w+)?$/, { timeout: 10000 }), submitBtn(page, 'input[name="agent_id"]').click()]);
    assert(await page.evaluate((i) => document.body.innerHTML.includes(i), id), "agent not listed after create");
    await page.goto(`${BASE}/agents/${encodeURIComponent(id)}/edit`, { waitUntil: "domcontentloaded" });
    assert(await page.$('input[name="original_agent_id"]'), "no original_agent_id");
    assert((await page.inputValue('input[name="agent_id"]')) === id, "edit not prefilled");
    await page.fill('input[name="agent_id"]', id2);
    await Promise.all([page.waitForURL(/\/agents(\?coder=\w+)?$/, { timeout: 10000 }), submitBtn(page, 'input[name="agent_id"]').click()]);
    assert(await page.evaluate((ids) => document.body.innerHTML.includes(ids.n2) && !document.querySelector(`a[href*="${ids.n1}/edit"]`), { n1: id, n2: id2 }), "id move did not take");
    const del = await page.$(`form[action$="/agents/${id2}/delete"]`);
    assert(del, "no delete form");
    await (await del.$("button, input[type=submit]")).click(); await confirmSwal(page);
    await page.waitForFunction((i) => !document.querySelector(`form[action$="/agents/${i}/delete"]`), id2, { timeout: 8000 });
  });

  await run("tools list and model: add, remove, save, load back, refusal keeps what was typed", async () => {
    const base = `${BASE}/settings/coders/claude/agents`;
    const tid = `tctools-${tag.slice(-5)}`;
    const rows = () => page.$$eval('input[name="tool"]', (inputs) => inputs.filter((i) => i.getBoundingClientRect().height > 0).map((i) => i.value));
    await page.goto(`${base}/new`, { waitUntil: "domcontentloaded" });
    assert((await rows()).length === 0, "a new agent shows tool rows");
    await page.fill('input[name="agent_id"]', tid); await page.fill('input[name="agent_description"]', "throwaway"); await page.fill('textarea[name="agent_instructions"]', "test only");
    for (const name of ["Read", "Grep", "Bash(git log:*)"]) { await page.click("[data-row-add]"); await page.keyboard.type(name); }
    await page.locator("[data-rows] [data-row-remove]").nth(1).click();
    assert(JSON.stringify(await rows()) === JSON.stringify(["Read", "Bash(git log:*)"]), `rows after remove: ${JSON.stringify(await rows())}`);
    await page.fill('input[name="model"]', "haiku");
    await Promise.all([page.waitForURL(/\/agents$/, { timeout: 10000 }), submitBtn(page, 'input[name="agent_id"]').click()]);
    await page.goto(`${base}/${tid}/edit`, { waitUntil: "domcontentloaded" });
    assert(JSON.stringify(await rows()) === JSON.stringify(["Read", "Bash(git log:*)"]), `tools not loaded back: ${JSON.stringify(await rows())}`);
    assert((await page.inputValue('input[name="model"]')) === "haiku", "model not loaded back");
    await page.click("[data-row-add]"); await page.keyboard.type("Read");
    await page.fill('input[name="model"]', "opus");
    await submitBtn(page, 'input[name="agent_id"]').click();
    await page.waitForSelector(".alert-danger", { state: "visible", timeout: 10000 });
    assert((await page.textContent(".alert-danger")).includes("listed twice"), "no reason shown");
    assert(JSON.stringify(await rows()) === JSON.stringify(["Read", "Bash(git log:*)", "Read"]) && (await page.inputValue('input[name="model"]')) === "opus", "the refusal lost what was typed");
    assert(page.url().endsWith(`/agents/${tid}/edit`), `refusal moved to ${page.url()}`);
    await page.goto(`${base}/${tid}/edit`, { waitUntil: "domcontentloaded" });
    assert((await page.inputValue('input[name="model"]')) === "haiku", "a refused save was written");
    const del = await page.request.post(`${base}/${tid}/delete`, { form: { csrf_token: await page.getAttribute('meta[name="csrf-token"]', "content") } });
    assert(del.ok(), `delete answered ${del.status()}`);
  });

  await run("opencode: each tool row has on and off, codex: model alone", async () => {
    await page.goto(`${BASE}/settings/coders/opencode/agents/new`, { waitUntil: "domcontentloaded" });
    await page.click("[data-row-add]");
    const sw = await page.$$eval('[data-rows] select[name="tool_on"]', (s) => s.map((x) => x.value));
    assert(JSON.stringify(sw) === '["on"]', `opencode row switch: ${JSON.stringify(sw)}`);
    await page.goto(`${BASE}/settings/coders/codex/agents/new`, { waitUntil: "domcontentloaded" });
    assert(!(await page.$("[data-row-add]")) && (await page.isVisible('input[name="model"]')), "codex shows tools or no model");
  });

  await run("validation: identifier and description required", async () => {
    await page.goto(`${BASE}/agents/new`, { waitUntil: "domcontentloaded" });
    const req = await page.evaluate(() => ({ id: document.querySelector('input[name="agent_id"]').required, desc: document.querySelector('input[name="agent_description"]').required, ml: document.querySelector('input[name="agent_id"]').maxLength }));
    assert(req.id && req.desc && req.ml === 120, `validation attrs wrong: ${JSON.stringify(req)}`);
  });
});
