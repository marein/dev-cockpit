const L = require("./lib");
const { assert, sleep, BASE } = L;

// Not a runner of its own: projects-tags.js calls these checks to cover the
// assistant tag routes (project-new --tag, project-tag-set, project-tag-list,
// project-tag-new, project-tag-edit) end to end against a live server and open board.

async function waitRowTags(page, name, wantNames, absentNames) {
  const deadline = Date.now() + 8000;
  let got = [];
  while (Date.now() < deadline) {
    got = await page.$$eval(`#project-${name} [data-tag-line] [data-tag-toggle]`, (els) => els.map((e) => {
      const color = [...e.classList].map((c) => c.match(/^dc-tag-(\w+)$/)).find(Boolean);
      return `${e.querySelector(".dc-tag-name").textContent}:${color ? color[1] : ""}:${e.dataset.tag}`;
    }));
    const hasAll = wantNames.every((w) => got.some((g) => g.startsWith(w)));
    const hasNone = !got.some((g) => absentNames.some((m) => g.toLowerCase().startsWith(`${m.toLowerCase()}:`)));
    if (hasAll && hasNone) return got;
    await sleep(200);
  }
  throw new Error(`${name} shows ${JSON.stringify(got)}, want ${JSON.stringify(wantNames)} without ${JSON.stringify(absentNames)}`);
}

module.exports.cliTagChecks = async function cliTagChecks({ page, run, source, tag }) {
  const worktree = `${source}-wt1`;
  const freshProj = `zzclitg-${tag.slice(-6)}`;
  const ghostProj = `zzcligh-${tag.slice(-6)}`;
  const tagA = `ca-${tag}`;
  const tagARecased = `Ca-${tag}`;
  const tagB = `cb-${tag}`;
  const tagC = `cc-${tag}`;
  const tagD = `cd-${tag}`;

  const postJSON = async (path, body) => {
    const token = await page.evaluate(() => document.querySelector('meta[name="csrf-token"]').content);
    const res = await page.request.post(`${BASE}${path}`, {
      data: JSON.stringify(body),
      headers: { Accept: "application/json", "Content-Type": "application/json", "X-CSRF-Token": token },
    });
    return { status: res.status(), data: await res.json().catch(() => ({})) };
  };

  await run("tags: assistant tag routes create, list, edit, guard merges, refuse worktrees and update the open board live", async () => {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    await page.waitForSelector(`#project-${source}`, { state: "visible", timeout: 8000 });
    try {
      // project-tag-new without color and with color, plus duplicate and invalid refusals.
      const madeA = await postJSON("/settings/projects/tags/new", { name: tagA });
      assert(madeA.status === 200 && madeA.data.tag?.name === tagA && madeA.data.tag?.color, `project-tag-new A: ${JSON.stringify(madeA)}`);
      const idA = madeA.data.tag.id;
      const colorA = madeA.data.tag.color;

      const madeB = await postJSON("/settings/projects/tags/new", { name: tagB, color: "teal" });
      assert(madeB.status === 200 && madeB.data.tag?.color === "teal", `project-tag-new B: ${JSON.stringify(madeB)}`);

      const dup = await postJSON("/settings/projects/tags/new", { name: tagA.toUpperCase() });
      assert(dup.status === 409, `duplicate project-tag-new answered ${dup.status}`);
      const badColor = await postJSON("/settings/projects/tags/new", { name: tagC, color: "neon" });
      assert(badColor.status === 400, `bad color answered ${badColor.status}`);

      // project-new --tag: invalid tag refuses before creating any project directory.
      const token = await page.evaluate(() => document.querySelector('meta[name="csrf-token"]').content);
      const badCreate = await page.request.post(`${BASE}/projects`, {
        data: new URLSearchParams([["csrf_token", token], ["project_name", ghostProj], ["tag", "bad name"]]).toString(),
        headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded" },
      });
      assert(badCreate.status() === 400, `invalid tag project-new answered ${badCreate.status()}`);
      await sleep(300);
      assert((await page.locator(`#project-${ghostProj}`).count()) === 0, "invalid tag project-new created a project");

      // project-new --tag: valid create reuses tagA case insensitively and creates tagC, updating the open board live.
      const okCreate = await page.request.post(`${BASE}/projects`, {
        data: new URLSearchParams([["csrf_token", token], ["project_name", freshProj], ["tag", tagA.toUpperCase()], ["tag", tagC]]).toString(),
        headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded" },
      });
      assert(okCreate.status() === 200, `valid tag project-new answered ${okCreate.status()} ${await okCreate.text()}`);
      const createdBody = await okCreate.json();
      assert(createdBody.tags?.length === 2, `project-new tags: ${JSON.stringify(createdBody)}`);
      await page.waitForSelector(`#project-${freshProj}`, { state: "visible", timeout: 8000 });
      await waitRowTags(page, freshProj, [`${tagA}:${colorA}:${idA}`, `${tagC}:`], []);

      // project-tag-set: patch add/remove, worktree refusal, replace and clear live on the open board.
      const wtRefused = await postJSON(`/projects/${worktree}/tags/set`, { tags: [tagA] });
      assert(wtRefused.status === 400 && /worktree/i.test(wtRefused.data.error || ""), `worktree tag-set: ${JSON.stringify(wtRefused)}`);

      const patched = await postJSON(`/projects/${freshProj}/tags/set`, { add: [tagD], remove: [tagC.toUpperCase()] });
      assert(patched.status === 200, `patch tag-set: ${JSON.stringify(patched)}`);
      await waitRowTags(page, freshProj, [`${tagA}:${colorA}:${idA}`, `${tagD}:`], [tagC]);

      // project-tag-edit: case only rename + recolor updates board live, rename onto another tag refused pointing to project-tag-merge.
      const edited = await postJSON("/settings/projects/tags/edit", { tag: tagA.toUpperCase(), name: tagARecased, color: "pink" });
      assert(edited.status === 200 && edited.data.changed === true && edited.data.tag?.id === idA, `project-tag-edit: ${JSON.stringify(edited)}`);
      await waitRowTags(page, freshProj, [`${tagARecased}:pink:${idA}`], []);

      const mergeRefused = await postJSON("/settings/projects/tags/edit", { tag: tagB, name: tagA });
      assert(mergeRefused.status === 409 && /project-tag-merge/.test(mergeRefused.data.error || ""), `merge guard: ${JSON.stringify(mergeRefused)}`);

      // project-tag-list JSON returns canonical sorted tags with projects, while plain GET still serves HTML.
      const listRes = await page.request.get(`${BASE}/settings/projects/tags`, { headers: { Accept: "application/json" } });
      assert(listRes.status() === 200, `project-tag-list JSON answered ${listRes.status()}`);
      const listData = await listRes.json();
      const entryA = (listData.tags || []).find((t) => t.id === idA);
      const entryB = (listData.tags || []).find((t) => t.name === tagB);
      assert(entryA && entryA.name === tagARecased && entryA.color === "pink" && entryA.projects.includes(freshProj), `project-tag-list entryA: ${JSON.stringify(entryA)}`);
      assert(entryB && entryB.color === "teal" && entryB.projects.length === 0, `project-tag-list entryB: ${JSON.stringify(entryB)}`);
      const htmlRes = await page.request.get(`${BASE}/settings/projects/tags`);
      assert((await htmlRes.text()).includes("dc-tags-settings"), "plain GET /settings/projects/tags did not serve HTML");

      // Clear tags live.
      const cleared = await postJSON(`/projects/${freshProj}/tags/set`, { clear: true });
      assert(cleared.status === 200 && cleared.data.tags?.length === 0, `clear tag-set: ${JSON.stringify(cleared)}`);
      await waitRowTags(page, freshProj, [], [tagARecased, tagD]);

      // Tag merge and tag delete routes update the open board live.
      assert((await postJSON(`/projects/${freshProj}/tags/set`, { tags: [tagB, tagD] })).status === 200, "re-tag freshProj for merge");
      await waitRowTags(page, freshProj, [`${tagB}:teal:`, `${tagD}:`], []);
      const merged = await postJSON("/settings/projects/tags/merge", { from: [tagD], into: tagB });
      assert(merged.status === 200 && merged.data.into?.name === tagB, `project-tag-merge: ${JSON.stringify(merged)}`);
      await waitRowTags(page, freshProj, [`${tagB}:teal:`], [tagD]);

      const delToken = await page.evaluate(() => document.querySelector('meta[name="csrf-token"]').content);
      const deleted = await page.request.post(`${BASE}/settings/projects/tags/delete`, {
        data: new URLSearchParams([["csrf_token", delToken], ["tag", tagB]]).toString(),
        headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded" },
      });
      assert(deleted.status() === 200, `project-tag-delete answered ${deleted.status()}`);
      await waitRowTags(page, freshProj, [], [tagB]);
    } finally {
      await L.deleteProject(page, freshProj).catch(() => {});
      await L.deleteProject(page, ghostProj).catch(() => {});
      const made = [tagA, tagARecased, tagB, tagC, tagD];
      await L.removeTags(page, (name) => made.includes(name));
    }
  });
};
