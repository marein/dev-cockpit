import { ensureOk, postJSON } from "@dc/http";
import { openRefSheet } from "@dc/ref-picker";
import { notifyError } from "@dc/toast";

// The base a project's branch is measured against: the suggestion, or the
// base the owner picked for the branch, which the server keeps for every
// device and which the card, Changes and the editor's compare with the
// working copy since the split all show.

export const sharedPair = (pair) => pair.worktree && pair.mode === "since";

// readPair reads the pair of the editor's compare a device stored. For the
// owner the working copy compared since the split is the project's pair, its
// left side the base above: a left side a device stored there is not read, so
// an old pick of one device never stands against it. Every other pair stays
// the device's, and every pair of a guest.
export function readPair(saved, owner) {
  const worktree = !saved || saved.worktree === true;
  const mode = saved && saved.mode === "direct" ? "direct" : "since";
  const own = !owner || !sharedPair({ worktree, mode });
  return {
    from: own && saved && typeof saved.from === "string" ? saved.from : "",
    to: saved && typeof saved.to === "string" ? saved.to : "",
    mode,
    worktree,
  };
}

// pickBase keeps base for the branch the page saw HEAD on, head, undefined
// where it saw none yet; an empty base takes the pick away. landed runs once
// the pick landed, a refusal is a toast, and the answer says which it was.
export async function pickBase(url, head, base, landed) {
  try {
    await ensureOk(await postJSON(url, { branch: head, base }), "The base could not be picked.");
  } catch (err) {
    notifyError(err.message || "The base could not be picked.");
    return false;
  }
  landed();
  return true;
}

// wireBasePicker lets the owner pick the base in the head of a project's
// Changes, in the editor's picker over any branch, remote, tag or commit, or
// as typed, and the reset back to the suggestion. landed runs once a pick
// landed, other pages follow the git event it sends.
export function wireBasePicker(root, { signal, landed }) {
  root.addEventListener("click", (event) => {
    const button = event.target.closest("[data-assistant-changes-pick]");
    if (button) {
      event.preventDefault();
      openPicker(button, signal, landed);
      return;
    }
    const reset = event.target.closest("[data-assistant-changes-reset]");
    const pick = reset?.closest("[data-assistant-changes-base]")?.querySelector("[data-assistant-changes-pick]");
    if (!pick) return;
    event.preventDefault();
    void choose(target(pick), "", landed);
  }, { signal });
}

// The view swaps its markup on every git signal, so a pick holds what the
// button named when it was tapped, never the button.
const target = (button) => ({ url: button.dataset.assistantChangesPick, branch: button.dataset.branch });

const choose = (to, base, landed) => pickBase(to.url, to.branch, base, landed);

function openPicker(button, signal, landed) {
  const frame = button.closest("[data-assistant-aside]")?.querySelector("[data-ref-sheet]");
  if (!frame) return;
  const to = target(button);
  openRefSheet(frame, {
    title: "Compare from",
    refsUrl: button.dataset.refsUrl,
    kinds: ["branch", "remote", "tag", "commit"],
    raw: true,
    placeholder: "Branch, tag or commit…",
    onPick: (base) => choose(to, base, landed),
    signal,
  });
}
