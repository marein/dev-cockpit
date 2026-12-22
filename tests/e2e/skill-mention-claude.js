const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert } = L;

// Helper for skill-mention.js: the list of a claude assistant, which comes from
// the claude CLI (internal/coder/claude skills.go and skillsask.go). The fake
// claude reads the entries of plugins and synced skills from
// fake-commands.json and how it fails from fake-commands-mode.

const PLUGIN = "superpowers:brainstorming";
const SYNCED = "synced-pdf";
const FRESH_MS = 5000;

module.exports = async function claudeChecks(ctx) {
  const { page, run, ids, HOME, STATE, TAG, BOX, newAssistant, openAssistant, waitSkill, resetBox, waitIdle } = ctx;
  const config = path.join(HOME, ".claude");
  const commandsFile = path.join(config, "fake-commands.json");
  const modeFile = path.join(config, "fake-commands-mode");
  const asksFile = path.join(config, "fake-commands-asks");
  const asks = () => (fs.existsSync(asksFile) ? fs.readFileSync(asksFile, "utf8").split("\n").filter(Boolean).length : 0);

  const synced = { name: SYNCED, description: "Read a pdf (claude.ai sync)", source: "synced", descriptionEnding: " (claude.ai sync)", aliases: [`anthropic-skills:${SYNCED}`] };
  const plugin = { name: PLUGIN, description: "(superpowers) Think before building", aliases: ["brainstorming"] };
  const prompt = { name: "server:say-hi (MCP)", description: "Prompt of a server" };

  try {
    await run("a claude assistant lists own, synced, plugin and workspace skills, no built-ins, and follows a plugin change", async () => {
      fs.writeFileSync(commandsFile, JSON.stringify([synced, plugin, prompt]));
      ids.claudeCLI = await newAssistant(page, "claude", `sm-cli-${TAG}`);
      const workspace = path.join(STATE, "assistant", "instances", ids.claudeCLI, "workspace");
      const own = path.join(workspace, ".claude", "skills", "ws-skill");
      fs.mkdirSync(own, { recursive: true });
      fs.writeFileSync(path.join(own, "SKILL.md"), "---\nname: ws-skill\ndescription: From the workspace\n---\nbody\n");

      await openAssistant(page, ids.claudeCLI);
      await resetBox(page);
      await page.keyboard.type("/");
      const all = await waitSkill(page, (x, name) => x.shown && !x.busy && x.names.includes(name), PLUGIN);
      const desc = (name) => all.descs[all.names.indexOf(name)]?.text;
      assert(desc("deploy") === "Ship the build" && desc(SYNCED) === "Read a pdf" && desc(PLUGIN) === "Think before building" && desc("ws-skill") === "From the workspace",
        `descriptions were ${JSON.stringify(all.descs)} for ${JSON.stringify(all.names)}`);
      for (const name of ["clear", "compact", "code-review", "claude-hidden"]) assert(!all.names.includes(name), `${name} was listed`);
      assert(!all.names.some((name) => name.includes("say-hi")), `an MCP prompt was listed: ${JSON.stringify(all.names)}`);

      await resetBox(page);
      await new Promise((resolve) => setTimeout(resolve, FRESH_MS));
      const before = asks();
      for (let i = 0; i < 3; i += 1) {
        await page.keyboard.type("/brainstorming");
        const hit = await waitSkill(page, (x) => x.shown && !x.busy && x.count === "1 skill");
        assert(hit.names[0] === PLUGIN, `brainstorming found ${JSON.stringify(hit.names)}`);
        if (i < 2) await resetBox(page);
      }
      const started = asks() - before;
      assert(started === 1, `three lists in a row asked claude ${started} times`);

      await page.keyboard.press("Enter");
      await waitSkill(page, (x, want) => !x.shown && x.value === want, `/${PLUGIN} `);
      await page.keyboard.type("hello");
      await page.keyboard.press("Enter");
      await waitIdle(page);
      await page.waitForFunction((want) => document.querySelector('[data-assistant-message][data-role="user"]')?.textContent.includes(want), `/${PLUGIN} hello`);

      fs.writeFileSync(commandsFile, JSON.stringify([synced]));
      await new Promise((resolve) => setTimeout(resolve, FRESH_MS));
      await resetBox(page);
      await page.keyboard.type("/");
      const gone = await waitSkill(page, (x, name) => x.shown && !x.busy && !x.names.includes(name), PLUGIN);
      assert(gone.names.includes(SYNCED) && gone.names.includes("deploy"), `more than the plugin went: ${JSON.stringify(gone.names)}`);
      await page.keyboard.press("Escape");
      return `${all.names.length} skills, one ask for three lists, plugin gone after ${FRESH_MS / 1000}s`;
    });

    await run("a claude that is too old, answers garbage or hangs leaves the skills folder, and typing goes on", async () => {
      const took = [];
      for (const mode of ["old", "garbage", "hang"]) {
        fs.writeFileSync(modeFile, mode);
        ids[mode] = await newAssistant(page, "claude", `sm-${mode}-${TAG}`);
        await openAssistant(page, ids[mode]);
        await resetBox(page);
        const begun = Date.now();
        await page.keyboard.type("/dep");
        assert((await page.inputValue(BOX)) === "/dep", `${mode}: the box did not take the keys`);
        const typed = Date.now() - begun;
        const s = await waitSkill(page, (x) => x.shown && !x.busy && x.names.length > 0);
        assert(typed < 1500, `${mode}: typing took ${typed}ms`);
        assert(s.names[0] === "deploy", `${mode}: listed ${JSON.stringify(s.names)}`);
        await resetBox(page);
        await page.keyboard.type("/");
        const all = await waitSkill(page, (x) => x.shown && !x.busy && x.names.includes("deploy"));
        for (const name of ["clear", SYNCED]) assert(!all.names.includes(name), `${mode}: ${name} was listed`);
        await page.keyboard.press("Escape");
        took.push(`${mode} ${Date.now() - begun}ms`);
      }
      return took.join(", ");
    });
  } finally {
    for (const file of [commandsFile, modeFile, asksFile]) fs.rmSync(file, { force: true });
  }
};
