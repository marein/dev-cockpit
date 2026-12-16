const http = require("http");
const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;

// Not a runner of its own: compose-approvals.js calls these checks to cover
// assistant project-tag-delete and project-tag-merge approvals (approve, deny, Don't ask again,
// Settings > Assistants > Approvals switches, local socket bypass guard, live
// board updates, and desktop + 390px mobile touch dialogs).

const APISOCK = process.env.APISOCK || "/apisock/s";
const DIALOG = ".swal2-popup:not(.swal2-toast)";

function asAssistantJSON(id, path, payload) {
  return new Promise((resolve, reject) => {
    const data = JSON.stringify(payload);
    const req = http.request({
      socketPath: APISOCK,
      path,
      method: "POST",
      headers: {
        "X-Dev-Cockpit-Assistant": id,
        "Content-Type": "application/json",
        "Content-Length": Buffer.byteLength(data),
        Accept: "application/json",
      },
    }, (res) => {
      let raw = "";
      res.on("data", (chunk) => { raw += chunk; });
      res.on("end", () => {
        let json = {};
        try { json = JSON.parse(raw); } catch {}
        resolve({ status: res.statusCode, json, raw });
      });
    });
    req.on("error", reject);
    req.end(data);
  });
}

async function waitRowTags(page, name, wantNames, absentNames) {
  const deadline = Date.now() + 8000;
  let got = [];
  while (Date.now() < deadline) {
    got = await page.$$eval(`#project-${name} [data-tag-line] [data-tag-toggle]`, (els) => els.map((e) => {
      const color = [...e.classList].map((c) => c.match(/^dc-tag-(\w+)$/)).find(Boolean);
      return `${e.querySelector(".dc-tag-name").textContent}:${color ? color[1] : ""}`;
    }));
    const hasAll = wantNames.every((w) => got.includes(w));
    const hasNone = !got.some((g) => absentNames.some((m) => g.toLowerCase().startsWith(`${m.toLowerCase()}:`)));
    if (hasAll && hasNone) return got;
    await sleep(200);
  }
  throw new Error(`${name} shows ${JSON.stringify(got)}, want ${JSON.stringify(wantNames)} without ${JSON.stringify(absentNames)}`);
}

async function waitApprovalsCount(page, id, verdict, prev) {
  const notes = page.locator(`[data-assistant-note="approval"][data-assistant-approval-note="${verdict}"]`);
  const deadline = Date.now() + 15000;
  while (Date.now() < deadline) {
    if ((await notes.count()) > prev) {
      const last = notes.nth((await notes.count()) - 1);
      return {
        headline: (await last.locator("[data-assistant-note-headline]").textContent()).trim(),
        text: await last.locator("xpath=..").textContent(),
      };
    }
    await sleep(200);
  }
  throw new Error(`timed out waiting for ${verdict} approval note past ${prev} on ${id}`);
}

async function countVerdict(page, id, verdict, visit) {
  await visit(page, `${BASE}/assistants/${id}`);
  return page.locator(`[data-assistant-note="approval"][data-assistant-approval-note="${verdict}"]`).count();
}

module.exports.tagApprovalChecks = async function tagApprovalChecks({
  engine, browser, page, run, assistantID, asAssistant, dialogRows, visit, saveApprovals,
}) {
  const suffix = String(Date.now()).slice(-6);
  const projA = `zztagap-a-${suffix}`;
  const projB = `zztagap-b-${suffix}`;
  const tDel1 = `td1-${suffix}`;
  const tDel2 = `td2-${suffix}`;
  const tDel3 = `td3-${suffix}`;
  const tSrc1 = `tm1-${suffix}`;
  const tSrc2 = `tm2-${suffix}`;
  const tDst = `tmd-${suffix}`;
  const tSrc3 = `tm3-${suffix}`;
  const allTags = [tDel1, tDel2, tDel3, tSrc1, tSrc2, tDst, tSrc3];
  const deleteSwitch = '[data-assistant-approval="tag-delete"] input[type="checkbox"]';
  const mergeSwitch = '[data-assistant-approval="tag-merge"] input[type="checkbox"]';

  try {
    await run("tag approvals: project-tag-delete asks once for several tags, deny keeps, approve deletes live, and Don't ask again turns the switch off", async () => {
      await visit(page, `${BASE}/projects`);
      await dismissUpdate(page);

      for (const [name, tags] of [[projA, [tDel1, tDel3, tSrc1, tDst]], [projB, [tDel1, tSrc2, tSrc3]]]) {
        const made = await asAssistant(assistantID, "/projects", [["project_name", name], ...tags.map((t) => ["tag", t])]);
        assert(made.status === 200, `create ${name} answered ${made.status}: ${made.raw}`);
      }
      const madeOrphan = await asAssistantJSON(assistantID, "/settings/projects/tags/new", { name: tDel2, color: "teal" });
      assert(madeOrphan.status === 200, `create ${tDel2}: ${madeOrphan.raw}`);

      const listRes = await page.request.get(`${BASE}/settings/projects/tags`, { headers: { Accept: "application/json" } });
      const tagsList = (await listRes.json()).tags || [];
      const infoDel1 = tagsList.find((t) => t.name === tDel1);
      const infoDst = tagsList.find((t) => t.name === tDst);
      assert(infoDel1 && infoDst, "seeded tags missing from project-tag-list");

      // Local socket cannot bypass project-tag-delete or project-tag-merge via POST /settings/projects/tags.
      const bypassDel = await asAssistant(assistantID, "/settings/projects/tags", {
        tag: infoDel1.id,
        [`remove:${infoDel1.id}`]: "1",
      });
      assert(bypassDel.status === 403, `local remove bypass answered ${bypassDel.status}: ${bypassDel.raw}`);

      // Multi-target project-tag-delete waits for one approval.
      const prevDeclined = await countVerdict(page, assistantID, "declined", visit);
      const prevDone = await countVerdict(page, assistantID, "done", visit);
      await visit(page, `${BASE}/projects`);
      await page.waitForSelector(`#project-${projA}`, { state: "visible", timeout: 8000 });

      const pendingDel = await asAssistant(assistantID, "/settings/projects/tags/delete", [["tag", tDel1], ["tag", tDel2]]);
      assert(pendingDel.status === 200 && pendingDel.json.pending === true && pendingDel.json.what === "Delete 2 tags", `multi project-tag-delete: ${pendingDel.raw}`);

      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "visible", timeout: 15000 });
      assert((await page.textContent(`${DIALOG} [data-approval-what]`)).trim() === "Delete 2 tags", "multi project-tag-delete head mismatch");
      assert(await page.locator(`${DIALOG} .swal2-confirm.btn-danger`).count() === 1, "project-tag-delete Approve button is not red");
      const rows = await dialogRows(page);
      assert(rows[0][0] === "warning" && rows[0][1].includes("removed from every project"), `project-tag-delete warning: ${JSON.stringify(rows)}`);
      const itemsText = await page.locator(`${DIALOG} .dc-ask-item`).allTextContents();
      assert(itemsText.length === 2 && itemsText[0].includes(tDel1) && itemsText[0].includes(infoDel1.color) && itemsText[0].includes(projA) && itemsText[0].includes(projB), `project-tag-delete item 0: ${JSON.stringify(itemsText)}`);
      assert(itemsText[1].includes(tDel2) && itemsText[1].includes("teal"), `project-tag-delete item 1: ${JSON.stringify(itemsText)}`);

      // Deny keeps both tags and writes declined note.
      await page.click(`${DIALOG} .swal2-deny`);
      await page.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });
      await visit(page, `${BASE}/assistants/${assistantID}`);
      const decNote = await waitApprovalsCount(page, assistantID, "declined", prevDeclined);
      assert(decNote.headline === "Declined: Delete 2 tags", `declined project-tag-delete headline: ${decNote.headline}`);

      // Ask again, approve with "Don't ask again for this kind", verify live board update and switch off.
      await visit(page, `${BASE}/projects`);
      await page.waitForSelector(`#project-${projA}`, { state: "visible", timeout: 8000 });
      const pendingDel2 = await asAssistant(assistantID, "/settings/projects/tags/delete", [["tag", tDel1], ["tag", tDel2]]);
      assert(pendingDel2.status === 200 && pendingDel2.json.pending === true, `second multi project-tag-delete: ${pendingDel2.raw}`);
      await page.waitForSelector(`${DIALOG} .swal2-checkbox input`, { state: "visible", timeout: 15000 });
      await page.check(`${DIALOG} .swal2-checkbox input`);
      await page.click(`${DIALOG} .swal2-confirm`);
      await page.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });

      await waitRowTags(page, projA, [], [tDel1]);
      await waitRowTags(page, projB, [], [tDel1]);
      await visit(page, `${BASE}/assistants/${assistantID}`);
      const okNote = await waitApprovalsCount(page, assistantID, "done", prevDone);
      assert(okNote.headline === "Approved: Delete 2 tags" && okNote.text.includes(tDel1) && okNote.text.includes(tDel2), `approved project-tag-delete note: ${JSON.stringify(okNote)}`);

      // Switch is now off, so next project-tag-delete runs at once without a dialog.
      await visit(page, `${BASE}/settings/assistant/approvals`);
      assert(!(await page.locator(deleteSwitch).isChecked()), "Tag delete approval stayed on after Don't ask again");
      assert(await page.locator(mergeSwitch).isChecked(), "Tag merge approval was turned off by Tag delete approval");

      const immediate = await asAssistant(assistantID, "/settings/projects/tags/delete", [["tag", tDel3]]);
      assert(immediate.status === 200 && immediate.json.pending !== true && immediate.json.results?.[0]?.deleted?.includes(tDel3), `immediate project-tag-delete: ${immediate.raw}`);

      // Turn Tag delete approval back on.
      await page.locator(deleteSwitch).check();
      await saveApprovals();
      assert(await page.locator(deleteSwitch).isChecked(), "Tag delete approval did not come back on");
    });

    await run("tag approvals: project-tag-merge asks with sources, target and projects, deny keeps, approve merges live, and settings switch controls it", async () => {
      const listRes = await page.request.get(`${BASE}/settings/projects/tags`, { headers: { Accept: "application/json" } });
      const tagsList = (await listRes.json()).tags || [];
      const infoDst = tagsList.find((t) => t.name === tDst);
      assert(infoDst, "target tag missing");

      const prevDeclined = await countVerdict(page, assistantID, "declined", visit);
      const prevDone = await countVerdict(page, assistantID, "done", visit);

      // Multi-source merge waits for approval.
      await visit(page, `${BASE}/projects`);
      await page.waitForSelector(`#project-${projB}`, { state: "visible", timeout: 8000 });
      const pendingMerge = await asAssistantJSON(assistantID, "/settings/projects/tags/merge", { from: [tSrc1, tSrc2], into: tDst });
      assert(pendingMerge.status === 200 && pendingMerge.json.pending === true && pendingMerge.json.what === `Merge 2 tags into ${tDst}`, `project-tag-merge: ${pendingMerge.raw}`);

      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "visible", timeout: 15000 });
      assert((await page.textContent(`${DIALOG} [data-approval-what]`)).trim() === `Merge 2 tags into ${tDst}`, "project-tag-merge head mismatch");
      const rows = await dialogRows(page);
      const intoRow = rows.find(([l]) => l === "Into");
      const projRow = rows.find(([l]) => l === "Projects");
      assert(intoRow && intoRow[1] === `${tDst} (${infoDst.color})`, `project-tag-merge Into row: ${JSON.stringify(rows)}`);
      assert(projRow && projRow[1].includes(projA) && projRow[1].includes(projB), `project-tag-merge Projects row: ${JSON.stringify(rows)}`);
      const srcItems = await page.locator(`${DIALOG} .dc-ask-item`).allTextContents();
      assert(srcItems.length === 2 && srcItems[0].includes(tSrc1) && srcItems[1].includes(tSrc2), `project-tag-merge sources: ${JSON.stringify(srcItems)}`);

      // Deny keeps tags separate.
      await page.click(`${DIALOG} .swal2-deny`);
      await page.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });
      await visit(page, `${BASE}/assistants/${assistantID}`);
      const decNote = await waitApprovalsCount(page, assistantID, "declined", prevDeclined);
      assert(decNote.headline === `Declined: Merge 2 tags into ${tDst}`, `declined merge headline: ${decNote.headline}`);

      // Approve merges both into tDst and updates open board live.
      await visit(page, `${BASE}/projects`);
      await page.waitForSelector(`#project-${projB}`, { state: "visible", timeout: 8000 });
      const pendingMerge2 = await asAssistantJSON(assistantID, "/settings/projects/tags/merge", { from: [tSrc1, tSrc2], into: tDst });
      assert(pendingMerge2.status === 200 && pendingMerge2.json.pending === true, `second project-tag-merge: ${pendingMerge2.raw}`);
      await page.waitForSelector(`${DIALOG} .swal2-confirm`, { state: "visible", timeout: 15000 });
      await page.click(`${DIALOG} .swal2-confirm`);
      await page.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });

      await waitRowTags(page, projA, [`${tDst}:${infoDst.color}`], [tSrc1]);
      await waitRowTags(page, projB, [`${tDst}:${infoDst.color}`], [tSrc2]);
      await visit(page, `${BASE}/assistants/${assistantID}`);
      const okNote = await waitApprovalsCount(page, assistantID, "done", prevDone);
      assert(okNote.headline === `Approved: Merge 2 tags into ${tDst}` && okNote.text.includes(tDst), `approved merge note: ${JSON.stringify(okNote)}`);

      // Turn Tag merge approval off via Settings > Assistants > Approvals, verify immediate merge, then turn back on.
      await visit(page, `${BASE}/settings/assistant/approvals`);
      await page.locator(mergeSwitch).uncheck();
      await saveApprovals();
      assert(!(await page.locator(mergeSwitch).isChecked()), "Tag merge approval did not stay off");

      const immediate = await asAssistantJSON(assistantID, "/settings/projects/tags/merge", { from: [tSrc3], into: tDst });
      assert(immediate.status === 200 && immediate.json.pending !== true && immediate.json.merged?.includes(tDst), `immediate merge: ${immediate.raw}`);

      await page.locator(mergeSwitch).check();
      await saveApprovals();
      assert(await page.locator(mergeSwitch).isChecked(), "Tag merge approval did not come back on");
    });

    await run("tag approvals: mobile 390px touch shows tag delete and merge dialogs and approval switches without overflow", async () => {
      const mTagA = `mta-${suffix}`;
      const mTagB = `mtb-${suffix}`;
      allTags.push(mTagA, mTagB);
      assert((await asAssistantJSON(assistantID, "/settings/projects/tags/new", { name: mTagA, color: "purple" })).status === 200, "create mTagA");
      assert((await asAssistantJSON(assistantID, "/settings/projects/tags/new", { name: mTagB, color: "green" })).status === 200, "create mTagB");

      const ctx = await browser.newContext({
        ignoreHTTPSErrors: true,
        viewport: { width: 390, height: 844 },
        deviceScaleFactor: 2,
        hasTouch: true,
        isMobile: engine === "chromium",
      });
      try {
        const phone = await ctx.newPage();
        await L.login(phone);
        await dismissUpdate(phone);

        // Check Settings > Assistants > Approvals on 390px touch.
        await phone.goto(`${BASE}/settings/assistant/approvals`, { waitUntil: "domcontentloaded" });
        await phone.waitForSelector('[data-assistant-approval="tag-merge"]', { state: "visible", timeout: 8000 });
        const settingsFit = await phone.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1);
        assert(settingsFit, "approvals settings overflows 390px mobile viewport");

        // Check multi-tag delete dialog on 390px touch.
        const delAsk = await asAssistant(assistantID, "/settings/projects/tags/delete", [["tag", mTagA], ["tag", mTagB]]);
        assert(delAsk.status === 200 && delAsk.json.pending === true, `mobile project-tag-delete: ${delAsk.raw}`);
        await phone.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "visible", timeout: 15000 });
        const delBox = await phone.locator(DIALOG).boundingBox();
        const delApprove = await phone.locator(`${DIALOG} .swal2-confirm`).boundingBox();
        assert(delBox && delBox.x >= 0 && delBox.x + delBox.width <= 391 && delApprove && delApprove.height >= 32, `mobile delete dialog box: ${JSON.stringify({ delBox, delApprove })}`);
        await phone.tap(`${DIALOG} .swal2-deny`);
        await phone.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });

        // Check project-tag-merge dialog on 390px touch.
        const mergeAsk = await asAssistantJSON(assistantID, "/settings/projects/tags/merge", { from: [mTagA], into: mTagB });
        assert(mergeAsk.status === 200 && mergeAsk.json.pending === true, `mobile project-tag-merge: ${mergeAsk.raw}`);
        await phone.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "visible", timeout: 15000 });
        const mergeBox = await phone.locator(DIALOG).boundingBox();
        const mergeApprove = await phone.locator(`${DIALOG} .swal2-confirm`).boundingBox();
        assert(mergeBox && mergeBox.x >= 0 && mergeBox.x + mergeBox.width <= 391 && mergeApprove && mergeApprove.height >= 32, `mobile merge dialog box: ${JSON.stringify({ mergeBox, mergeApprove })}`);
        await phone.tap(`${DIALOG} .swal2-deny`);
        await phone.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });
      } finally {
        await ctx.close();
      }
    });
  } finally {
    await visit(page, `${BASE}/settings/assistant/approvals`).catch(() => {});
    if (await page.locator(deleteSwitch).count().catch(() => 0)) {
      if (!(await page.locator(deleteSwitch).isChecked())) await page.locator(deleteSwitch).check();
      if (!(await page.locator(mergeSwitch).isChecked())) await page.locator(mergeSwitch).check();
      await saveApprovals().catch(() => {});
    }
    await L.deleteProject(page, projA).catch(() => {});
    await L.deleteProject(page, projB).catch(() => {});
    await L.removeTags(page, (name) => allTags.includes(name));
  }
};
