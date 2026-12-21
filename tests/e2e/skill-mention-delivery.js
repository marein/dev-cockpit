const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE } = L;

// Helper for skill-mention.js: slash turn delivery (Antigravity, Codex and
// pending cockpit notes), mutual exclusion with @ and templates, Ctrl+T
// guard, / with @ drafts and live updates from Settings > Claude > Skills.

const DIALOG = ".swal2-popup:not(.swal2-toast)";

function listArgvFiles(dir) {
  return fs.existsSync(dir) ? fs.readdirSync(dir).filter((f) => f.endsWith(".json")).sort() : [];
}

function newestArgv(dir, before) {
  const after = listArgvFiles(dir);
  const fresh = after.filter((name) => !before.includes(name));
  assert(fresh.length > 0, `no new argv file in ${dir} (had ${before.length}, now ${after.length})`);
  return JSON.parse(fs.readFileSync(path.join(dir, fresh[fresh.length - 1]), "utf8"));
}

async function waitTurnAndReadArgv(page, dir, before, sendFn, { ANSWERS, waitIdle }) {
  const prevAnswers = await page.locator(ANSWERS).count();
  await sendFn();
  await page.waitForFunction(([sel, prev]) => document.querySelectorAll(sel).length > prev, [ANSWERS, prevAnswers], { timeout: 20000 });
  await waitIdle(page);
  return newestArgv(dir, before);
}

module.exports = async function deliveryChecks(ctx) {
  const {
    page, run, ids, HOME, PROJECTS, TAG, SCRATCH_PROJECT, DENY_PROJECT, LIVE_SKILL, BOX, ANSWERS,
    csrf, openAssistant, waitSkill, resetBox, waitIdle, waitDraft,
  } = ctx;

  const agyArgvDir = path.join(HOME, ".gemini", "fake-argv");
  const codexArgvDir = path.join(HOME, ".codex", "argv");

  await run("Antigravity turn delivery omits --disable-slash-commands for known skills and keeps it for /clear and unknown", async () => {
    await openAssistant(page, ids.antigravity);
    await waitIdle(page);
    await resetBox(page);

    let before = listArgvFiles(agyArgvDir);
    await page.keyboard.type("/agy-sh");
    await waitSkill(page, (x) => x.shown && x.names[0] === "agy-ship");
    await page.keyboard.press("Enter");
    await waitSkill(page, (x) => !x.shown && x.value === "/agy-ship ");
    const knownArgv = await waitTurnAndReadArgv(page, agyArgvDir, before, async () => {
      await page.keyboard.type("check args");
      await page.keyboard.press("Enter");
    }, { ANSWERS, waitIdle });
    assert(!knownArgv.includes("--disable-slash-commands"), `known skill kept --disable-slash-commands: ${JSON.stringify(knownArgv)}`);
    assert(knownArgv[knownArgv.length - 1] === "--print=/agy-ship check args", `known skill argv ended ${JSON.stringify(knownArgv.slice(-2))}`);

    for (const raw of ["/clear", "/nosuchskill"]) {
      await resetBox(page);
      before = listArgvFiles(agyArgvDir);
      const argv = await waitTurnAndReadArgv(page, agyArgvDir, before, async () => {
        await page.fill(BOX, raw);
        await page.focus(BOX);
        await page.keyboard.press("Enter");
      }, { ANSWERS, waitIdle });
      assert(argv.includes("--disable-slash-commands"), `${raw} omitted --disable-slash-commands: ${JSON.stringify(argv)}`);
      assert(argv[argv.length - 1] === `--print=${raw}`, `${raw} argv ended ${JSON.stringify(argv.slice(-2))}`);
    }
    return "agy known, /clear, and unknown argv verified";
  });

  await run("Codex turn delivery translates known skills to $name and keeps /etc/hosts verbatim", async () => {
    await openAssistant(page, ids.codex);
    await waitIdle(page);
    await resetBox(page);

    let before = listArgvFiles(codexArgvDir);
    await page.keyboard.type("/codex-r");
    await waitSkill(page, (x) => x.shown && x.names[0] === "codex-review");
    await page.keyboard.press("Enter");
    await waitSkill(page, (x) => !x.shown && x.value === "/codex-review ");
    const knownArgv = await waitTurnAndReadArgv(page, codexArgvDir, before, async () => {
      await page.keyboard.type("review it");
      await page.keyboard.press("Enter");
    }, { ANSWERS, waitIdle });
    assert(knownArgv[knownArgv.length - 1] === "$codex-review review it", `codex skill argv ended ${JSON.stringify(knownArgv.slice(-2))}`);

    await resetBox(page);
    before = listArgvFiles(codexArgvDir);
    const pathArgv = await waitTurnAndReadArgv(page, codexArgvDir, before, async () => {
      await page.fill(BOX, "/etc/hosts");
      await page.focus(BOX);
      await page.keyboard.press("Enter");
    }, { ANSWERS, waitIdle });
    assert(pathArgv[pathArgv.length - 1] === "/etc/hosts", `codex path argv ended ${JSON.stringify(pathArgv.slice(-2))}`);
    return "$codex-review translated and /etc/hosts kept verbatim";
  });

  await run("pending cockpit note appends after a leading slash skill and keeps slash expansion enabled", async () => {
    await L.createProject(page, DENY_PROJECT);
    try {
      await openAssistant(page, ids.antigravity);
      await waitIdle(page);
      const prevNotes = await page.locator('[data-assistant-note="approval"]').count();
      const prevAnswers = await page.locator(ANSWERS).count();
      await page.fill(BOX, `COCKPIT: project-delete ${DENY_PROJECT}`);
      await page.focus(BOX);
      await page.keyboard.press("Enter");
      await page.waitForFunction(([sel, prev]) => document.querySelectorAll(sel).length > prev, [ANSWERS, prevAnswers], { timeout: 20000 });
      await waitIdle(page);

      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { timeout: 20000 });
      await page.click(`${DIALOG} .swal2-deny`);
      await page.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });
      await page.waitForFunction((prev) => document.querySelectorAll('[data-assistant-note="approval"]').length > prev, prevNotes, { timeout: 15000 });

      await resetBox(page);
      const before = listArgvFiles(agyArgvDir);
      await page.keyboard.type("/agy-sh");
      await waitSkill(page, (x) => x.shown && x.names[0] === "agy-ship");
      await page.keyboard.press("Enter");
      await waitSkill(page, (x) => !x.shown && x.value === "/agy-ship ");
      const argv = await waitTurnAndReadArgv(page, agyArgvDir, before, async () => {
        await page.keyboard.type("after note");
        await page.keyboard.press("Enter");
      }, { ANSWERS, waitIdle });
      assert(!argv.includes("--disable-slash-commands"), `slash after note kept --disable-slash-commands: ${JSON.stringify(argv)}`);
      const printArg = argv[argv.length - 1];
      const prefix = "--print=/agy-ship after note";
      const noteMarker = "Since your last answer the cockpit wrote";
      assert(printArg.startsWith(prefix), `print arg did not start with slash skill: ${JSON.stringify(printArg)}`);
      assert(printArg.indexOf(noteMarker) > prefix.length, `cockpit note was not appended after slash skill: ${JSON.stringify(printArg)}`);
      return "leading slash kept at byte 0 with note appended";
    } finally {
      await L.deleteProject(page, DENY_PROJECT).catch(() => {});
    }
  });

  await run("mutual exclusion with @ and template picker, Ctrl+T guard, and / plus @ combination", async () => {
    await openAssistant(page, ids.claude);
    await waitIdle(page);
    await resetBox(page);

    const panels = () => page.evaluate(() => {
      const shown = (sel) => {
        const el = document.querySelector(sel);
        return !!el && !el.hidden && getComputedStyle(el).display !== "none" && el.getBoundingClientRect().height > 0;
      };
      return {
        skill: shown("[data-skill-panel]"),
        mention: shown("[data-mention-panel]"),
        template: shown("[data-template-panel]"),
        newMenu: shown(".dc-ctx-head .dropdown-menu.show"),
      };
    });

    await page.keyboard.type("/");
    await waitSkill(page, (x) => x.shown && x.names.length > 0);
    await page.keyboard.press("Control+t");
    let p = await panels();
    assert(p.skill && !p.newMenu, `Ctrl+T acted while / was open: ${JSON.stringify(p)}`);

    await page.click("[data-template-open]");
    await page.waitForFunction(() => {
      const t = document.querySelector("[data-template-panel]");
      const s = document.querySelector("[data-skill-panel]");
      return t && !t.hidden && (!s || s.hidden);
    }, null, { timeout: 5000 });
    p = await panels();
    assert(p.template && !p.skill, `opening template picker did not close /: ${JSON.stringify(p)}`);

    await resetBox(page);
    await page.click("[data-template-open]");
    await page.waitForFunction(() => !document.querySelector("[data-template-panel]")?.hidden, null, { timeout: 5000 });
    await page.focus(BOX);
    await page.keyboard.type("/");
    await waitSkill(page, (x) => x.shown);
    p = await panels();
    assert(p.skill && !p.template, `opening / did not close template picker: ${JSON.stringify(p)}`);

    const switchedToMention = await page.evaluate(() => {
      const shown = (sel) => {
        const el = document.querySelector(sel);
        return !!el && !el.hidden && getComputedStyle(el).display !== "none" && el.getBoundingClientRect().height > 0;
      };
      const box = document.querySelector("dc-assistant [data-assistant-input]");
      box.value = "/ @";
      box.setSelectionRange(3, 3);
      document.querySelector("dc-file-mention").open(2);
      return { mention: shown("[data-mention-panel]"), skill: shown("[data-skill-panel]") };
    });
    assert(switchedToMention.mention && !switchedToMention.skill, `opening @ did not close /: ${JSON.stringify(switchedToMention)}`);

    const switchedToSkill = await page.evaluate(() => {
      const shown = (sel) => {
        const el = document.querySelector(sel);
        return !!el && !el.hidden && getComputedStyle(el).display !== "none" && el.getBoundingClientRect().height > 0;
      };
      const box = document.querySelector("dc-assistant [data-assistant-input]");
      box.value = "/";
      box.setSelectionRange(1, 1);
      document.querySelector("dc-skill-mention").open();
      return { mention: shown("[data-mention-panel]"), skill: shown("[data-skill-panel]") };
    });
    assert(switchedToSkill.skill && !switchedToSkill.mention, `opening / did not close @: ${JSON.stringify(switchedToSkill)}`);

    await resetBox(page);
    await page.keyboard.type("/dep");
    await waitSkill(page, (x) => x.shown && x.names[0] === "deploy");
    await page.keyboard.press("Enter");
    await waitSkill(page, (x) => !x.shown && x.value === "/deploy ");

    await page.keyboard.type(`@${SCRATCH_PROJECT}`);
    await page.waitForFunction((proj) => {
      const panel = document.querySelector("[data-mention-panel]");
      return panel && !panel.hidden && !!panel.querySelector(`[data-project-name="${proj}"]`);
    }, SCRATCH_PROJECT, { timeout: 8000 });
    await page.keyboard.press("Enter");
    await page.waitForFunction(() => {
      const list = document.querySelector("[data-mention-list]");
      return list && list.getAttribute("aria-busy") !== "true" && [...list.querySelectorAll('[role="option"]')].some((r) => r.title === "sample.txt");
    }, null, { timeout: 8000 });
    await page.keyboard.type("sample");
    await page.waitForFunction(() => {
      const list = document.querySelector("[data-mention-list]");
      const first = list?.querySelector('[role="option"]');
      return list && list.getAttribute("aria-busy") !== "true" && first?.title === "sample.txt";
    }, null, { timeout: 8000 });
    await page.keyboard.press("Enter");

    const want = `/deploy ${path.join(PROJECTS, SCRATCH_PROJECT, "sample.txt")} `;
    const combined = await waitSkill(page, (x, expected) => !x.shown && x.value === expected, want);
    assert(combined.focused, `combined pick lost focus: ${JSON.stringify(combined)}`);
    await waitDraft(page, ids.claude, want);
    return "mutual exclusion, Ctrl+T guard, and /deploy + @file draft";
  });

  await run("live freshness shows a Claude skill created in Settings without reloading the open assistant", async () => {
    await openAssistant(page, ids.claude);
    await resetBox(page);
    await page.keyboard.type("/");
    const before = await waitSkill(page, (x) => x.shown && !x.busy && x.names.includes("deploy"));
    assert(!before.names.includes(LIVE_SKILL), `${LIVE_SKILL} existed before creation`);
    await page.keyboard.press("Escape");

    const token = await csrf(page);
    const created = await page.request.post(`${BASE}/settings/coders/claude/skills`, {
      form: {
        csrf_token: token,
        skill_id: LIVE_SKILL,
        skill_description: `Created live ${TAG}`,
        skill_instructions: "Live freshness check.",
      },
    });
    assert(created.status() < 400, `creating live Claude skill answered ${created.status()}`);
    try {
      await resetBox(page);
      await page.keyboard.type(`/${LIVE_SKILL.slice(0, 6)}`);
      const fresh = await waitSkill(page, (x, name) => x.shown && !x.busy && x.names.includes(name), LIVE_SKILL);
      assert(fresh.names[0] === LIVE_SKILL, `live skill did not rank first: ${JSON.stringify(fresh.names)}`);
      await page.keyboard.press("Escape");
    } finally {
      await page.request.post(`${BASE}/settings/coders/claude/skills/${encodeURIComponent(LIVE_SKILL)}/delete`, {
        form: { csrf_token: token },
      });
    }

    await resetBox(page);
    await page.keyboard.type(`/${LIVE_SKILL.slice(0, 6)}`);
    const gone = await waitSkill(page, (x, name) => x.shown && !x.busy && !x.names.includes(name), LIVE_SKILL);
    assert(gone.names.length === 0, `deleted live skill stayed listed: ${JSON.stringify(gone.names)}`);
    await page.keyboard.press("Escape");
    return `${LIVE_SKILL} appeared and disappeared live`;
  });
};
