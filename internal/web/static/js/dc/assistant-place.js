import { savedPlace } from "@dc/editor-saved";
import * as store from "@dc/store";

const PREFIX = "dc-assistant-aside:";
// A place leaves with its assistant (keepPlaces, forgetPlace). The cap holds
// a device that never sees the whole list, the places looked at longest ago go
// first.
const KEPT = 50;
// A scroll is written once it rests, at the pace of the list column's own
// (keepCtxScroll in @dc/ctx).
const REST_MS = 150;
// The aside waits invisible while it lands, at most as long as its style
// alone lets it wait (assistant-aside.css).
const WAIT_MS = 2000;
const TAKES = ["pointerdown", "touchstart", "wheel", "keydown"];
const LANDING = "dc-aside-landing";
// What the lists of an open project's Changes keep stays small: a place holds
// one project, and its lists hold a filter, their newest folded folders and a
// batch.
const KEPT_LISTS = 4;
const KEPT_FILTER = 200;
const KEPT_FOLDS = 200;

const places = new WeakMap();
const landed = new WeakSet();

// assistantPlace keeps where the reader left the aside of an assistant, per
// assistant and per device: the open tab, the project open in Projects with
// its section, its unfolded lists, the filter, folded folders and grown batch
// of each list of its Changes and the scroll its cards had, the scroll, the
// unfolded rows, the older projects, and of Files the same of its list, the
// open file, both scrolls and what the file itself keeps (dc-file-view). Each
// list of the aside calls it whenever it connects. The first time a list puts
// its own part back: its rows unfold and its tab opens at once, what has to be
// pulled first (the project, the older projects) comes while the aside's body
// waits invisible, then the scroll, so the place shows as a whole. A part that
// is gone falls back quietly, the write that ends the landing drops it and
// dates the place, which is what keeps it among the kept. A list that connects
// again moved with its aside into a fresh surface, and a moved box loses its
// scroll, the open tab's list gives it back, as it does when the aside unfolds
// (@dc/ctx, toggleAsideFold). restore lends the list's pulls: older(), and
// project(saved), which answers whether the project stands with its rows as
// far as saved.scroll reaches, the Projects list lends lists(), what the lists
// of the open project's Changes keep, and the Files list lends files, which
// reads and restores its own part. save stores the place at once, moved once
// the scroll rests.
export function assistantPlace(list, restore) {
  const aside = list.closest("[data-assistant-aside]");
  const id = aside?.dataset.assistantAside;
  if (!id) {
    list.closest(".dc-assistant-aside-body")?.classList.remove(LANDING);
    return null;
  }
  let place = places.get(aside);
  if (!place) {
    const saved = recall(id);
    place = { aside, id, saved, top: saved?.scroll || 0, landing: 0, timer: 0, wait: 0, shown: false };
    places.set(aside, place);
    if (saved) place.wait = window.setTimeout(() => showEarly(place), WAIT_MS);
    else show(place);
  }
  if (restore.lists) place.lists = restore.lists;
  if (restore.files) place.files = restore.files;
  wire(place, list);
  if (!landed.has(list)) {
    landed.add(list);
    land(place, list, restore);
  } else if (list.classList.contains("active") && !place.landing) {
    const scroller = list.scroller();
    if (scroller.getClientRects().length) scroller.scrollTop = place.top;
  }
  return { save: () => save(place), moved: () => later(place) };
}

function wire(place, list) {
  const { signal } = list.ac;
  place.aside.addEventListener("shown.bs.tab", (event) => {
    if (event.target.getAttribute("aria-controls") === list.id || list.contains(event.target)) save(place);
  }, { signal });
  list.addEventListener("shown.bs.collapse", () => save(place), { signal });
  list.addEventListener("hidden.bs.collapse", () => save(place), { signal });
  document.addEventListener("dc:aside-fold", (event) => {
    if (!event.detail?.folded && list.classList.contains("active") && !place.landing) list.scroller().scrollTop = place.top;
  }, { signal });
  const scroller = list.scroller();
  scroller.addEventListener("scroll", () => {
    if (!list.classList.contains("active") || list.scroller() !== scroller) return;
    place.top = Math.round(scroller.scrollTop);
    later(place);
  }, { passive: true, signal });
}

function later(place) {
  if (!place.timer) place.timer = window.setTimeout(() => save(place), REST_MS);
}

function land(place, list, restore) {
  const { saved } = place;
  if (!saved || place.shown) return;
  place.landing += 1;
  const pane = list.getAttribute("pane");
  unfold(list, saved.folds);
  const shows = saved.tab === pane;
  if (shows && !list.classList.contains("active")) {
    const tab = place.aside.querySelector(`[data-bs-toggle="tab"][aria-controls="${CSS.escape(list.id)}"]`);
    if (tab) window.bootstrap?.Tab.getOrCreateInstance(tab).show();
  }
  let top = saved.scroll;
  const pulls = [];
  if (saved.older.includes(pane)) pulls.push(restore.older());
  if (pane === "projects" && saved.project) {
    pulls.push(restore.project({ ...saved.project, folds: saved.folds, scroll: top }).then((stands) => {
      if (!stands) top = saved.project.list;
    }));
  }
  // A hidden Files tab pulls its files once it shows.
  if (pane === "files") {
    const back = restore.files.restore(saved.files);
    if (shows) pulls.push(back);
  }
  const settle = () => {
    if (place.shown) return;
    if (shows && pane !== "files" && list.isConnected && list.classList.contains("active")) list.scroller().scrollTop = top;
    place.landing -= 1;
    later(place);
    if (!place.landing && lists(place).every((each) => landed.has(each))) show(place);
  };
  if (pulls.length) void Promise.allSettled(pulls).then(settle);
  else settle();
}

// show ends the landing, once every list put its part back or the reader took
// the aside. What is still out then comes as it arrives without the scroll it
// was left at, the aside is the reader's from here.
function show(place) {
  window.clearTimeout(place.wait);
  place.shown = true;
  place.landing = 0;
  uncover(place);
}

function uncover(place) {
  place.aside.querySelector(".dc-assistant-aside-body")?.classList.remove(LANDING);
}

// showEarly shows the aside after WAIT_MS while its place still lands. It
// lands once it stands, unless the reader takes the aside first.
function showEarly(place) {
  if (!place.landing) {
    show(place);
    return;
  }
  uncover(place);
  for (const type of TAKES) place.aside.addEventListener(type, () => show(place), { capture: true, passive: true, once: true });
}

function lists(place) {
  return [...place.aside.querySelectorAll("dc-assistant-list[pane]")];
}

// unfold opens the folds of ids that stand in root, the way a reader's tap
// leaves them: the class Bootstrap reads and the state of the control. The
// rests of the Changes lists are the view's own to unfold, it pulls them.
export function unfold(root, ids) {
  for (const id of ids) {
    const fold = root.querySelector(`#${CSS.escape(id)}[data-assistant-fold]:not([data-assistant-rest])`);
    if (!fold) continue;
    fold.classList.add("show");
    root.querySelector(`[aria-controls="${CSS.escape(id)}"]`)?.setAttribute("aria-expanded", "true");
  }
}

// save writes the place as the aside shows it, while no list still puts its
// own part back. A scroller off the screen (the editor's tab waiting for its
// sheet) has no position to tell and keeps the last one.
function save(place) {
  window.clearTimeout(place.timer);
  place.timer = 0;
  if (place.landing) return;
  const { aside } = place;
  const all = lists(place);
  const active = all.find((list) => list.classList.contains("active"));
  const scroller = active?.scroller?.();
  if (scroller?.isConnected && scroller.getClientRects().length) place.top = Math.round(scroller.scrollTop);
  const view = aside.querySelector('dc-assistant-list[pane="projects"] > [data-assistant-project-view]');
  const opened = view && !view.hidden && view.dataset.project;
  const key = PREFIX + place.id;
  const first = store.get(key, null) === null;
  store.setJSON(key, {
    tab: active?.getAttribute("pane") || "",
    scroll: place.top,
    folds: [...aside.querySelectorAll("[data-assistant-fold][id]:not([data-assistant-rest])")]
      .filter((fold) => fold.classList.contains("show") || aside.querySelector(`[aria-controls="${CSS.escape(fold.id)}"]`)?.getAttribute("aria-expanded") === "true")
      .map((fold) => fold.id),
    older: all.filter(foldsBack).map((list) => list.getAttribute("pane")),
    project: opened ? { name: view.dataset.project, section: view.dataset.section || "", more: view.dataset.more || "", list: Number(view.dataset.listScroll) || 0, lists: keptLists(place.lists?.()) } : null,
    files: keptFiles(place.files?.state()),
    at: Date.now(),
  });
  if (first) prune();
}

// foldsBack says a list shows its older rows behind a control that folds them
// again. One that only shows them stays as it is, a place that unfolded it
// would leave the reader no way back.
function foldsBack(list) {
  const all = new URL(list.getAttribute("list-url") || "", window.location.href).searchParams.has("all");
  return all && !!list.querySelector("[data-assistant-older][aria-expanded]");
}

// A row the reader unfolded stays unfolded over a swap: the ids that stand
// open are carried onto the rows that arrive, as the class and the state of
// the control, which is what Bootstrap reads before it ever instantiates a
// collapse. Without it every event of the assistant closes what somebody is
// reading. A fold still opening is open: its control says so from the click
// on, the class only once the animation ended.
export function carryUnfolded(current, fresh) {
  for (const fold of current.querySelectorAll("[data-assistant-fold]")) {
    const opening = current.querySelector(`[aria-controls="${CSS.escape(fold.id)}"]`)?.getAttribute("aria-expanded") === "true";
    if (!fold.classList.contains("show") && !opening) continue;
    const next = fresh.querySelector(`#${CSS.escape(fold.id)}[data-assistant-fold]`);
    if (!next) continue;
    next.classList.add("show");
    fresh.querySelector(`[aria-controls="${CSS.escape(fold.id)}"]`)?.setAttribute("aria-expanded", "true");
  }
}

// keepPlaces drops the place of every assistant whose id is not in living.
// Only a list of every assistant that lives may judge, one that misses an
// assistant would take its place.
export function keepPlaces(living) {
  const ids = new Set(living);
  for (const key of store.keys(PREFIX)) {
    if (!ids.has(key.slice(PREFIX.length))) store.remove(key);
  }
}

export function forgetPlace(id) {
  store.remove(PREFIX + id);
}

function prune() {
  const kept = store.keys(PREFIX).map((key) => ({ key, at: Number(store.getJSON(key, null)?.at) || 0 }));
  kept.sort((a, b) => b.at - a.at);
  for (const { key } of kept.slice(KEPT)) store.remove(key);
}

// keptLists bounds what the lists of Changes keep: a few lists, each as keptList
// says.
function keptLists(lists) {
  const kept = {};
  for (const [name, list] of Object.entries(lists && typeof lists === "object" ? lists : {}).slice(0, KEPT_LISTS)) {
    if (name && list && typeof list === "object") kept[name] = keptList(list);
  }
  return kept;
}

// keptList keeps a filter of a sane length, the newest folded folders and the
// batch.
function keptList(list) {
  return {
    filter: textOf(list?.filter).slice(0, KEPT_FILTER),
    folded: (Array.isArray(list?.folded) ? list.folded : []).filter((dir) => typeof dir === "string" && dir).slice(-KEPT_FOLDS),
    shown: Math.round(offsetOf(list?.shown)),
  };
}

function keptFiles(files) {
  return { list: keptList(files?.list), path: textOf(files?.path), top: offsetOf(files?.top), at: offsetOf(files?.at), spot: keptSpot(files?.spot) };
}

// keptSpot reads the stored spot of a dc-file-view.
function keptSpot(spot) {
  return { source: spot?.source === true, page: { at: textOf(spot?.page?.at) }, pdf: savedPlace(spot?.pdf) || {} };
}

const textOf = (value) => (typeof value === "string" ? value : "");
const offsetOf = (value) => (Number.isFinite(value) && value > 0 ? value : 0);

// recall reads a place back as only the cockpit writes it, whatever the
// storage holds.
function recall(id) {
  const saved = store.getJSON(PREFIX + id, null);
  if (!saved || typeof saved !== "object") return null;
  const texts = (value) => (Array.isArray(value) ? value.filter((each) => typeof each === "string" && each) : []);
  const project = saved.project && typeof saved.project === "object" && textOf(saved.project.name) ? saved.project : null;
  return {
    tab: textOf(saved.tab),
    scroll: offsetOf(saved.scroll),
    folds: texts(saved.folds),
    older: texts(saved.older),
    project: project && { name: project.name, section: textOf(project.section), more: textOf(project.more), list: offsetOf(project.list), lists: keptLists(project.lists) },
    files: keptFiles(saved.files),
  };
}
