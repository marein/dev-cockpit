// Never below 6.2.108, older versions run code of a hostile document.
const ROOT = "https://cdn.jsdelivr.net/npm/pdfjs-dist@6.5.438";

// Phones limit the memory of all canvases of a page together. Over this size
// pdf.js draws only the visible part sharp.
const PHONE_CANVAS_PIXELS = 5242880;

// The bytes pdf.js asks for at once. A file of two parts or less is read as a
// whole.
const PART = 65536;

let loading = null;
let tries = 0;

// Chromium remembers until a reload that a module address failed, so every try
// after the first uses new addresses.
async function load() {
  const again = tries ? `?try=${tries}` : "";
  tries += 1;
  // Only the legacy build supports Safari from 18 on.
  const pdf = await import(`${ROOT}/legacy/build/pdf.min.mjs${again}`);
  pdf.GlobalWorkerOptions.workerSrc = `${ROOT}/legacy/build/pdf.worker.min.mjs${again}`;
  // pdf_viewer.mjs reads the library from this global while it loads.
  globalThis.pdfjsLib = pdf;
  return { pdf, web: await import(`${ROOT}/legacy/web/pdf_viewer.mjs${again}`) };
}

function unloaded() {
  loading = null;
  return Object.assign(new Error("The PDF library did not load."), { name: "LibraryError" });
}

// startWorker loads the library with the first PDF and starts the worker that
// reads one document. After a failed worker pdf.js starts no other one, so a new
// try needs a new copy of the library.
async function startWorker(signal) {
  loading ??= load();
  const lib = await loading.catch(() => { throw unloaded(); });
  signal.throwIfAborted();
  const worker = new lib.pdf.PDFWorker({ verbosity: lib.pdf.VerbosityLevel.ERRORS });
  try {
    await worker.promise;
  } catch {
    worker.destroy();
    throw unloaded();
  }
  if (signal.aborted) worker.destroy();
  signal.throwIfAborted();
  return { lib, worker };
}

// With this Accept an ended session answers 401 instead of the login page.
async function ask(url, signal, status, headers) {
  const response = await fetch(url, { headers: { Accept: "application/json", ...headers }, signal });
  if (response.status === status) return response;
  throw Object.assign(new Error(`The file answers ${response.status}.`), { status: response.status });
}

// source reads the file at url for pdf.js, from start to end, and beside that the
// parts pdf.js needs earlier. pdf.js cannot fetch them itself: it passes a Headers
// object, whose entries the fetch of pe.js drops, Range and Accept among them.
async function source({ pdf }, url, { signal, failed }) {
  const response = await ask(url, signal, 200);
  const length = Number(response.headers.get("Content-Length"));
  const parts = response.headers.get("Accept-Ranges") === "bytes" && length > 2 * PART;
  const range = new pdf.PDFDataRangeTransport(length, null);
  range.requestDataRange = async (begin, end) => {
    try {
      const part = await ask(url, signal, 206, { Range: `bytes=${begin}-${end - 1}` });
      const bytes = await part.arrayBuffer();
      if (!signal.aborted) range.onDataRange(begin, bytes);
    } catch (err) {
      failed(err);
    }
  };
  const readAll = async () => {
    const reader = response.body.getReader();
    for (let got = await reader.read(); !got.done; got = await reader.read()) range.onDataProgressiveRead(got.value);
    range.onDataProgressiveDone();
  };
  // With parts pdf.js still asks for what is missing.
  readAll().catch((err) => { if (!parts) failed(err); });
  return { range, disableRange: !parts, rangeChunkSize: PART };
}

// openPdf answers the document at url and the library. All of it ends with signal.
// failed is called when a part of the file does not load. Without the addresses of
// the character maps, the standard fonts and the decoders some pages stay empty.
export async function openPdf(url, { signal, failed }) {
  const { lib, worker } = await startWorker(signal);
  let task = null;
  signal.addEventListener("abort", async () => {
    await task?.destroy();
    worker.destroy();
  });
  const file = await source(lib, url, { signal, failed });
  signal.throwIfAborted();
  task = lib.pdf.getDocument({
    ...file,
    worker,
    cMapUrl: `${ROOT}/cmaps/`,
    standardFontDataUrl: `${ROOT}/standard_fonts/`,
    wasmUrl: `${ROOT}/wasm/`,
    iccUrl: `${ROOT}/iccs/`,
    enableXfa: false,
    disableWorkerRendering: true,
    verbosity: lib.pdf.VerbosityLevel.ERRORS,
  });
  return { lib, doc: await task.promise };
}

// pdfViewer draws the pages near the view into scroller. It gets no scripting
// manager, so no script of a document ever runs.
export function pdfViewer({ pdf, web }, { scroller, pages, signal }) {
  const eventBus = new web.EventBus();
  const linkService = new web.PDFLinkService({
    eventBus,
    externalLinkTarget: web.LinkTarget.BLANK,
    externalLinkRel: "noopener noreferrer nofollow",
    ignoreDestinationZoom: true,
  });
  const l10n = new web.GenericL10n();
  const viewer = new web.PDFViewer({
    container: scroller,
    viewer: pages,
    eventBus,
    linkService,
    l10n,
    annotationMode: pdf.AnnotationMode.ENABLE,
    annotationEditorMode: pdf.AnnotationEditorType.DISABLE,
    enableAutoLinking: false,
    enableSelectionRendering: false,
    maxCanvasPixels: matchMedia("(pointer: coarse)").matches ? PHONE_CANVAS_PIXELS : undefined,
    removePageBorders: true,
    abortSignal: signal,
  });
  linkService.setViewer(viewer);
  return {
    viewer,
    on: (name, fn) => eventBus.on(name, fn, { signal }),
    show(doc) {
      viewer.setDocument(doc);
      linkService.setDocument(doc);
    },
    close() {
      // Safari keeps the memory of a canvas that only left the page.
      for (const page of viewer.getCachedPageViews()) page.destroy();
      viewer.setDocument(null);
      linkService.setDocument(null);
      void l10n.destroy();
    },
  };
}
