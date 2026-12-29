const fs = require("fs");
const path = require("path");
const L = require("./lib");
const deliveryChecks = require("./skill-mention-delivery");
const surfaceChecks = require("./skill-mention-surfaces");
const claudeChecks = require("./skill-mention-claude");
const { assert, BASE, dismissUpdate } = L;

// Leading / skill list in an assistant composer (dc-skill-mention,
// skill_mention.gohtml, GET /assistants/:id/skills) and slash turn delivery
// across all five coders (claude, codex, copilot, opencode, antigravity).
// Delivery and surface checks live in skill-mention-delivery.js and
// skill-mention-surfaces.js, the list the claude CLI answers in
// skill-mention-claude.js.
//
// Instance: AUX_DIR (default /tmp/dcsm) holds home/, projects/ and state/,
// mounted at the same host path inside dc-e2e:1.60.0, with tests/e2e/fakes
// ahead of real CLIs on PATH. Seeded SKILL.md files, scratch projects,
// assistants and share links are removed on exit.
//
// Gotchas: dev-cockpit writes the managed dev-cockpit-git skill at start, so
// cleanup deletes only the skill directories this runner seeded. Desktop
// autofocus prefetches /assistants/:id/skills, so slow and 500 checks install
// page.route before opening the assistant page.

const AUX = process.env.AUX_DIR || "/tmp/dcsm";
const HOME = path.join(AUX, "home");
const PROJECTS = path.join(AUX, "projects");
const STATE = path.join(AUX, "state");
const TAG = Date.now().toString(36).slice(-4);
const SCRATCH_PROJECT = `smproj-${TAG}`;
const DENY_PROJECT = `smdeny-${TAG}`;
const LIVE_SKILL = `livefresh-${TAG}`;
const BOX = "dc-assistant [data-assistant-input]";
const READY = "dc-assistant[ready]";
const ANSWERS = '[data-assistant-message][data-role="assistant"]';
const XSS_DESC = '<img src=x onerror="window.__skillXSS=1"> probe';

const SEEDED_DIRS = [];
const savedConfigs = new Map();

function writeSkill(root, dirName, lines) {
  const skillDir = path.join(root, dirName);
  assert(!fs.existsSync(skillDir), `${skillDir} already exists`);
  fs.mkdirSync(skillDir, { recursive: true });
  fs.writeFileSync(path.join(skillDir, "SKILL.md"), lines.join("\n") + "\n");
  SEEDED_DIRS.push(skillDir);
}

function writeConfig(file, content) {
  savedConfigs.set(file, fs.existsSync(file) ? fs.readFileSync(file, "utf8") : null);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, JSON.stringify(content) + "\n");
}

function buildFixture() {
  const claudeRoot = path.join(HOME, ".claude", "skills");
  const agentsRoot = path.join(HOME, ".agents", "skills");
  const codexRoot = path.join(HOME, ".codex", "skills");
  const codexSysRoot = path.join(HOME, ".codex", "skills", ".system");
  const copilotRoot = path.join(HOME, ".copilot", "skills");
  const opencodeRoot = path.join(HOME, ".config", "opencode", "skills");
  const agyGlobalRoot = path.join(HOME, ".gemini", "config", "skills");
  const agyBuiltinRoot = path.join(HOME, ".gemini", "antigravity-cli", "builtin", "skills");

  writeSkill(claudeRoot, "deploy", ["---", "name: deploy", "description: Ship the build", "---", "Deploy steps."]);
  writeSkill(claudeRoot, "predeploy", ["---", "name: predeploy", "description: Prepare release", "---", "Prep steps."]);
  writeSkill(claudeRoot, "alpha-audit", ["---", "name: alpha-audit", "description: Check dep targets", "---", "Alpha audit."]);
  writeSkill(claudeRoot, "beta-audit", ["---", "name: beta-audit", "description: Verify dep scripts", "---", "Beta audit."]);
  writeSkill(claudeRoot, "claude-bare", ["---", "name: claude-bare", "---", "Bare instructions."]);
  writeSkill(claudeRoot, "claude-xss", ["---", "name: claude-xss", `description: '${XSS_DESC}'`, "---", "Hostile desc."]);
  writeSkill(claudeRoot, "claude-hidden", ["---", "name: claude-hidden", "description: Hidden from slash menu", "user-invocable: false", "---", "Hidden."]);
  writeSkill(claudeRoot, "lint-check", ["---", "name: lint-check", "description: Run static analysis", "---", "Lint steps."]);
  writeSkill(claudeRoot, "release-notes", ["---", "name: release-notes", "description: Draft changelog lines", "---", "Release notes."]);
  writeSkill(claudeRoot, "test-suite", ["---", "name: test-suite", "description: Run full checks", "---", "Test suite."]);

  writeSkill(agentsRoot, "agent-shared", ["---", "name: agent-shared", "description: Shared across agent coders", "---", "Shared skill."]);

  writeSkill(codexRoot, "codex-review", ["---", "name: codex-review", "description: Review code in Codex", "---", "Codex review."]);
  writeSkill(codexSysRoot, "codex-sys", ["---", "name: codex-sys", "description: System Codex skill", "---", "System skill."]);

  writeSkill(copilotRoot, "copilot-fix", ["---", "name: copilot-fix", "description: Fix issues in Copilot", "---", "Copilot fix."]);
  writeSkill(copilotRoot, "copilot-hidden", ["---", "name: copilot-hidden", "description: Not user invocable", "user-invocable: false", "---", "Hidden copilot."]);
  writeSkill(copilotRoot, "copilot-off", ["---", "name: copilot-off", "description: Disabled in config", "---", "Disabled copilot."]);
  writeConfig(path.join(HOME, ".copilot", "config.json"), { disabledSkills: ["copilot-off"] });

  writeSkill(opencodeRoot, "opencode-scan", ["---", "name: opencode-scan", "description: Scan repo in OpenCode", "---", "OpenCode scan."]);
  writeSkill(opencodeRoot, "opencode-nodesc", ["---", "name: opencode-nodesc", "---", "No desc skill."]);
  writeSkill(path.join(HOME, "team-skills"), "opencode-team", ["---", "name: opencode-team", "description: Shared by the team", "---", "Team skill."]);
  writeConfig(path.join(HOME, ".config", "opencode", "opencode.json"), { skills: ["~/team-skills", "https://example.com/skills/"] });

  writeSkill(agyGlobalRoot, "agy-ship", ["---", "name: agy-ship", "description: Ship with Antigravity", "---", "Agy ship."]);
  writeSkill(agyGlobalRoot, "agy-disabled", ["---", "name: agy-disabled", "description: Slash disabled", "disable-slash-command: true", "---", "Disabled slash."]);
  writeSkill(agyGlobalRoot, "agy-override", ["---", "name: agy-override", "description: Global override wins", "---", "Global body."]);
  writeSkill(agyGlobalRoot, "clear", ["---", "name: clear", "description: Reserved CLI command", "---", "Reserved clear."]);
  writeSkill(agyBuiltinRoot, "agy-override", ["---", "name: agy-override", "description: Builtin overridden description", "---", "Builtin body."]);
  writeSkill(agyBuiltinRoot, "agy-builtin", ["---", "name: agy-builtin", "description: Builtin Antigravity skill", "---", "Builtin skill."]);

  const projDir = path.join(PROJECTS, SCRATCH_PROJECT);
  assert(!fs.existsSync(projDir), `${projDir} already exists`);
  fs.mkdirSync(projDir, { recursive: true });
  fs.writeFileSync(path.join(projDir, "sample.txt"), "hello skill mention\n");
}

function removeFixture() {
  for (const dir of SEEDED_DIRS.splice(0).reverse()) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
  fs.rmSync(path.join(HOME, ".claude", "skills", LIVE_SKILL), { recursive: true, force: true });
  for (const [file, content] of savedConfigs) {
    if (content === null) fs.rmSync(file, { force: true });
    else fs.writeFileSync(file, content);
  }
  savedConfigs.clear();
  for (const name of [SCRATCH_PROJECT, DENY_PROJECT]) {
    fs.rmSync(path.join(PROJECTS, name), { recursive: true, force: true });
  }
}

function hasManagedSkill(root) {
  return fs.existsSync(path.join(root, "dev-cockpit-git", "SKILL.md"));
}

function sortByName(items) {
  return [...items].sort((a, b) => {
    const la = a.name.toLowerCase();
    const lb = b.name.toLowerCase();
    return la !== lb ? (la < lb ? -1 : 1) : (a.name < b.name ? -1 : a.name > b.name ? 1 : 0);
  });
}

function expectedSkills(coderID) {
  const withManaged = (list, root) => {
    const out = [...list];
    if (hasManagedSkill(root) && !out.some((item) => item.name === "dev-cockpit-git")) {
      out.push({ name: "dev-cockpit-git", managed: true });
    }
    return sortByName(out);
  };
  switch (coderID) {
    case "claude":
      return withManaged([
        { name: "alpha-audit", description: "Check dep targets" },
        { name: "beta-audit", description: "Verify dep scripts" },
        { name: "claude-bare", description: "" },
        { name: "claude-xss", description: XSS_DESC },
        { name: "deploy", description: "Ship the build" },
        { name: "lint-check", description: "Run static analysis" },
        { name: "predeploy", description: "Prepare release" },
        { name: "release-notes", description: "Draft changelog lines" },
        { name: "test-suite", description: "Run full checks" },
      ], path.join(HOME, ".claude", "skills"));
    case "codex":
      return withManaged([
        { name: "agent-shared", description: "Shared across agent coders" },
        { name: "codex-review", description: "Review code in Codex" },
        { name: "codex-sys", description: "System Codex skill" },
      ], path.join(HOME, ".codex", "skills"));
    case "copilot":
      return withManaged([
        { name: "agent-shared", description: "Shared across agent coders" },
        { name: "copilot-fix", description: "Fix issues in Copilot" },
      ], path.join(HOME, ".copilot", "skills"));
    case "opencode":
      return withManaged([
        { name: "agent-shared", description: "Shared across agent coders" },
        { name: "alpha-audit", description: "Check dep targets" },
        { name: "beta-audit", description: "Verify dep scripts" },
        { name: "claude-bare", description: "" },
        { name: "claude-hidden", description: "Hidden from slash menu" },
        { name: "claude-xss", description: XSS_DESC },
        { name: "deploy", description: "Ship the build" },
        { name: "lint-check", description: "Run static analysis" },
        { name: "opencode-nodesc", description: "" },
        { name: "opencode-scan", description: "Scan repo in OpenCode" },
        { name: "opencode-team", description: "Shared by the team" },
        { name: "predeploy", description: "Prepare release" },
        { name: "release-notes", description: "Draft changelog lines" },
        { name: "test-suite", description: "Run full checks" },
      ], path.join(HOME, ".config", "opencode", "skills"));
    case "antigravity":
      return withManaged([
        { name: "agy-builtin", description: "Builtin Antigravity skill" },
        { name: "agy-override", description: "Global override wins" },
        { name: "agy-ship", description: "Ship with Antigravity" },
      ], path.join(HOME, ".gemini", "config", "skills"));
    default:
      throw new Error(`unknown coder ${coderID}`);
  }
}

async function csrf(page) {
  return page.evaluate(() => document.querySelector('meta[name="csrf-token"]').content);
}

async function postForm(page, url, fields) {
  return page.evaluate(async ([to, values]) => {
    const body = new URLSearchParams(values);
    body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(to, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" },
      body: body.toString(),
    });
    return { status: res.status, body: await res.json().catch(() => ({})) };
  }, [url, fields]);
}

async function newAssistant(page, coderID, title) {
  const made = await postForm(page, "/assistants/new", { form: "new", coder: coderID });
  assert(made.status === 200 && made.body.id, `creating ${coderID} assistant answered ${made.status}: ${JSON.stringify(made.body)}`);
  if (title) {
    const renamed = await postForm(page, `/assistants/${made.body.id}`, { form: "rename", title });
    assert(renamed.status === 200, `renaming ${coderID} assistant answered ${renamed.status}`);
  }
  return made.body.id;
}

async function deleteAssistant(page, id) {
  await page.request.post(`${BASE}/assistants/${id}`, {
    form: { csrf_token: await csrf(page), form: "delete" },
    headers: { Accept: "application/json" },
  });
}

async function openAssistant(page, id) {
  await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await dismissUpdate(page);
  await page.waitForSelector(READY, { timeout: 15000 });
  const missing = await L.waitUpgraded(page, ["dc-skill-mention", "dc-file-mention", "dc-template-picker"]);
  assert(!missing.length, `elements never upgraded: ${missing.join(", ")}`);
}

function readSkillState(rootSel = "dc-assistant") {
  const root = document.querySelector(rootSel);
  const panel = root?.querySelector("[data-skill-panel]");
  const input = root?.querySelector("[data-assistant-input]");
  const list = panel?.querySelector("[data-skill-list]");
  const busyEl = panel?.querySelector("[data-skill-busy]");
  const rect = panel ? panel.getBoundingClientRect() : { height: 0 };
  const rows = list ? [...list.querySelectorAll('[role="option"]')] : [];
  const visible = (el) => !!el && !el.hidden && getComputedStyle(el).display !== "none" && el.getBoundingClientRect().height > 0;
  return {
    shown: !!panel && !panel.hidden && getComputedStyle(panel).display !== "none" && rect.height > 0,
    title: panel?.querySelector(".dc-mention-head .text-truncate")?.textContent.trim() || "",
    count: panel?.querySelector("[data-skill-count]")?.textContent.trim() || "",
    listID: list?.id || "",
    ariaControls: input?.getAttribute("aria-controls") || "",
    ariaAuto: input?.getAttribute("aria-autocomplete") || "",
    described: input?.getAttribute("aria-activedescendant") || "",
    busy: list?.getAttribute("aria-busy") === "true",
    busyShown: visible(busyEl),
    note: panel?.querySelector("[data-skill-note]")?.textContent.trim() || "",
    names: rows.map((row) => row.dataset.skillName || ""),
    descs: rows.map((row) => {
      const desc = row.querySelector("[data-skill-desc]");
      return { text: desc?.textContent || "", shown: visible(desc) };
    }),
    nameMarks: rows.map((row) => [...row.querySelectorAll("[data-skill-name] mark")].map((m) => m.textContent)),
    descMarks: rows.map((row) => [...row.querySelectorAll("[data-skill-desc] mark")].map((m) => m.textContent)),
    active: rows.findIndex((row) => row.classList.contains("active")),
    activeID: rows.find((row) => row.classList.contains("active"))?.id || "",
    selected: rows.map((row) => row.getAttribute("aria-selected")),
    value: input?.value || "",
    caret: input ? input.selectionStart : -1,
    focused: document.activeElement === input,
  };
}

function skillState(page, rootSel = "dc-assistant") {
  return page.evaluate(readSkillState, rootSel);
}

async function waitSkill(page, predicateSource, arg = {}, { rootSel = "dc-assistant", timeout = 8000 } = {}) {
  const handle = await page.waitForFunction(
    ([fnSrc, readerSrc, sel, data]) => {
      const read = eval(`(${readerSrc})`);
      const pred = eval(`(${fnSrc})`);
      const s = read(sel);
      return pred(s, data) ? s : null;
    },
    [predicateSource.toString(), readSkillState.toString(), rootSel, arg],
    { timeout },
  );
  return handle.jsonValue();
}

async function resetBox(page, rootSel = "dc-assistant") {
  const box = `${rootSel} [data-assistant-input]`;
  await page.focus(box);
  await page.keyboard.press("Escape");
  await page.fill(box, "");
  await waitSkill(page, (s) => !s.shown && s.value === "", {}, { rootSel });
}

async function pasteIntoBox(page, text, rootSel = "dc-assistant") {
  const box = `${rootSel} [data-assistant-input]`;
  await page.evaluate((value) => {
    const helper = document.createElement("textarea");
    helper.dataset.skillPasteHelper = "1";
    helper.value = value;
    Object.assign(helper.style, { position: "fixed", left: "0", top: "0", width: "2px", height: "2px", opacity: "0" });
    document.body.append(helper);
    helper.focus({ preventScroll: true });
    helper.select();
  }, text);
  try {
    await page.keyboard.press("ControlOrMeta+C");
  } finally {
    await page.evaluate(() => document.querySelector("[data-skill-paste-helper]")?.remove());
  }
  await page.focus(box);
  await page.evaluate((sel) => {
    const el = document.querySelector(sel);
    const ac = new AbortController();
    window.__skillPaste = { ac, type: "" };
    el.addEventListener("input", (event) => { window.__skillPaste.type = event.inputType || ""; }, { once: true, signal: ac.signal });
  }, box);
  try {
    await page.keyboard.press("ControlOrMeta+V");
    const state = await waitSkill(page, (x, want) => x.value === want, text, { rootSel });
    const inputType = await page.evaluate(() => window.__skillPaste?.type || "");
    return { state, inputType };
  } finally {
    await page.evaluate(() => {
      window.__skillPaste?.ac.abort();
      delete window.__skillPaste;
    });
  }
}

async function waitIdle(page, timeout = 60000) {
  await page.waitForSelector(READY, { timeout: 15000 });
  await page.waitForFunction((sel) => {
    const nodes = document.querySelectorAll(sel);
    const settled = !nodes.length || nodes[nodes.length - 1].getAttribute("data-state") !== "streaming";
    return settled && !document.querySelector("dc-assistant")?.hasAttribute("running");
  }, ANSWERS, { timeout });
}

async function waitDraft(page, id, want) {
  await page.waitForFunction(
    async ([assistantID, expected]) => {
      const res = await fetch(`/assistants/${assistantID}/draft`, { headers: { Accept: "application/json" } });
      const data = await res.json().catch(() => ({}));
      return (data.text || "") === expected;
    },
    [id, want],
    { timeout: 8000, polling: 100 },
  );
}

buildFixture();
process.on("exit", removeFixture);

L.runFeature("SKILL MENTION", async ({ browser, page, run, bag }) => {
  const ids = {};
  try {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(page);

    await run("all five coders discover only their own invocable skills and empty coder state renders cleanly", async () => {
      const coders = ["claude", "codex", "copilot", "opencode", "antigravity"];
      for (const coderID of coders) {
        ids[coderID] = await newAssistant(page, coderID, `sm-${coderID}-${TAG}`);
      }
      const missingRes = await page.request.get(`${BASE}/assistants/no-such-skill-id/skills`);
      assert(missingRes.status() === 404, `unknown assistant answered ${missingRes.status()}`);
      assert(missingRes.headers()["cache-control"] === "no-store", `unknown assistant cache control was ${missingRes.headers()["cache-control"]}`);

      for (const coderID of coders) {
        const res = await page.request.get(`${BASE}/assistants/${ids[coderID]}/skills`);
        assert(res.status() === 200, `${coderID} skills API answered ${res.status()}`);
        assert(res.headers()["cache-control"] === "no-store", `${coderID} cache control was ${res.headers()["cache-control"]}`);
        const body = await res.json();
        const want = expectedSkills(coderID);
        assert(JSON.stringify(body.skills.map((s) => s.name)) === JSON.stringify(want.map((s) => s.name)),
          `${coderID} API names ${JSON.stringify(body.skills.map((s) => s.name))} != ${JSON.stringify(want.map((s) => s.name))}`);
        for (const exp of want) {
          const got = body.skills.find((s) => s.name === exp.name);
          if (exp.managed) assert(got.description.length > 0, `${coderID} managed skill lost description`);
          else if (exp.description === "") assert(!("description" in got) || got.description === "", `${coderID} ${exp.name} carried description ${got.description}`);
          else assert(got.description === exp.description, `${coderID} ${exp.name} description was ${JSON.stringify(got.description)}, want ${JSON.stringify(exp.description)}`);
        }

        await openAssistant(page, ids[coderID]);
        await resetBox(page);
        await page.keyboard.type("/");
        const s = await waitSkill(page, (x, names) => x.shown && !x.busy && JSON.stringify(x.names) === JSON.stringify(names), want.map((item) => item.name));
        assert(s.title === "Skills" && s.count === `${want.length} ${want.length === 1 ? "skill" : "skills"}`, `${coderID} popup head was ${JSON.stringify(s)}`);
        if (coderID === "claude") {
          const bareIndex = s.names.indexOf("claude-bare");
          const deployIndex = s.names.indexOf("deploy");
          assert(bareIndex >= 0 && !s.descs[bareIndex].shown, `claude-bare description was visible: ${JSON.stringify(s.descs[bareIndex])}`);
          assert(deployIndex >= 0 && s.descs[deployIndex].shown && s.descs[deployIndex].text === "Ship the build", `deploy description was ${JSON.stringify(s.descs[deployIndex])}`);
        }
        await page.keyboard.press("Escape");
      }

      const agyGlobal = path.join(HOME, ".gemini", "config", "skills");
      const agyBuiltin = path.join(HOME, ".gemini", "antigravity-cli", "builtin", "skills");
      const parkGlobal = `${agyGlobal}.park-${TAG}`;
      const parkBuiltin = `${agyBuiltin}.park-${TAG}`;
      fs.renameSync(agyGlobal, parkGlobal);
      fs.renameSync(agyBuiltin, parkBuiltin);
      try {
        await resetBox(page);
        await page.keyboard.type("/");
        const empty = await waitSkill(page, (x) => x.shown && !x.busy && x.count === "0 skills" && x.note === "No skills for this coder.");
        assert(empty.names.length === 0, `empty coder still listed rows: ${JSON.stringify(empty)}`);
        await page.keyboard.press("Escape");
      } finally {
        fs.renameSync(parkGlobal, agyGlobal);
        fs.renameSync(parkBuiltin, agyBuiltin);
      }
      await resetBox(page);
      await page.keyboard.type("/");
      await waitSkill(page, (x) => x.shown && !x.busy && x.names.includes("agy-ship"));
      await page.keyboard.press("Escape");
      return "5 coders verified plus empty coder state";
    });

    await run("trigger opens only at index 0 and closes on slash, space, caret move, selection, and blur", async () => {
      await openAssistant(page, ids.claude);
      await resetBox(page);
      await page.keyboard.type("/");
      let s = await waitSkill(page, (x) => x.shown && !x.busy && x.names.length > 0);
      assert(s.title === "Skills" && s.ariaControls === s.listID && s.listID.endsWith("-skill-list"), `aria controls wrong: ${JSON.stringify(s)}`);
      assert(s.ariaAuto === "list" && s.active === 0 && s.selected[0] === "true" && s.described === s.activeID && s.activeID, `initial selection wrong: ${JSON.stringify(s)}`);
      await page.keyboard.press("Escape");

      for (const blocked of ["hello /foo", " /foo"]) {
        await resetBox(page);
        await page.keyboard.type(blocked);
        s = await skillState(page);
        assert(!s.shown && s.value === blocked, `${JSON.stringify(blocked)} opened popup: ${JSON.stringify(s)}`);
      }
      await resetBox(page);
      await page.keyboard.type("a");
      await page.keyboard.press("Shift+Enter");
      await page.keyboard.type("/foo");
      s = await skillState(page);
      assert(!s.shown && s.value === "a\n/foo", `second line slash opened popup: ${JSON.stringify(s)}`);

      for (const pasted of ["/etc/hosts", "/"]) {
        await resetBox(page);
        const { state: afterPaste, inputType } = await pasteIntoBox(page, pasted);
        assert(inputType === "insertFromPaste", `paste of ${JSON.stringify(pasted)} used inputType ${JSON.stringify(inputType)}`);
        assert(!afterPaste.shown && afterPaste.value === pasted, `paste of ${JSON.stringify(pasted)} opened popup: ${JSON.stringify(afterPaste)}`);
      }

      await resetBox(page);
      await page.keyboard.type("/etc");
      await waitSkill(page, (x) => x.shown);
      await page.keyboard.type("/hosts");
      await waitSkill(page, (x) => !x.shown && x.value === "/etc/hosts");

      await resetBox(page);
      await page.keyboard.type("/deploy");
      await waitSkill(page, (x) => x.shown && x.names[0] === "deploy");
      await page.keyboard.type(" ");
      await waitSkill(page, (x) => !x.shown && x.value === "/deploy ");

      await resetBox(page);
      await page.keyboard.type("/zzz");
      await waitSkill(page, (x) => x.shown && x.names.length === 0);
      await page.keyboard.type(" ");
      await waitSkill(page, (x) => !x.shown && x.value === "/zzz ");

      await resetBox(page);
      await page.keyboard.type("/dep");
      await waitSkill(page, (x) => x.shown);
      for (let i = 0; i < 4; i += 1) await page.keyboard.press("ArrowLeft");
      await waitSkill(page, (x) => !x.shown && x.caret === 0);

      await resetBox(page);
      await page.fill(BOX, " tail");
      await page.evaluate((sel) => { const el = document.querySelector(sel); el.focus(); el.setSelectionRange(0, 0); }, BOX);
      await page.keyboard.type("/");
      await waitSkill(page, (x) => x.shown && x.value === "/ tail" && x.caret === 1);
      await page.keyboard.press("ArrowRight");
      await waitSkill(page, (x) => !x.shown && x.caret === 2);

      await resetBox(page);
      await page.keyboard.type("/dep");
      await waitSkill(page, (x) => x.shown);
      await page.keyboard.press("Shift+ArrowLeft");
      await waitSkill(page, (x) => !x.shown);

      await resetBox(page);
      await page.keyboard.type("/dep");
      await waitSkill(page, (x) => x.shown);
      await page.click("[data-assistant-scroll]");
      await waitSkill(page, (x) => !x.shown && !x.focused);
      return "index 0 trigger, paste ignored, all close rules verified";
    });

    await run("filtering ranks prefix, substring, description, alphabetical with marks, dead query, slow load, and 500 recovery", async () => {
      await openAssistant(page, ids.claude);
      await resetBox(page);
      await page.keyboard.type("/dep");
      const ranked = await waitSkill(page, (x) => x.shown && !x.busy && x.names.length === 4);
      assert(JSON.stringify(ranked.names) === JSON.stringify(["deploy", "predeploy", "alpha-audit", "beta-audit"]),
        `ranking order was ${JSON.stringify(ranked.names)}`);
      assert(ranked.count === "4 skills", `ranked count was ${ranked.count}`);
      assert(ranked.nameMarks[0].join("") === "dep" && ranked.nameMarks[1].join("") === "dep", `name marks missing: ${JSON.stringify(ranked.nameMarks)}`);
      assert(ranked.descMarks[2].join("") === "dep" && ranked.descMarks[3].join("") === "dep", `description marks missing: ${JSON.stringify(ranked.descMarks)}`);

      await resetBox(page);
      const beforeDead = await page.locator("[data-assistant-message]").count();
      await page.keyboard.type("/zzznohit");
      const dead = await waitSkill(page, (x) => x.shown && x.count === "0 skills");
      assert(dead.note === "No skill matches \u201czzznohit\u201d.", `dead query note was ${JSON.stringify(dead.note)}`);
      await page.keyboard.press("Tab");
      const afterTab = await skillState(page);
      assert(afterTab.shown && afterTab.focused && afterTab.value === "/zzznohit", `Tab on 0 matches did not stay consumed: ${JSON.stringify(afterTab)}`);
      await page.keyboard.type(" ");
      await waitSkill(page, (x) => !x.shown);

      await resetBox(page);
      await page.keyboard.type("/zzznohit");
      await waitSkill(page, (x) => x.shown && x.count === "0 skills");
      await page.keyboard.press("Enter");
      await page.waitForFunction((prev) => document.querySelectorAll("[data-assistant-message]").length > prev, beforeDead, { timeout: 15000 });
      await waitIdle(page);

      let releaseSlow;
      const slowGate = new Promise((resolve) => { releaseSlow = resolve; });
      const skillsPattern = `**/assistants/${ids.claude}/skills`;
      await page.route(skillsPattern, async (route) => {
        await slowGate;
        await route.continue();
      });
      try {
        await openAssistant(page, ids.claude);
        const beforeSlow = await page.locator("[data-assistant-message]").count();
        await page.focus(BOX);
        await page.keyboard.type("/");
        const loading = await waitSkill(page, (x) => x.shown && x.busy && x.busyShown);
        assert(loading.note === "Loading skills\u2026", `loading note was ${JSON.stringify(loading.note)}`);
        await page.keyboard.press("Enter");
        assert((await page.locator("[data-assistant-message]").count()) === beforeSlow, "Enter while loading submitted the message");
        releaseSlow();
        const firstSkill = expectedSkills("claude")[0].name;
        const picked = await waitSkill(page, (x, want) => !x.shown && x.value === want, `/${firstSkill} `);
        assert(picked.focused && (await page.locator("[data-assistant-message]").count()) === beforeSlow, `slow Enter pick failed: ${JSON.stringify(picked)}`);
      } finally {
        releaseSlow();
        await page.unroute(skillsPattern);
      }

      await page.route(skillsPattern, (route) => route.fulfill({ status: 500, contentType: "application/json", body: "{}" }));
      try {
        await openAssistant(page, ids.claude);
        // The skill picked before the reload may have come back as a draft.
        await resetBox(page);
        await page.keyboard.type("/");
        const failed = await waitSkill(page, (x) => x.shown && !x.busy && x.note === "The skills could not be loaded.");
        assert(failed.names.length === 0, `500 error still listed rows: ${JSON.stringify(failed)}`);
      } finally {
        await page.unroute(skillsPattern);
      }
      await page.keyboard.press("Escape");
      await resetBox(page);
      await page.keyboard.type("/");
      await waitSkill(page, (x) => x.shown && !x.busy && x.names.includes("deploy"));
      await page.keyboard.press("Escape");
      return "ranking, marks, dead query, slow busy Enter, 500 recovery";
    });

    await run("keyboard wrap, Tab, Enter, Shift+Enter, Escape, mouse hover and click, send after pick, and teardown reinsert", async () => {
      await openAssistant(page, ids.claude);
      await resetBox(page);
      const before = await page.locator("[data-assistant-message]").count();
      await page.keyboard.type("/dep");
      let s = await waitSkill(page, (x) => x.shown && x.names.length === 4);
      await page.keyboard.press("ArrowDown");
      s = await waitSkill(page, (x) => x.active === 1);
      assert(s.described === s.activeID && s.selected[1] === "true" && s.selected[0] === "false", `ArrowDown state wrong: ${JSON.stringify(s)}`);
      await page.keyboard.press("ArrowUp");
      await page.keyboard.press("ArrowUp");
      s = await waitSkill(page, (x) => x.active === 3);
      assert(s.described === s.activeID && s.selected[3] === "true", `ArrowUp wrap wrong: ${JSON.stringify(s)}`);
      await page.keyboard.press("ArrowDown");
      s = await waitSkill(page, (x) => x.active === 0);

      await page.keyboard.press("Escape");
      s = await waitSkill(page, (x) => !x.shown);
      assert(s.value === "/dep" && s.focused, `Escape altered box or focus: ${JSON.stringify(s)}`);

      await resetBox(page);
      await page.keyboard.type("/dep");
      await waitSkill(page, (x) => x.shown && x.names[0] === "deploy");
      await page.keyboard.press("Shift+Enter");
      s = await waitSkill(page, (x) => !x.shown && x.value === "/dep\n");
      assert((await page.locator("[data-assistant-message]").count()) === before, "Shift+Enter sent the message");

      await resetBox(page);
      await page.keyboard.type("/dep");
      await waitSkill(page, (x) => x.shown && x.names[0] === "deploy");
      await page.keyboard.press("Tab");
      s = await waitSkill(page, (x) => !x.shown && x.value === "/deploy ");
      assert(s.focused && (await page.locator("[data-assistant-message]").count()) === before, `Tab pick wrong: ${JSON.stringify(s)}`);

      await resetBox(page);
      await page.fill(BOX, " existing");
      await page.evaluate((sel) => { const el = document.querySelector(sel); el.focus(); el.setSelectionRange(0, 0); }, BOX);
      await page.keyboard.type("/dep");
      await waitSkill(page, (x) => x.shown && x.names[0] === "deploy");
      await page.keyboard.press("Enter");
      s = await waitSkill(page, (x) => !x.shown && x.value === "/deploy existing");
      assert(s.focused && (await page.locator("[data-assistant-message]").count()) === before, `whitespace dedupe failed: ${JSON.stringify(s)}`);

      await resetBox(page);
      await page.evaluate((sel) => {
        window.__smBlurs = 0;
        const el = document.querySelector(sel);
        el.addEventListener("blur", () => { window.__smBlurs += 1; }, { once: false });
      }, BOX);
      await page.keyboard.type("/dep");
      await waitSkill(page, (x) => x.shown && x.names.length === 4);
      const secondRow = page.locator('[data-skill-list] [role="option"][data-skill-name="predeploy"]');
      await secondRow.hover();
      s = await waitSkill(page, (x) => x.active === 1);
      assert(s.described === s.activeID && s.selected[1] === "true", `hover did not activate row: ${JSON.stringify(s)}`);
      await secondRow.click();
      s = await waitSkill(page, (x) => !x.shown && x.value === "/predeploy ");
      assert(s.focused && (await page.evaluate(() => window.__smBlurs)) === 0, `click blurred box: ${JSON.stringify(s)}`);

      await page.keyboard.type("MAGIC");
      await page.keyboard.press("Enter");
      await page.waitForFunction((prev) => document.querySelectorAll("[data-assistant-message]").length > prev, before, { timeout: 15000 });
      await waitIdle(page);

      await resetBox(page);
      const detached = await page.evaluate((sel) => {
        const el = document.querySelector("dc-skill-mention");
        const at = el.nextSibling;
        const parent = el.parentNode;
        el.remove();
        window.__smParked = { el, at, parent };
        const box = document.querySelector(sel);
        box.focus();
        document.execCommand("insertText", false, "/");
        return { panel: !!document.querySelector("[data-skill-panel]"), value: box.value };
      }, BOX);
      assert(!detached.panel && detached.value === "/", `removed element still acted: ${JSON.stringify(detached)}`);
      await page.evaluate(() => {
        const { el, at, parent } = window.__smParked;
        parent.insertBefore(el, at);
        el.remove();
        parent.insertBefore(el, at);
        delete window.__smParked;
      });
      await resetBox(page);
      await page.keyboard.type("/dep");
      await waitSkill(page, (x) => x.shown && x.names[0] === "deploy");
      await page.keyboard.press("Enter");
      s = await waitSkill(page, (x) => !x.shown && x.value === "/deploy ");
      assert(s.focused && s.value === "/deploy ", `reinserted Enter produced ${JSON.stringify(s)}`);
      return "wrap, pick, hover, click, send, teardown and reinsert";
    });

    const ctx = {
      browser, page, run, bag, ids, HOME, PROJECTS, STATE, TAG, SCRATCH_PROJECT, DENY_PROJECT, LIVE_SKILL, BOX, ANSWERS, XSS_DESC,
      csrf, postForm, newAssistant, openAssistant, waitSkill, resetBox, waitIdle, waitDraft,
    };
    await deliveryChecks(ctx);
    await surfaceChecks(ctx);
    await claudeChecks(ctx);
  } finally {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    for (const id of Object.values(ids)) {
      await deleteAssistant(page, id).catch(() => {});
    }
    await L.deleteProject(page, DENY_PROJECT).catch(() => {});
  }
});
