import { forgetPlace } from "@dc/assistant-place";
import { confirm, fire } from "@dc/dialog";
import { ensureOk, postForm } from "@dc/http";
import { invalid, promptView } from "@dc/prompt-view";
import { errorText, notifyError, notifySuccess } from "@dc/toast";

export function shareItem(id) {
  return { label: "Share", icon: "ti-share", href: `/settings/sharing?assistant=${encodeURIComponent(id)}` };
}

// slackItems are what an assistant's menu offers of Slack, read off its row
// (assistant_slack_attrs.gohtml): the thread it answers in and its untie, or
// its tie while the bot can, the reason where it cannot, nothing without
// Slack.
export function slackItems(row) {
  const data = row?.dataset || {};
  const name = data.assistantName || "";
  if (data.assistantSlackThread) {
    return [
      { label: "Open Slack thread", icon: "ti-brand-slack", href: data.assistantSlackThread, target: "_blank" },
      { label: "Untie from Slack", icon: "ti-unlink", action: () => void untieFromSlack(data.assistantUrl, name) },
    ];
  }
  if (data.assistantSlackTie === undefined) return [];
  if (data.assistantSlackTie) return [{ label: data.assistantSlackTie, icon: "ti-brand-slack", disabled: true }];
  return [{ label: "Tie to Slack", icon: "ti-brand-slack", action: () => void tieToSlack(data.assistantUrl, name) }];
}

const TIE_FAILED = "The assistant could not be tied to Slack.";

// tieToSlack ties an assistant to the Slack thread of a pasted link, or to a
// new thread in the owner's direct message with the bot. A thread that goes
// to another assistant moves after a question naming that one.
export async function tieToSlack(url, name) {
  const view = promptView({
    title: name ? `Tie "${name}" to Slack` : "Tie this assistant to Slack",
    text: "Paste the link of a Slack message or thread. Left empty, the bot starts a new thread in your direct message with it.",
    icon: "brand-slack",
    placeholder: "Link of a Slack message",
    confirmText: "Tie",
  });
  const result = await fire({
    ...view,
    inputAttributes: { ...view.inputAttributes, maxlength: "2000", autocomplete: "off", autocapitalize: "off", spellcheck: "false", inputmode: "url", enterkeyhint: "done" },
    showLoaderOnConfirm: true,
    allowOutsideClick: () => !window.Swal.isLoading(),
    preConfirm: async (value) => {
      const link = (value || "").trim();
      try {
        const response = await postForm(url, { form: "slack-tie", link });
        if (response.ok) return {};
        const taken = response.status === 409 ? await response.clone().json().catch(() => ({})) : {};
        if (taken.leaves) return { ...taken, link };
        window.Swal.showValidationMessage(invalid(await errorText(response, TIE_FAILED)));
      } catch {
        window.Swal.showValidationMessage(invalid("The cockpit could not be reached."));
      }
      return false;
    },
  });
  const taken = result.isConfirmed ? result.value : null;
  if (!taken?.leaves) return;
  const ok = await confirm({
    title: name ? `Move this thread to "${name}"?` : "Move this thread to this assistant?",
    warning: `It is tied to "${taken.name}" now. That assistant gets untied.`,
    confirmText: "Move",
  });
  if (!ok) return;
  try {
    await ensureOk(await postForm(url, { form: "slack-tie", link: taken.link, leaves: taken.leaves }), TIE_FAILED);
  } catch (err) {
    notifyError(err?.message || TIE_FAILED);
  }
}

export async function untieFromSlack(url, name) {
  const ok = await confirm({
    title: name ? `Untie "${name}" from Slack?` : "Untie this assistant from Slack?",
    warning: "The thread gets a last note. A new message to the bot there starts a new assistant.",
    confirmText: "Untie",
  });
  if (!ok) return;
  try {
    await ensureOk(await postForm(url, { form: "slack-untie" }), "The assistant could not be untied from Slack.");
  } catch (err) {
    notifyError(err?.message || "The assistant could not be untied from Slack.");
  }
}

export async function deleteAssistant(url, name) {
  const ok = await confirm({
    title: name ? `Delete "${name}"?` : "Delete this assistant?",
    warning: "Its thread goes with it. The coders it steers are released and yours again, the shared memory is kept.",
    kind: "delete",
    confirmText: "Delete",
  });
  if (!ok) return false;
  let released = "";
  try {
    const response = await postForm(url, { form: "delete" });
    await ensureOk(response, "The assistant could not be deleted.");
    // The answer names the coders that came back, and that is the one thing
    // the user cannot see for themselves once the row is gone.
    released = (await response.json().catch(() => ({})))?.released || "";
  } catch (err) {
    notifyError(err?.message || "The assistant could not be deleted.");
    return false;
  }
  forgetPlace(url.slice(url.lastIndexOf("/") + 1));
  if (released) notifySuccess(released);
  return true;
}
