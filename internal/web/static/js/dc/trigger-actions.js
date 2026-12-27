import { confirm } from "@dc/dialog";
import { ensureOk, postForm } from "@dc/http";
import { notifyError, notifySuccess } from "@dc/toast";

// deleteTrigger asks for and deletes one global trigger, and answers whether
// it is gone.
export async function deleteTrigger(id, name) {
  const ok = await confirm({
    title: `Delete global trigger "${name}"?`,
    warning: "Its answers and files go with it. A run in progress is stopped.",
    kind: "delete",
    confirmText: "Delete",
  });
  if (!ok) return false;
  try {
    await ensureOk(await postForm("/triggers", { form: "remove", id }), "The global trigger could not be deleted.");
  } catch (err) {
    notifyError(err?.message || "The global trigger could not be deleted.");
    return false;
  }
  notifySuccess("The global trigger is deleted.");
  return true;
}

// pauseTrigger pauses or resumes one global trigger. The page and the list
// change once the server's signal comes.
export async function pauseTrigger(id, pause) {
  const failed = `The global trigger could not be ${pause ? "paused" : "resumed"}.`;
  try {
    await ensureOk(await postForm("/triggers", { form: pause ? "pause" : "resume", id }), failed);
  } catch (err) {
    notifyError(err?.message || failed);
  }
}
