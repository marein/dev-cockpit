import { forgetPlace } from "@dc/assistant-place";
import { confirm, fire } from "@dc/dialog";
import { ensureOk, postForm } from "@dc/http";
import { invalid, promptView } from "@dc/prompt-view";
import { errorText, notifyError, notifySuccess } from "@dc/toast";

export function filesItem(url) {
  return { label: "Files", icon: "ti-folder", href: `${url}/editor` };
}

export function shareItem(id) {
  return { label: "Share", icon: "ti-share", href: `/settings/sharing?assistant=${encodeURIComponent(id)}` };
}

const SLACK = { name: "Slack", form: "slack", place: "thread", icon: "ti-brand-slack", open: "Open Slack thread", tie: "Tie to Slack" };
const TELEGRAM = { name: "Telegram", form: "telegram", place: "topic", icon: "ti-brand-telegram", open: "Open in Telegram", tie: "Bring to Telegram" };

// botItems are what an assistant's menu offers of each chat bot, read off
// its row (assistant_bot_attrs.gohtml): where it answers and its untie, or
// its tie while the bot can, the reason where it cannot, nothing without the
// bot.
export function botItems(row) {
  const data = row?.dataset || {};
  const url = data.assistantUrl;
  const name = data.assistantName || "";
  return [
    ...itemsOf(SLACK, data.assistantSlackThread, data.assistantSlackTie, url, name, () => void tieToSlack(url, name)),
    ...itemsOf(TELEGRAM, data.assistantTelegramTopic, data.assistantTelegramTie, url, name, () => void bringToTelegram(url)),
  ];
}

function itemsOf(bot, link, why, url, name, tie) {
  if (link) {
    return [
      { label: bot.open, icon: bot.icon, href: link, target: "_blank" },
      { label: `Untie from ${bot.name}`, icon: "ti-unlink", action: () => void untie(url, name, bot) },
    ];
  }
  if (why === undefined) return [];
  if (why) return [{ label: why, icon: bot.icon, disabled: true }];
  return [{ label: bot.tie, icon: bot.icon, action: tie }];
}

const TIE_FAILED = "The assistant could not be tied to Slack.";

// tieToSlack ties an assistant to the Slack thread of a pasted link, or to a
// new thread in the owner's direct message with the bot. A thread that goes
// to another assistant moves after a question naming that one.
async function tieToSlack(url, name) {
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

// bringToTelegram opens a new topic for the assistant in the owner's direct
// message with the Telegram bot.
async function bringToTelegram(url) {
  try {
    await ensureOk(await postForm(url, { form: "telegram-tie" }), "The assistant could not be brought to Telegram.");
    notifySuccess("The assistant answers in a new Telegram topic now.");
  } catch (err) {
    notifyError(err?.message || "The assistant could not be brought to Telegram.");
  }
}

async function untie(url, name, bot) {
  const ok = await confirm({
    title: name ? `Untie "${name}" from ${bot.name}?` : `Untie this assistant from ${bot.name}?`,
    warning: `The ${bot.place} gets a last note. A new message to the bot there starts a new assistant.`,
    confirmText: "Untie",
  });
  if (!ok) return;
  const failed = `The assistant could not be untied from ${bot.name}.`;
  try {
    await ensureOk(await postForm(url, { form: `${bot.form}-untie` }), failed);
  } catch (err) {
    notifyError(err?.message || failed);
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
