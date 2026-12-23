import { Attachments, pictureThumb } from "@dc/assistant-attach";
import { countText, growTextarea, jumpTextEdge, keepGrown } from "@dc/dom";
import { conversationRefused, csrfToken, ensureOk, postForm } from "@dc/http";
import { QuoteTray } from "@dc/chat-quote-tray";
import { paintSendFace } from "@dc/send-face";
import { notifyError } from "@dc/toast";
import * as store from "@dc/store";

const COARSE = window.matchMedia?.("(pointer: coarse)").matches ?? false;
// A file belongs to the link it was uploaded through, and a browser may open
// two links to one assistant. The page's token differs from link to link.
const LINK = csrfToken().slice(0, 8);

const quoteKey = ({ messageId, text, whole }) => JSON.stringify([messageId, text, Boolean(whole)]);

// The box on the page. A message may be taken after its box left and the
// guest came back to another one of the same conversation.
let standing = null;

// The message box of a guest whose link grants writing to the assistant, with
// the quotes and the files over it and the stop of an answer to nobody else.
// Its unsent words and quotes stay in this browser and never reach the server,
// a file is uploaded at once and the browser keeps its name and thumbnail.
// They leave the box only once the server took them: a refusal, a grant or a
// link that ended among them, keeps everything where it was.
export class ShareComposer {
  constructor(form, { root, follow, scroller, earlier, sent, signal }) {
    this.form = form;
    this.follow = follow;
    this.scroller = scroller;
    this.earlier = earlier;
    this.sent = sent;
    this.signal = signal;
    standing = this;
    this.input = form.querySelector("[data-share-input]");
    this.button = form.querySelector("[data-share-send]");
    this.stop = form.querySelector("[data-share-stop]");
    this.counter = form.querySelector("[data-share-count]");
    this.refused = form.querySelector("[data-share-refused]");
    this.maxBytes = Number(form.dataset.maxBytes);
    this.key = `dc-share-draft:${form.dataset.assistantId}`;
    this.quotesKey = `dc-share-quotes:${form.dataset.assistantId}`;
    this.filesKey = `dc-share-files:${form.dataset.assistantId}`;
    this.sending = false;
    this.quoting = false;
    if (!this.input.value) this.input.value = store.get(this.key);
    this.quotes = new QuoteTray({
      container: form.querySelector("[data-share-quotes]"),
      input: this.input,
      earlier: () => this.earlier,
      scroller,
      signal,
      onChange: () => this.edited(),
      onSubmit: () => void this.send(),
    });
    this.files = new Attachments(root, {
      input: this.input,
      uploadUrl: form.dataset.uploadUrl,
      maxFileBytes: Number(form.dataset.maxFileBytes),
      maxBytes: this.maxBytes,
      pasteChars: Number(form.dataset.pasteFileChars) || 0,
      drawn: () => this.sync(),
      changed: () => {
        void this.keepFiles();
        this.edited();
      },
      failed: (error) => notifyError(conversationRefused(error, error.message)),
      uploadSignal: signal,
      signal,
    });
    this.restoreTrays();
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      void this.send();
    }, { signal });
    this.input.addEventListener("keydown", (event) => this.onKeydown(event), { signal });
    this.input.addEventListener("input", () => {
      this.quotes.onMainInput();
      this.edited();
    }, { signal });
    this.stop.addEventListener("click", () => void this.cancel(), { signal });
    keepGrown(this.input, () => this.grow(), signal);
    this.changed();
    if (!COARSE) this.input.focus({ preventScroll: true });
  }

  restoreTrays() {
    this.quotes.set(store.getJSON(this.quotesKey, []), { silent: true });
    const kept = store.getJSON(this.filesKey);
    this.files.set(kept?.link === LINK ? kept.files : []);
  }

  onKeydown(event) {
    if (jumpTextEdge(event, this.input)) return;
    if (event.key !== "Enter" || COARSE || event.shiftKey || event.isComposing) return;
    event.preventDefault();
    void this.send();
  }

  grow() {
    this.follow.keep(() => growTextarea(this.input, () => this.scroller.clientHeight));
  }

  edited() {
    this.say("");
    this.changed();
  }

  changed() {
    if (this.input.value) store.set(this.key, this.input.value);
    else store.remove(this.key);
    if (this.quotes.items.length) store.setJSON(this.quotesKey, this.quotes.items);
    else store.remove(this.quotesKey);
    this.grow();
    this.sync();
  }

  // keepFiles writes what stands in the tray, and once more with every
  // thumbnail made, a picture has no address to load it from after a reload.
  async keepFiles() {
    this.storeFiles();
    await Promise.all(this.files.ready().filter((file) => file.media === "image").map(async (file) => {
      file.thumb = await pictureThumb(file).catch(() => "");
    }));
    if (!this.signal.aborted) this.storeFiles();
  }

  storeFiles() {
    const kept = this.files.ready().map(({ name, media, size, thumb }) => ({ name, media, size, thumb }));
    if (kept.length) store.setJSON(this.filesKey, { link: LINK, files: kept });
    else store.remove(this.filesKey);
  }

  sync() {
    const over = countText(this.counter, this.quotes.framedBytes(this.input.value), this.maxBytes);
    this.off = over || this.sending || this.files.busy();
    paintSendFace(this.button, { quote: this.quoting, off: this.off, title: "Send" });
  }

  wearQuote(on) {
    this.quoting = on;
    this.sync();
  }

  say(words) {
    this.refused.textContent = words;
    this.refused.hidden = !words;
  }

  // stoppable shows the stop for the answer id names, none without one.
  stoppable(id) {
    this.stop.dataset.shareStop = id;
    this.stop.hidden = !id;
    this.stop.disabled = false;
  }

  // post tells whether the server took what the guest did here, and says under
  // the box why it did not.
  async post(fields, lost) {
    this.say("");
    try {
      await ensureOk(await postForm(this.form.action, fields), lost);
      return true;
    } catch (error) {
      this.say(conversationRefused(error, lost));
      return false;
    }
  }

  async cancel() {
    this.stop.disabled = true;
    if (!(await this.post({ form: "cancel", message_id: this.stop.dataset.shareStop }, "The answer could not be stopped."))) this.stop.disabled = false;
    if (!COARSE) this.input.focus({ preventScroll: true });
  }

  // takeOut takes a sent message out of the box. Words typed, quotes taken and
  // files attached while it was on its way stay for the next one.
  takeOut(typed, quoted, files) {
    if (this.signal.aborted) {
      if (standing !== this && standing.key === this.key && !standing.signal.aborted) {
        standing.takeOut(typed, quoted, files);
        return;
      }
      this.input.value = store.get(this.key);
      this.restoreTrays();
    }
    const quotes = new Set(quoted.map(quoteKey));
    const names = new Set(files.map((file) => file.name));
    if (this.input.value.startsWith(typed)) this.input.value = this.input.value.slice(typed.length);
    this.quotes.set(this.quotes.items.filter((quote) => !quotes.has(quoteKey(quote))), { silent: true });
    this.files.change(this.files.list.filter((file) => file.progress < 1 || !names.has(file.name)));
  }

  async send() {
    const typed = this.input.value;
    const files = this.files.ready();
    if (this.off || !(typed.trim() || files.length || this.quotes.hasComments())) return;
    const quoted = [...this.quotes.items];
    const fields = new URLSearchParams({ form: "message", message: typed });
    if (quoted.length) fields.set("quotes", JSON.stringify(this.quotes.payload()));
    for (const file of files) fields.append("attachment", file.name);
    this.sending = true;
    this.sync();
    this.follow.pin();
    await this.earlier.end();
    if (await this.post(fields, "The message could not be sent.")) {
      this.takeOut(typed, quoted, files);
      this.follow.pin();
      void this.sent();
    }
    this.sending = false;
    this.sync();
    if (!COARSE) this.input.focus({ preventScroll: true });
  }
}
