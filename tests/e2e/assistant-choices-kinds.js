const L = require("./lib");
const { assert } = L;

// Not a runner of its own: assistant-choices.js runs these on its assistant.
// A block that mixes a question of several picks with one of a single pick
// tells them apart before the first click: a box or a circle on every option,
// Pick one or more or Pick one beside the question, a group of checkboxes or a radio
// group for a screen reader, the hint its description. A pick fills the button
// and its mark. The keyboard reaches everything: Space picks and takes back in
// both kinds, the arrows move a single pick, Enter on an option sends nothing
// and Ctrl+Enter there sends the answers.
// Gotchas:
// - both marks of an option stand in the page and the stylesheet shows one, so
//   a check reads which one is drawn, never which one exists,
// - WebKit leaves radios and checkboxes out of the Tab order by default, so
//   the checks focus an option instead of tabbing to it.

const BLOCK = "dc-assistant-choices";

// readKinds reads every question as it is drawn: role, name, description,
// hint and each option's mark with its checked state.
function readKinds(page) {
  return page.locator(BLOCK).last().evaluate((block) => [...block.querySelectorAll("[data-choices-question]")].map((q) => {
    const words = (name) => document.getElementById(q.getAttribute(name))?.textContent.trim() || "";
    const hint = q.querySelector("[data-choices-hint]");
    return {
      role: q.getAttribute("role"),
      name: words("aria-labelledby"),
      description: words("aria-describedby"),
      hint: hint?.checkVisibility() && hint.getBoundingClientRect().width > 0 ? hint.textContent.trim() : "",
      options: [...q.querySelectorAll("[data-choices-option]")].map((label) => {
        const drawn = [...label.querySelectorAll(".ti")].filter((i) => i.getBoundingClientRect().width > 0 && getComputedStyle(i, "::before").content !== "none");
        return `${drawn.map((i) => [...i.classList].find((c) => c.startsWith("ti-"))).join("+")}:${label.control.type}:${label.control.checked}`;
      }),
    };
  }));
}

async function kindChecks({ page, run, mobilePage, helpers }) {
  const { openAssistant, idle, closePanel, ask, waitState, waitStored, countAnswers, blockState, userWords } = helpers;
  const input = (q, o) => page.locator(BLOCK).last().locator("[data-choices-question]").nth(q).locator("input").nth(o);
  const expectMarks = async (target, q, want, what) => {
    const got = (await readKinds(target))[q].options.join(" ");
    assert(got === want, `${what}: ${got}, want ${want}`);
  };
  const id = helpers.assistant();
  let asked = "";

  await run("a mixed block tells its kinds apart before a click, Pick one or more with boxes and Pick one with circles, on the desktop and a phone", async () => {
    await openAssistant(page, id);
    await ask(page);
    asked = await page.locator(BLOCK).last().getAttribute("message-id");
    const want = [
      { role: "group", name: "Which checks should run before the deploy?", description: "Pick one or more", hint: "Pick one or more", options: Array(3).fill("ti-square:checkbox:false") },
      { role: "radiogroup", name: "Deploy right away?", description: "Pick one", hint: "Pick one", options: Array(2).fill("ti-circle:radio:false") },
    ];
    const mp = await mobilePage();
    await openAssistant(mp, id);
    for (const target of [page, mp]) {
      const got = await readKinds(target);
      assert(JSON.stringify(got) === JSON.stringify(want), `the kinds read ${JSON.stringify(got)}`);
    }
    await closePanel(mp);
    return "group and radiogroup, each described by its hint, boxes and circles on both pages";
  });

  await run("the keyboard picks and takes back in both kinds of a mixed block, Enter on an option sends nothing and Ctrl+Enter there sends the picks", async () => {
    await input(0, 0).focus();
    await page.keyboard.press("Space");
    await input(0, 2).focus();
    await page.keyboard.press("Space");
    await expectMarks(page, 0, "ti-square-check:checkbox:true ti-square:checkbox:false ti-square-check:checkbox:true", "Space did not pick two");
    await page.keyboard.press("Space");
    await expectMarks(page, 0, "ti-square-check:checkbox:true ti-square:checkbox:false ti-square:checkbox:false", "Space did not take one of several back");
    await input(1, 0).focus();
    await page.keyboard.press("Space");
    await expectMarks(page, 1, "ti-circle-dot:radio:true ti-circle:radio:false", "Space did not pick one");
    await page.keyboard.press("ArrowRight");
    await expectMarks(page, 1, "ti-circle:radio:false ti-circle-dot:radio:true", "the arrow did not move the pick");
    await page.keyboard.press("Space");
    await expectMarks(page, 1, "ti-circle:radio:false ti-circle:radio:false", "Space did not take the single pick back");
    await waitStored(page, id, asked, [[-1, [0], ""], [-1, ""]]);
    await page.keyboard.press("Space");
    await expectMarks(page, 1, "ti-circle:radio:false ti-circle-dot:radio:true", "Space did not pick the option again");
    const sends = countAnswers(page);
    // A send disables the fields within the key press.
    for (const [q, o] of [[1, 1], [0, 0]]) {
      await input(q, o).focus();
      await page.keyboard.press("Enter");
      assert(await input(q, o).isEnabled(), `Enter on option ${q}/${o} sent the answers`);
    }
    await page.keyboard.press("Control+Enter");
    await waitState(page, "answered");
    assert(sends() === 1, `the answers went out ${sends()} times`);
    await idle(page);
    const over = await blockState(page, asked);
    const hints = await page.locator(`${BLOCK}[message-id="${asked}"] [data-choices-hint]`).count();
    assert(hints === 0 && over.checked.join(" ") === "picks-0=0 pick-1=1", `the answered block reads ${JSON.stringify(over)} with ${hints} hints`);
    const text = await userWords(page, id);
    const want = "Which checks should run before the deploy?\n- [x] Unit tests\n- [ ] Lint\n- [ ] End to end\n\nDeploy right away?\nAnswer: No";
    assert(text === want, `the assistant reads ${JSON.stringify(text)}`);
    return `sent once, by Ctrl+Enter: ${JSON.stringify(text)}`;
  });
}

module.exports = { kindChecks };
