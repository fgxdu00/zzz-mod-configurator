import { again, applySettings, closePage, findFor, openPage, paneItems, place as browsePlace, refreshBadges, reinstall, renderBrowse, restore, size, watch } from "./browse.js";
import { loaderSettings, refreshLoader, startPlay } from "./play.js";
import { view } from "./viewer.js";
import { addMod } from "./add.js";
import { checkAtStart, checkButton, followMods, hasUpdate, isOwn, modID, newsButtons, wanted, update, updateButton, updateTag, versionNote } from "./updates.js";
import { $, main, dialog, el, icon, api, mentioned } from "./ui.js";

const toastBox = $("#toast");

export const state = {
  view: "mods", mods: [], conflicts: [], blur: false,
  cat: "", search: "", selecting: false, picked: new Set(), listY: 0, sort: "character", reverse: false,
  mod: null, find: null, edits: {}, hide: null, presetName: "",
};

let toastTimer;
export function toast(text, action, bad, time) {
  clearTimeout(toastTimer);
  toastBox.replaceChildren(el("span", { class: bad ? "bad" : "" }, text),
    action ? el("button", { onclick: () => { toastBox.replaceChildren(); action.run(); } }, action.label) : "");
  toastTimer = setTimeout(() => toastBox.replaceChildren(), time || (bad ? 12000 : 9000));
}
export const guard = (f) => async (...a) => {
  try { await f(...a); } catch (e) {
    if (e.needFolder) { state.view = "settings"; await render(); } else toast(e.message, null, true);
  }
};

/* ---------- loading ---------- */

export async function load() {
  const { version } = await api("version"); // first, so a change during loading is noticed later
  const [lib, set] = await Promise.all([api("library"), api("settings")]);
  state.mods = lib.mods;
  state.blur = set.settings.blurNsfw;
  applySettings(set.settings);
  state.sort = sorts[set.settings.sort] ? set.settings.sort : "character";
  state.reverse = Boolean(set.settings.reverse);
  sortMods();
  state.conflicts = await api("conflicts");
  const n = state.conflicts.filter((c) => c.severity === "high").length;
  $("#badge").textContent = n;
  $("#badge").hidden = !n;
  state.version = version;
  followMods();
}

// Follows changes made outside the app, such as mods added or switched in the mod manager.
let syncing = false;
async function sync() {
  if (syncing || document.hidden || $(".context") || !state.version || dialog.open || pending()) return;
  const typing = document.activeElement?.matches("input[type=text]");
  if (typing || state.view === "settings") return;
  syncing = true;
  try {
    if ((await api("version")).version === state.version || dialog.open || pending() || $(".context")) return;
    const id = state.mod?.mod.id;
    if (!id && state.view === "mods") { await load(); state.refill(); return; }
    if (state.view === "browse") { await load(); refreshBadges(); renderPane(); return; }
    await load();
    if (id && !state.mods.some((m) => m.key === state.mod.mod.key)) {
      const name = state.mod.mod.name;
      state.mod = null;
      await render();
      toast(name + " is not in the mods folder any more.");
      return;
    }
    if (dialog.open || pending()) return;
    if (id) await fetchMod(id);
    const y = main.scrollTop;
    await render();
    main.scrollTop = y;
  } catch { /* the next try or the next click reports it */ } finally { syncing = false; }
}
setInterval(sync, 3000);
addEventListener("focus", sync);

/* ---------- a new version of the app ---------- */

async function checkUpdate() {
  try { $("#update").hidden = !(await api("update")).ready; await refreshLoader(); } catch { /* the app is closing */ }
}
startPlay();
checkUpdate();
setInterval(checkUpdate, 5000);
$("#update").addEventListener("click", guard(async () => {
  if (await leave()) await api("update", {});
}));

/* ---------- back and forward ---------- */

// Every page is a step in the window's own history, so the mouse's side buttons work.
let step = 0, ignore = false;
const place = () => ({ step, view: state.view, mod: state.mod?.mod.key || null, browse: state.view === "browse" ? browsePlace() : null });
export function visit() { step++; history.pushState(place(), ""); }

export async function go(view, cat) {
  if (state.view === view && !state.mod && cat === undefined && !browsePlace().id) return;
  if (!(await leave())) return;
  const moved = state.view !== view || state.mod || browsePlace().id;
  closePage();
  state.view = view;
  state.mod = null;
  if (cat !== undefined) { state.cat = cat; state.listY = 0; }
  if (moved) visit();
  sortMods();
  await render();
}

function back() {
  if (dialog.open) dialog.close(); else if (step > 0) history.back(); else if (state.mod) guard(go)(state.view);
}
function forward() { if (!dialog.open) history.forward(); }

addEventListener("popstate", guard(async (e) => {
  const to = e.state;
  if (!to) return;
  const by = to.step - step;
  step = to.step;
  if (ignore) { ignore = false; return; }
  if (dialog.open || !(await leave())) { ignore = true; history.go(-by); return; }
  state.view = to.view;
  state.mod = null;
  if (to.browse) restore(to.browse); else closePage();
  if (to.mod) {
    if (!state.mods.some((m) => m.key === to.mod)) toast("That mod is not in the mods folder any more.");
    else { state.find = null; state.presetName = ""; await fetchMod(to.mod); }
  }
  await render();
}));
// Button 3 is "back" and 4 is "forward". The page handles them, so the window does not do it twice.
for (const type of ["mousedown", "mouseup"]) {
  addEventListener(type, (e) => {
    if (e.button !== 3 && e.button !== 4) return;
    e.preventDefault();
    if (type === "mouseup") { if (e.button === 3) back(); else forward(); }
  });
}
addEventListener("keydown", (e) => {
  if (e.altKey && !e.ctrlKey && !e.shiftKey && (e.key === "ArrowLeft" || e.key === "ArrowRight") && !dialog.open) {
    e.preventDefault();
    if (e.key === "ArrowLeft") back(); else forward();
  } else if (e.ctrlKey && e.code === "KeyF" && $("input[type=search]")) {
    e.preventDefault(); $("input[type=search]").select();
  } else if (e.key === "Escape" && state.selecting && !dialog.open && !state.mod && state.view === "mods") {
    state.selecting = false; state.picked.clear(); state.refill();
  }
});

export const pending = () => state.hide !== null || Object.values(state.edits).some((e) =>
  Object.keys(e.values).length + Object.keys(e.bindings).length + Object.keys(e.hotkeyOn).length);

export function leave() {
  if (!state.mod || !pending()) return Promise.resolve(true);
  return ask("Leave without saving?", "Your changes to this mod are not saved yet.", "Leave");
}

export async function render() {
  renderPane();
  if (state.mod) { renderMod(); main.scrollTop = 0; return; }
  if (state.view === "browse") return renderBrowse(); // it scrolls by itself
  await { mods: renderMods, conflicts: renderConflicts, history: renderHistory, settings: renderSettings }[state.view]();
  main.scrollTop = state.view === "mods" ? state.listY : 0;
}

export function renderPane() {
  const inMods = state.view === "mods";
  for (const b of document.querySelectorAll("nav button")) {
    if (b.dataset.view === state.view && !(inMods && state.cat)) b.setAttribute("aria-current", "page"); else b.removeAttribute("aria-current");
  }
  const counts = new Map();
  for (const m of state.mods) {
    const c = counts.get(m.category) || [0, 0];
    counts.set(m.category, [c[0] + (m.active ? 1 : 0), c[1] + 1]);
  }
  if (state.view === "browse") {
    const box = $("#cats"), y = box.dataset.of === "browse" ? box.scrollTop : 0;
    box.replaceChildren(...paneItems());
    box.dataset.of = "browse";
    box.ariaLabel = "Categories";
    box.scrollTop = y;
    return;
  }
  $("#cats").dataset.of = "mods";
  $("#cats").ariaLabel = "Characters";
  if (state.cat && !counts.has(state.cat)) state.cat = "";
  $("#cats").replaceChildren(...[...counts].sort((a, b) => a[0].localeCompare(b[0])).map(([c, [on, all]]) =>
    el("button", { "aria-current": inMods && state.cat === c ? "page" : null, title: on + " of " + all + " enabled", onclick: guard(() => go("mods", c)) },
      el("span", { class: "cat" }, c), el("span", { class: "dim" }, all))));
}

/* ---------- mods ---------- */

const statusText = { baked: "Baked", partial: "Partly baked", open: "Not baked", none: "No options" };

function picture(m) {
  const src = "/api/image?id=" + encodeURIComponent(m.key) + "&v=" + m.imageVersion;
  return el("span", { class: "clip" }, m.image
    ? el("img", { class: "pic" + (state.blur && m.nsfw ? " blur" : ""), src, alt: "", loading: "lazy" })
    : el("span", { class: "pic" }));
}

// All pictures of an installed mod, large.
async function viewPictures(m, list) {
  const all = list || await api("pictures?id=" + encodeURIComponent(m.key));
  if (!all.length) throw new Error("This mod has no pictures.");
  view({ title: m.name, covered: state.blur && m.nsfw, pictures: all.map((p) => ({ large: "/api/picture?id=" + encodeURIComponent(m.key) + "&name=" + encodeURIComponent(p.name) + "&v=" + p.version })) });
}

const byText = (f) => (a, b) => f(a).localeCompare(f(b), undefined, { numeric: true, sensitivity: "base" });
const byName = byText((m) => m.name), byCharacter = byText((m) => m.category), enabledFirst = (a, b) => b.active - a.active;
// Mods without options cannot be baked, so they stay at the end in both directions.
const bakedRank = { baked: 0, partial: 1, open: 2 };
function bakedFirst(a, b) {
  if (a.status === "none" || b.status === "none") return ((a.status === "none") - (b.status === "none")) * (state.reverse ? -1 : 1);
  return bakedRank[a.status] - bakedRank[b.status];
}
// Each entry: name in the menu, order, order of equal mods, and names for both directions.
const sorts = {
  character: ["Character", byCharacter, (a, b) => enabledFirst(a, b) || byName(a, b), ["A to Z", "Z to A"]],
  name: ["Name", byName, byCharacter, ["A to Z", "Z to A"]],
  enabled: ["Enabled", enabledFirst, byName, ["Enabled first", "Disabled first"]],
  baked: ["Baked", bakedFirst, byName, ["Baked first", "Not baked first"]],
  added: ["Date added", (a, b) => b.added.localeCompare(a.added), byName, ["Newest first", "Oldest first"]],
  changed: ["Date changed", (a, b) => b.changed.localeCompare(a.changed), byName, ["Newest first", "Oldest first"]],
};
function sortMods() {
  const [, order, equal] = sorts[state.sort], way = state.reverse ? -1 : 1;
  state.mods.sort((a, b) => way * order(a, b) || equal(a, b));
}

function sortMenu(fill) {
  const [title, , , ways] = sorts[state.sort];
  const set = (sort, reverse) => guard(async () => {
    Object.assign(state, { sort, reverse });
    sortMods();
    main.scrollTop = 0;
    fill();
    $(".menu > button").focus();
    await api("sort", { sort, reverse });
  });
  return dropMenu("sort", "Sort: ", title, [
    Object.entries(sorts).map(([k, [text]]) => [text, k === state.sort, set(k, false)]),
    ways.map((text, i) => [text, state.reverse === Boolean(i), set(state.sort, Boolean(i))])]);
}

// A button that opens a list. Each group holds entries of name, chosen or not, and what to do.
// With find, a box on top narrows the list down.
export function dropMenu(shape, before, title, groups, find) {
  const item = ([text, on, run]) => el("button", { role: "menuitemradio", "aria-checked": String(on), onclick: run }, el("span", { class: "tick" }, on ? icon("check") : null), text);
  const narrow = (text) => { for (const n of list.querySelectorAll("[role=menuitemradio]")) n.hidden = !n.textContent.toLowerCase().includes(text.trim().toLowerCase()); };
  const box2 = find ? el("input", { type: "search", placeholder: find, "aria-label": find, spellcheck: "false", oninput: (e) => narrow(e.target.value),
    onkeydown: (e) => { if (e.key === "Enter") { e.preventDefault(); if (box2.value.trim()) list.querySelector("button:not([hidden])")?.click(); } } }) : null;
  const list = el("div", { class: "items", role: "menu", "aria-label": before + title, hidden: true }, box2, groups.map((g, i) => [i ? el("hr") : null, g.map(item)]));
  const show = (on) => { list.hidden = !on; button.setAttribute("aria-expanded", String(on)); };
  const button = el("button", { "aria-haspopup": "menu", "aria-expanded": "false", onclick: () => { show(list.hidden); if (!list.hidden) { list.querySelector("[aria-checked=true]")?.focus(); if (box2) { box2.value = ""; narrow(""); box2.focus({ preventScroll: true }); } } } },
    shape ? icon(shape) : null, el("span", {}, el("span", { class: "dim" }, before), title));
  const box = el("div", { class: "menu", "data-menu": before.replace(/\W+/g, "").toLowerCase() }, button, list);
  box.addEventListener("focusout", (e) => { if (!box.contains(e.relatedTarget)) show(false); });
  box.addEventListener("keydown", (e) => { if (!list.hidden) menuKeys(e, list, () => { show(false); button.focus(); }); });
  return box;
}

const agoUnits = [[31536000, "year"], [2592000, "month"], [604800, "week"], [86400, "day"], [3600, "hour"], [60, "minute"]];
const ago = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
export function sinceText(t) {
  const s = Math.max(0, Date.now() / 1000 - t), [n, unit] = agoUnits.find(([u]) => s >= u) || [60, "minute"];
  return ago.format(-Math.max(1, Math.floor(s / n)), unit);
}

function menuKeys(e, list, close) {
  const all = [...list.querySelectorAll("button:not([hidden])")], i = all.indexOf(document.activeElement);
  if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); }
  else if (!all.length) return;
  else if (e.key === "ArrowDown") { e.preventDefault(); all[(i + 1) % all.length].focus(); }
  else if (e.key === "ArrowUp") { e.preventDefault(); all[(Math.max(i, 0) - 1 + all.length) % all.length].focus(); }
}

async function copyText(text) {
  try { await navigator.clipboard.writeText(text); } catch {
    const box = el("textarea", { value: text });
    document.body.append(box);
    box.select();
    const ok = document.execCommand("copy");
    box.remove();
    if (!ok) throw new Error("The name could not be copied.");
  }
}

// The right-click menu of a mod.
let closeMenu = () => {};
function modMenu(e, m, after) {
  e.preventDefault();
  closeMenu();
  const from = e.currentTarget.querySelector(".open");
  const item = (shape, text, run) => el("button", { role: "menuitem", onclick: () => { closeMenu(); guard(run)(); } }, icon(shape), text);
  const list = el("div", { class: "items context", role: "menu", "aria-label": m.name, tabindex: -1 },
    item(m.active ? "off" : "check", m.active ? "Disable" : "Enable", async () => { try { await setActive([m], !m.active); } finally { after(); } }),
    hasUpdate(m) ? item("download", "Update", () => update(m)) : null,
    m.image ? item("look", "View pictures", () => viewPictures(m)) : null,
    isOwn(m) || hasUpdate(m) ? null : item("refresh", "Reinstall", () => reinstall(m)),
    isOwn(m) ? null : item("browse", "Open mod page", () => openPage(modID(m.url))),
    item("folder", "Open folder", () => api("open", { mod: m.id })),
    el("hr"),
    item("copy", "Copy name", async () => { await copyText(m.name); toast("Name copied."); }),
    el("hr"),
    item("bin", "Remove", () => removeMods([m])));
  list.lastChild.classList.add("remove");
  let open = true;
  const close = () => {
    if (!open) return;
    open = false; // removing the menu takes its focus away, which asks to close it again
    list.remove();
    main.removeEventListener("scroll", close);
    removeEventListener("resize", close);
    removeEventListener("blur", close);
  };
  closeMenu = close;
  list.addEventListener("focusout", (f) => { if (!list.contains(f.relatedTarget)) close(); });
  list.addEventListener("keydown", (k) => {
    if (k.key === "Tab") { k.preventDefault(); return; }
    menuKeys(k, list, () => { close(); from.focus(); });
  });
  main.addEventListener("scroll", close);
  addEventListener("resize", close);
  addEventListener("blur", close);
  document.body.append(list);
  const keyboard = !e.clientX && !e.clientY || e.button !== 2, r = from.getBoundingClientRect();
  const x = keyboard ? r.left + 20 : e.clientX, y = keyboard ? r.top + 20 : e.clientY;
  list.style.left = Math.max(4, Math.min(x, innerWidth - list.offsetWidth - 4)) + "px";
  list.style.top = Math.max(4, Math.min(y, innerHeight - list.offsetHeight - 4)) + "px";
  if (keyboard) list.querySelector("button").focus(); else list.focus();
}

function visible() {
  const q = state.search.trim().toLowerCase();
  return state.mods.filter((m) =>
    (!state.cat || m.category === state.cat) && wanted(m) &&
    (!q || (m.name + " " + m.category + " " + m.author).toLowerCase().includes(q)));
}

// Switches mods on or off. The cards stay where they are until the next visit.
async function setActive(mods, on) {
  const order = new Map(state.mods.map((m, i) => [m.key, i])), keys = new Set(mods.map((m) => m.key));
  const picked = new Set(state.mods.filter((m) => state.picked.has(m.id)).map((m) => m.key));
  let problem;
  try { await api("active", { mods: mods.map((m) => m.id), on }); } catch (e) { problem = e; }
  await load();
  state.mods.sort((a, b) => (order.get(a.key) ?? 1e9) - (order.get(b.key) ?? 1e9));
  state.picked = new Set(state.mods.filter((m) => picked.has(m.key)).map((m) => m.id));
  if (state.mod) { // unsaved edits stay
    const now = state.mods.find((m) => m.key === state.mod.mod.key);
    if (now) Object.assign(state.mod.mod, { id: now.id, active: now.active });
  }
  renderPane();
  if (problem) throw problem;
  const clash = on && keys.size === 1 && partInTheWay(mods[0].key);
  if (clash) { offerPart(mods[0].name + " is enabled.", clash); return; }
  const n = keys.size, what = n === 1 ? mods[0].name + " is" : n + " mods are";
  toast(what + (on ? " enabled." : " disabled.") + " Press F10 in game.");
}

/* ---------- parts of a mod ---------- */

// Switches one part of a mod, such as one character of a set.
export async function setPart(mod, part, on, name) {
  if (state.mod && pending()) throw new Error("Save or discard your changes first.");
  try { await api("part", { mod, part, on }); } finally {
    await load();
    refreshBadges();
    if (state.mod) {
      const y = main.scrollTop;
      await fetchMod(state.mod.mod.key);
      renderPane();
      renderMod();
      main.scrollTop = y;
    } else if (state.view === "mods") state.refill(); else if (state.view === "conflicts") await render();
  }
  toast(name + (on ? " is switched on." : " is switched off.") + " Press F10 in game.");
}

// A part of another enabled mod that changes the same thing as this mod.
function partInTheWay(key) {
  const me = state.mods.find((m) => m.key === key);
  if (!me?.active) return null;
  for (const c of state.conflicts) {
    if (c.kind !== "part" || c.severity !== "high" || !c.parties.some((p) => p.mod === me.id)) continue;
    const other = c.parties.find((p) => p.mod !== me.id);
    if (other?.part) return other;
  }
  return null;
}
function offerPart(text, p) {
  toast(text + " " + p.partName + " in " + p.name + " changes the same thing.", { label: "Switch that part off", run: guard(() => setPart(p.mod, p.part, false, p.partName)) }, false, 30000);
}
// After an install that is enabled right away.
export function checkParts(key, text) {
  const clash = partInTheWay(key);
  if (clash) offerPart(text, clash);
  return Boolean(clash);
}

function partSection(m) {
  if (!m.parts.length) return null;
  const folders = [...new Set(state.mods.map((x) => x.category))];
  return el("section", {}, el("h3", {}, "Parts"),
    el("p", { class: "dim" }, "Switch a part off to use another mod in its place. In some mods the parts need each other, so if something looks wrong, switch it on again."),
    m.parts.map((p) => {
      const own = p.on ? null : mentioned(p.name, folders);
      return el("div", { class: "part" + (p.on ? "" : " is-off") },
        el("button", { class: "switch", role: "switch", "aria-checked": String(p.on), "aria-label": p.name + " on", title: p.on ? "Switch off" : "Switch on",
          onclick: guard(async (e) => {
            e.currentTarget.disabled = true;
            const at = m.parts.indexOf(p);
            try { await setPart(m.id, p.path, !p.on, p.name); } finally { renderPart(at); }
          }) }, el("span", { class: "track" }), el("span", {}, p.name)),
        p.on ? null : el("div", { class: "keys" },
          own && own !== m.category ? el("button", { onclick: guard(() => go("mods", own)) }, "Your " + own + " mods") : null,
          el("button", { onclick: guard(async () => { if (await leave()) await findFor(p.name, m.category); }) }, "Find another mod")));
    }));
}
const renderPart = (i) => { const n = document.querySelectorAll(".part .switch")[i]; if (n) { n.disabled = false; n.focus({ preventScroll: true }); } };

function onOff(m, after) {
  return el("button", {
    class: "switch", role: "switch", "aria-checked": String(m.active), "aria-label": m.name + " enabled",
    title: m.active ? "Disable" : "Enable",
    onclick: async (e) => {
      const b = e.currentTarget;
      b.disabled = true;
      b.setAttribute("aria-checked", String(!m.active));
      await guard(() => setActive([m], !m.active))();
      after();
      [...document.querySelectorAll(".switch")].find((x) => x.ariaLabel === b.ariaLabel)?.focus({ preventScroll: true });
    },
  }, el("span", { class: "track" }), el("span", {}, m.active ? "Enabled" : "Disabled"));
}

function segment(options, value, set, label) {
  return el("div", { class: "seg", role: "group", "aria-label": label }, options.map(([v, t]) =>
    el("button", { "aria-pressed": String(v === value), onclick: () => set(v) }, t)));
}

// Hides the credits of every installed mod at once. It asks nothing, because Undo brings them back.
let hiding = false;
const showsCredits = (m) => m.files.some((f) => !f.off && f.credits.length);
const creditsButton = () => el("button", {
  class: "with", id: "credits", disabled: hiding, onclick: guard(hideCredits),
  title: "Hides the \u201cCreated by\u201d text at the bottom left of the game, in all installed mods",
}, icon("off"), hiding ? "Removing\u2026" : "Remove credits");

async function hideCredits() {
  if (hiding) return;
  hiding = true;
  $("#credits")?.replaceWith(creditsButton());
  let text = "No installed mod shows credits.", action;
  try {
    await load(); // a mod may have been added a moment ago
    const mods = state.mods.filter(showsCredits);
    if (mods.length) {
      await api("apply", mods.map((m) => ({ mod: m.id, hide: true })));
      const last = (await api("history"))[0];
      text = "Removed the credits of " + (mods.length === 1 ? mods[0].name : mods.length + " mods") + ". Press F10 in game to load it.";
      action = { label: "Undo", run: guard(() => undo(last)) };
    }
  } finally {
    hiding = false;
    $("#credits")?.replaceWith(creditsButton());
  }
  await reload();
  toast(text, action);
}

function renderMods() {
  const search = el("input", {
    type: "search", placeholder: "Search mods", "aria-label": "Search mods", value: state.search,
    oninput: (e) => { state.search = e.target.value; fill(); },
  });
  const grid = el("div"), filters = el("div", { class: "filters" }), title = el("h2");
  // The search box stays in place while the rest is redrawn, or it would lose the cursor.
  main.replaceChildren(el("div", { class: "list" }, el("div", { class: "head" }, title, el("span", { class: "grow" }), search, el("button", { class: "with main", id: "add", onclick: guard(() => addMod()) }, icon("plus"), "Add mod")), filters, grid));

  function fill() {
    renderPane();
    const news = newsButtons(fill), shown = visible(), ids = new Set(shown.map((m) => m.id));
    title.textContent = state.cat || "Mods";
    filters.replaceChildren(
      el("span", { class: "dim" }, shown.length + (shown.length === 1 ? " mod" : " mods")),
      ...news,
      el("div", { class: "right" }, creditsButton(), checkButton(), sortMenu(fill), el("button", {
        class: "with", "aria-pressed": String(state.selecting),
        onclick: () => { state.selecting = !state.selecting; state.picked.clear(); fill(); },
      }, icon("select"), state.selecting ? "Done" : "Select")));
    for (const id of state.picked) if (!ids.has(id)) state.picked.delete(id);
    const y = main.scrollTop;
    grid.replaceChildren(shown.length ? el("div", { class: "grid" }, shown.map(card)) : el("p", { class: "empty" }, "No mods match."),
      state.selecting ? bulk(shown) : "");
    main.scrollTop = y;
  }

  function card(m) {
    const picked = state.picked.has(m.id), words = el("span", { class: "words" }, el("span", { class: "name", title: m.name }, m.name),
      el("span", { class: "state" }, el("span", { class: m.lost ? "bad" : null }, m.lost ? "Lost its bake" : m.parts.some((p) => !p.on) ? m.parts.filter((p) => p.on).length + " of " + m.parts.length + " parts on" : statusText[m.status]),
        state.sort === "added" || state.sort === "changed" ? el("span", {}, new Date(m[state.sort]).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" })) : null));
    const box = { class: "card" + (picked ? " picked" : "") + (m.active ? "" : " off"), oncontextmenu: (e) => modMenu(e, m, fill) };
    if (state.selecting) {
      return el("div", box, el("button", {
        class: "open", role: "checkbox", "aria-checked": String(picked),
        onclick: () => { if (picked) state.picked.delete(m.id); else state.picked.add(m.id); fill(); },
      }, picture(m), el("span", { class: "mark" }, icon("check")), words), el("span", { class: "switch dim" }, m.active ? "Enabled" : "Disabled"));
    }
    return el("div", box, el("button", { class: "open", onclick: guard(() => openMod(m.id)) }, picture(m), updateTag(m), words), onOff(m, fill), updateButton(m), binButton(m.name, () => removeMods([m])));
  }

  function bulk(shown) {
    const mods = shown.filter((m) => state.picked.has(m.id)), n = mods.length, none = !n;
    const run = (extra) => guard(() => review(mods.map((m) => ({ mod: m.id, ...extra })), () => {}));
    const turn = (on) => guard(async () => { try { await setActive(mods, on); } finally { fill(); } });
    return el("div", { class: "bar" }, el("strong", {}, none ? "Click mods to select them" : n + " selected"),
      n < shown.length ? el("button", { class: "quiet", onclick: () => { shown.forEach((m) => state.picked.add(m.id)); fill(); } }, "Select all")
        : el("button", { class: "quiet", onclick: () => { state.picked.clear(); fill(); } }, "Clear"),
      el("span", { class: "grow" }),
      el("button", { disabled: none, onclick: turn(true) }, "Enable"),
      el("button", { disabled: none, onclick: turn(false) }, "Disable"),
      el("span", { class: "line" }),
      el("button", { disabled: none, onclick: run({ hide: true }) }, "Hide \u201cCreated by\u201d"),
      el("button", { disabled: none, onclick: run({ bake: false }) }, "Unbake"),
      el("button", { disabled: none, class: "main", onclick: run({ bake: true }) }, "Bake"));
  }
  state.refill = fill;
  fill();
}

/* ---------- one mod ---------- */

export async function openMod(id, find) {
  if (!(await leave())) return;
  state.find = find || null;
  state.presetName = "";
  await fetchMod(id);
  visit();
  await render();
  if (find) $(".find")?.scrollIntoView({ block: "center" });
}

async function fetchMod(id) {
  state.mod = await api("mod?id=" + encodeURIComponent(id));
  state.edits = {};
  state.hide = null;
  for (const f of state.mod.mod.files) state.edits[f.rel] = { hash: f.hash, values: {}, bindings: {}, hotkeyOn: {} };
}

function changeSet(extra = {}) {
  const files = {};
  for (const [rel, e] of Object.entries(state.edits)) {
    if (Object.keys(e.values).length + Object.keys(e.bindings).length + Object.keys(e.hotkeyOn).length) files[rel] = e;
  }
  const c = { mod: state.mod.mod.id, files, ...extra };
  if (state.hide !== null) c.hide = state.hide;
  return [c];
}

function renderMod() {
  const { mod: m, presets, backups, pictures } = state.mod;
  const files = m.files.filter((f) => f.options.length || f.hotkeys.length);
  const parts = files.filter((f) => !f.off), spare = files.filter((f) => f.off);
  const redraw = () => { const y = main.scrollTop; renderMod(); main.scrollTop = y; };
  const name = (f) => (files.length > 1 ? el("p", { class: "file" }, f.rel) : null);
  const current = (f, o) => state.edits[f.rel].values[o.var] ?? o.current;

  function setValue(f, o, v) {
    const e = state.edits[f.rel].values;
    if (v === o.current) delete e[o.var]; else e[o.var] = v;
  }

  function option(f, o) {
    const v = current(f, o);
    let input;
    if (o.kind === "number") {
      input = el("input", {
        type: "text", inputmode: "decimal", value: v, "aria-label": o.label,
        onchange: (e) => {
          const x = e.target.value.trim().replace(",", ".");
          if (!/^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$/.test(x)) { toast(o.label + " needs a number.", null, true); e.target.value = v; return; }
          setValue(f, o, x); redraw();
        },
      });
    } else {
      input = segment(o.values.map((x) => [x, x]), v, (x) => { setValue(f, o, x); redraw(); }, o.label);
    }
    return el("div", { class: "row" + (o.var in state.edits[f.rel].values ? " changed" : "") }, el("span", {}, o.label), el("div", {}, input));
  }

  function options(list) {
    const look = [], menus = [];
    for (const f of list) {
      const a = f.options.filter((o) => !o.menu), b = f.options.filter((o) => o.menu);
      if (a.length) look.push(name(f), a.map((o) => option(f, o)));
      if (b.length) menus.push(name(f), b.map((o) => option(f, o)));
    }
    return [look, menus.length ? el("details", { open: menus.flat(2).some((n) => n?.classList.contains("changed")) },
      el("summary", {}, "In-game menu settings"), menus) : null];
  }

  function hotkey(f, h) {
    const e = state.edits[f.rel];
    const on = e.hotkeyOn[h.line] ?? h.on;
    const changed = h.line in e.hotkeyOn || h.bindings.some((b) => b.line in e.bindings);
    const found = state.find && state.find.file === f.rel && state.find.line === h.line;
    return el("div", { class: "hot" + (on ? "" : " off") + (changed ? " changed" : "") + (found ? " find" : "") },
      el("span", {}, h.label),
      el("div", { class: "keys" }, h.bindings.map((b) => [
        b.kind === "back" ? el("span", { class: "dim" }, "back") : null,
        el("button", {
          class: "key", title: "Change this key", "aria-label": h.label + ": " + b.label + ". Change this key",
          onclick: guard(async () => {
            const r = await recordKey(h.label, m.id);
            if (!r) return;
            if (r === b.raw) delete e.bindings[b.line]; else e.bindings[b.line] = r;
            redraw();
          }),
        }, b.line in e.bindings ? pretty(e.bindings[b.line]) : b.label),
      ])),
      el("label", { class: "check" }, el("input", {
        type: "checkbox", checked: on,
        onchange: (ev) => { if (ev.target.checked === h.on) delete e.hotkeyOn[h.line]; else e.hotkeyOn[h.line] = ev.target.checked; redraw(); },
      }), "On"));
  }

  const hotkeys = (list) => list.filter((f) => f.hotkeys.length).map((f) => [name(f), f.hotkeys.map((h) => hotkey(f, h))]);
  const credits = m.files.filter((f) => !f.off).flatMap((f) => f.credits), hidden = m.files.reduce((n, f) => n + (f.off ? 0 : f.hidden), 0);
  const edited = m.files.some((f) => f.edited);
  const save = (extra) => guard(() => review(changeSet(extra), () => {}));
  const usable = m.status !== "none";
  const leftover = parts.some((f) => f.leftoverOn.length);

  const aside = el("aside", {}, pictures.length ? el("button", { class: "look-in", title: "Look closer", "aria-label": "Look at the pictures", onclick: guard(() => viewPictures(m, pictures)) },
    picture(m), el("span", { class: "look" }, icon("look"), pictures.length > 1 ? pictures.length : null)) : picture(m),
    el("div", {}, el("strong", {}, m.category), el("p", { class: "dim" }, m.author ? "By " + m.author : "")),
    onOff(m, redraw),
    el("div", { class: "stack" },
      usable && m.status !== "baked" ? el("button", { class: "main", onclick: save({ bake: true }) }, "Bake this look") : null,
      m.status === "baked" || m.status === "partial" ? el("button", { onclick: save({ bake: false }) }, "Unbake") : null,
      el("button", { onclick: guard(() => api("open", { mod: m.id })) }, "Open folder"),
      m.url ? el("button", { onclick: guard(async () => {
        const id = /^https:\/\/gamebanana\.com\/mods\/(\d+)/.exec(m.url)?.[1];
        if (!id) await api("open", { mod: m.id, what: "page" }); else if (await leave()) await openPage(Number(id));
      }) }, "Open mod page") : null,
      isOwn(m) || hasUpdate(m) ? null : el("button", { title: again, onclick: guard(async () => { if (await leave()) await reinstall(m); }) }, "Reinstall"),
      isOwn(m) ? el("button", { title: "Replace it with a newer version from your own files", onclick: guard(async () => { if (await leave()) await addMod(m); }) }, "Add newer version") : null,
      el("button", { class: "remove", title: "Take this mod out of the mods folder. History can bring it back.", onclick: guard(async () => {
        if (!(await leave())) return;
        state.edits = {};
        state.hide = null;
        if (await removeMods([m])) history.back();
      }) }, "Remove")));

  const content = el("div", {},
    el("section", {},
      el("button", { class: "quiet back", onclick: back }, icon("back"), "Back"),
      el("h2", {}, m.name),
      el("p", { class: "dim" }, {
        baked: "Baked. Your look is locked in and the hotkeys are off.", partial: "Some parts are baked and some are not.",
        open: "Not baked. The hotkeys work in game.", none: "This mod has no options or hotkeys to change.",
      }[m.status])),
    versionNote(m),
    m.lost ? el("div", { class: "note" }, el("span", {}, "This mod's config was replaced, probably by an update, so your bake is gone."),
      el("button", { onclick: guard(() => review([{ mod: m.id, restore: true }], () => {})) }, "Put my look back")) : null,
    leftover ? el("div", { class: "note" }, el("span", {}, "The game can still load old values over this bake."),
      el("button", { onclick: save({ bake: true }) }, "Finish the bake")) : null,
    partSection(m),
    parts.some((f) => f.options.length) ? el("section", {}, el("h3", {}, "Look"),
      el("p", { class: "dim" }, "Numbers are the same steps the mod's hotkeys go through."), options(parts)) : null,
    parts.some((f) => f.hotkeys.length) ? el("section", {}, el("h3", {}, "Hotkeys"),
      el("p", { class: "dim" }, "Click a key to change it. Untick one to switch it off."), hotkeys(parts)) : null,
    credits.length || hidden ? el("section", {}, el("h3", {}, "\u201cCreated by\u201d message"),
      el("label", { class: "check" }, el("input", {
        type: "checkbox", checked: state.hide ?? !credits.length,
        onchange: (e) => { state.hide = e.target.checked === !credits.length ? null : e.target.checked; redraw(); },
      }), "Hide the green text at the bottom left"),
      credits.length ? el("p", { class: "dim" }, [...new Set(credits)].join(", ")) : null) : null,
    parts.some((f) => f.options.length) ? presetSection() : null,
    spare.length ? el("section", {}, el("details", {}, el("summary", {}, "Unused configs in this mod (" + spare.length + ")"),
      el("p", { class: "dim" }, "The game does not load these files."), options(spare), hotkeys(spare))) : null,
    edited || Object.keys(backups).length ? el("section", {}, el("h3", {}, "Go back"),
      edited ? el("div", { class: "row" }, el("span", {}, "Everything this app changed"),
        el("div", {}, el("button", { onclick: guard(() => review([{ mod: m.id, reset: true }], () => {})) }, "Undo it all"))) : null,
      Object.keys(backups).length ? el("details", {}, el("summary", {}, "Older backups made by other tools"),
        Object.entries(backups).map(([rel, list]) => list.map((b) => el("div", { class: "row" }, el("span", {}, b),
          el("div", {}, el("button", {
            onclick: guard(() => review([{ mod: m.id, files: { [rel]: { hash: m.files.find((f) => f.rel === rel).hash, from: b } } }], () => {})),
          }, "Use this backup")))))) : null) : null,
    pending() ? el("div", { class: "bar" }, el("strong", {}, "Unsaved changes"), el("span", { class: "grow" }),
      el("button", { onclick: guard(async () => { await fetchMod(m.id); redraw(); }) }, "Discard"),
      usable && m.status === "open" ? el("button", { onclick: save({}) }, "Save, keep hotkeys") : null,
      usable && m.status === "open" ? el("button", { class: "main", onclick: save({ bake: true }) }, "Save and bake")
        : el("button", { class: "main", onclick: save({}) }, "Save")) : null);

  function presetSection() {
    const values = () => Object.fromEntries(parts.filter((f) => f.options.length)
      .map((f) => [f.rel.toLowerCase(), Object.fromEntries(f.options.filter((o) => !o.menu).map((o) => [o.var, current(f, o)]))]));
    const box = el("input", { type: "text", placeholder: "Name this look", "aria-label": "Preset name", maxlength: 60, value: state.presetName,
      oninput: (e) => { state.presetName = e.target.value; } });
    const reload = async () => { state.mod.presets = (await api("mod?id=" + encodeURIComponent(m.id))).presets; redraw(); };
    return el("section", {}, el("h3", {}, "Presets"),
      presets.map((p) => el("div", { class: "row" }, el("span", {}, p.name), el("div", { class: "keys" },
        el("button", {
          onclick: () => {
            for (const f of parts) for (const o of f.options) {
              const v = p.values[f.rel.toLowerCase()]?.[o.var];
              if (v !== undefined && (o.kind === "number" || o.values.includes(v))) setValue(f, o, v);
            }
            redraw();
            toast(pending() ? "Picked \u201c" + p.name + "\u201d. Save to use it in game." : "You already have this look.");
          },
        }, "Use"),
        el("button", {
          class: "quiet", onclick: guard(async () => {
            if (await ask("Delete this preset?", "\u201c" + p.name + "\u201d will be gone. The mod itself does not change.", "Delete")) {
              await api("preset/delete", { mod: m.id, name: p.name }); await reload();
            }
          }),
        }, "Delete")))),
      el("form", {
        class: "keys", onsubmit: guard(async (e) => {
          e.preventDefault();
          if (presets.some((p) => p.name.toLowerCase() === box.value.trim().toLowerCase()) &&
            !(await ask("Replace this preset?", "There already is a preset with that name.", "Replace"))) return;
          await api("preset", { mod: m.id, preset: { name: box.value, values: values(), time: new Date().toISOString() } });
          state.presetName = "";
          await reload();
          toast("Preset saved.");
        }),
      }, box, el("button", {}, "Save this look as a preset")));
  }
  main.replaceChildren(el("div", { class: "mod" }, aside, content));
}

/* ---------- hotkey recorder ---------- */

const codes = {
  ArrowLeft: "VK_LEFT", ArrowRight: "VK_RIGHT", ArrowUp: "VK_UP", ArrowDown: "VK_DOWN", Enter: "VK_RETURN", NumpadEnter: "VK_RETURN",
  Space: "VK_SPACE", Backspace: "VK_BACK", Tab: "VK_TAB", Delete: "VK_DELETE", Insert: "VK_INSERT", Home: "VK_HOME", End: "VK_END",
  PageUp: "VK_PRIOR", PageDown: "VK_NEXT", CapsLock: "VK_CAPITAL", Pause: "VK_PAUSE", ScrollLock: "VK_SCROLL",
  Semicolon: "VK_OEM_1", Slash: "VK_OEM_2", Backquote: "VK_OEM_3", BracketLeft: "VK_OEM_4", Backslash: "VK_OEM_5", BracketRight: "VK_OEM_6",
  Quote: "VK_OEM_7", Comma: "VK_OEM_COMMA", Period: "VK_OEM_PERIOD", Minus: "VK_OEM_MINUS", Equal: "VK_OEM_PLUS",
  NumpadMultiply: "VK_MULTIPLY", NumpadAdd: "VK_ADD", NumpadSubtract: "VK_SUBTRACT", NumpadDecimal: "VK_DECIMAL", NumpadDivide: "VK_DIVIDE",
};
const signs = {
  LEFT: "\u2190", RIGHT: "\u2192", UP: "\u2191", DOWN: "\u2193", RETURN: "Enter", BACK: "Backspace", PRIOR: "Page Up", NEXT: "Page Down",
  OEM_1: ";", OEM_2: "/", OEM_3: "`", OEM_4: "[", OEM_5: "\\", OEM_6: "]", OEM_7: "'", OEM_COMMA: ",", OEM_PERIOD: ".", OEM_MINUS: "-", OEM_PLUS: "=",
  MULTIPLY: "Num *", ADD: "Num +", SUBTRACT: "Num -", DECIMAL: "Num .", DIVIDE: "Num /", CTRL: "Ctrl", ALT: "Alt", SHIFT: "Shift",
};
function pretty(raw) {
  return raw.split(/\s+/).filter((t) => !/^no_/i.test(t)).map((t) => {
    const u = t.toUpperCase().replace(/^VK_/, "");
    if (signs[u]) return signs[u];
    if (u.startsWith("NUMPAD")) return "Num " + u.slice(6);
    return u.length > 1 && !/^F\d+$/.test(u) ? u[0] + u.slice(1).toLowerCase() : u;
  }).join(" + ");
}
function fromEvent(e) {
  let k = codes[e.code];
  if (!k) {
    const x = /^(?:Key([A-Z])|Digit(\d)|Numpad(\d)|(F\d{1,2}))$/.exec(e.code);
    if (!x) return null;
    k = x[1] || x[2] || (x[3] ? "VK_NUMPAD" + x[3] : "VK_" + x[4]);
  }
  const mods = { ctrl: e.ctrlKey, alt: e.altKey, shift: e.shiftKey };
  if (!e.ctrlKey && !e.altKey && !e.shiftKey) return "no_modifiers " + k;
  const names = Object.keys(mods);
  return [...names.filter((n) => mods[n]), ...names.filter((n) => !mods[n]).map((n) => "no_" + n), k].join(" ");
}

function recordKey(label, mod) {
  return new Promise((done) => {
    let combo = "", run = 0;
    const box = el("div", { class: "press", tabindex: 0, role: "button", "aria-label": "Press the new hotkey" }, "Press the new hotkey");
    const info = el("div", { role: "status" });
    const free = el("div", { class: "keys" });
    const ok = el("button", { class: "main", disabled: true, onclick: () => finish(combo) }, "Use this key");
    const pick = async (raw) => {
      combo = raw;
      box.textContent = pretty(raw);
      const mine = ++run;
      try {
        const r = await api("keys?mod=" + encodeURIComponent(mod) + "&combo=" + encodeURIComponent(raw));
        if (mine !== run) return;
        info.replaceChildren(r.clashes.length
          ? el("p", { class: "bad" }, "Already used by " + r.clashes.slice(0, 5).join(", ") + (r.clashes.length > 5 ? " and " + (r.clashes.length - 5) + " more" : "") + ". You can still use it.")
          : el("p", { class: "good" }, "This key is free."));
        ok.disabled = false;
      } catch (e) { if (mine === run) { info.replaceChildren(el("p", { class: "bad" }, e.message)); ok.disabled = true; } }
    };
    box.addEventListener("keydown", (e) => {
      if (e.code === "Escape" || (e.code === "Tab" && !e.ctrlKey && !e.altKey)) return;
      e.preventDefault(); e.stopPropagation();
      const raw = fromEvent(e);
      if (raw) pick(raw);
    });
    const finish = show(true, "New key for " + label, [box, info, el("p", { class: "dim gap" }, "Free keys:"), free],
      (close) => [el("button", { onclick: () => close(null) }, "Cancel"), ok], done);
    box.focus();
    api("keys").then((r) => free.replaceChildren(...(r.free || []).map((k) => el("button", { class: "key", onclick: () => { pick(k); box.focus(); } }, pretty(k))))).catch(() => {});
  });
}

/* ---------- dialogs ---------- */

export function show(small, title, body, footer, done) {
  let result = null;
  const close = (v) => { result = v; dialog.close(); };
  dialog.className = small ? "small" : "";
  dialog.replaceChildren(el("header", {}, el("h2", { id: "dt" }, title)), el("div", { class: "body" }, body), el("footer", {}, footer(close)));
  dialog.setAttribute("aria-labelledby", "dt");
  dialog.onclose = () => { dialog.replaceChildren(); done(result); };
  dialog.showModal();
  return close;
}
export const ask = (title, text, yes) => new Promise((done) =>
  show(true, title, el("p", {}, text), (close) => [el("button", { onclick: () => close(false) }, "Cancel"),
    el("button", { class: "main", onclick: () => close(true) }, yes)], (v) => done(Boolean(v))));

// Shows what a change does to the files and saves it after a yes.
async function review(changes, after) {
  const plan = await api("preview", changes);
  if (!plan.files.length) { toast("Nothing to change. " + (changes.length > 1 ? "These mods are" : "This mod is") + " already like that."); return; }
  const one = plan.files.length === 1;
  const body = [
    el("p", { class: "dim" }, "A copy of " + (one ? "the file" : "every file") + " is kept, so you can undo this at any time."),
    plan.files.map((f) => el("div", {},
      el("p", { class: "file" }, f.name + ", " + f.file),
      f.notes.map((n) => el("p", {}, n)),
      el("details", { open: one }, el("summary", {}, "Changed lines"),
        el("div", { class: "diff" }, f.diff.map((d) => el("div", { class: d.op === "+" ? "add" : d.op === "-" ? "del" : "dim" }, d.op + " " + d.text)))))),
  ];
  const yes = await new Promise((done) => show(false, "Save these changes?", body, (close) => [
    el("button", { onclick: () => close(false) }, "Cancel"),
    el("button", { class: "main", onclick: () => close(true) }, one ? "Save" : "Save " + plan.files.length + " files")], done));
  if (!yes) return;
  await api("apply", changes);
  after();
  await reload();
  const last = (await api("history"))[0];
  toast("Saved. Press F10 in game to load it.", { label: "Undo", run: guard(() => undo(last)) });
}

export async function reload() {
  const id = state.mod?.mod.id, find = state.find;
  await load();
  if (id) { await fetchMod(id); state.find = find; }
  const y = main.scrollTop;
  await render();
  main.scrollTop = y;
}

export const binButton = (name, run) => el("button", {
  class: "bin", title: "Remove. History can bring it back.", "aria-label": "Remove " + name, onclick: guard(run),
}, icon("bin"));

// Takes mods out of the mods folder. They are kept, so this needs no question, only a way back.
export async function removeMods(mods) {
  const gone = [];
  let problem;
  for (const m of mods) try { gone.push(await api("remove", { mod: m.id })); } catch (e) { problem = e; }
  await load();
  refreshBadges();
  if (state.view === "mods" && !state.mod) state.refill(); else renderPane();
  if (problem) throw problem;
  toast((mods.length === 1 ? mods[0].name + " is" : mods.length + " mods are") + " removed." + (mods.some((m) => m.active) ? " Press F10 in game." : ""), {
    label: "Undo", run: guard(async () => {
      try { for (const e of gone) await api("undo", { id: e.id }); } finally {
        await load();
        refreshBadges();
        if (state.view === "browse") renderPane(); else if (!state.mod) await render();
      }
      toast((mods.length === 1 ? mods[0].name + " is" : mods.length + " mods are") + " back.");
    }),
  });
  return true;
}

async function undo(entry, force = false) {
  try {
    await api("undo", { id: entry.id, force });
  } catch (e) {
    if (!e.changed) throw e;
    if (await ask("Go back anyway?", "The file was changed again after this. Going back also drops those later changes. You can undo that too.", "Go back")) return undo(entry, true);
    return;
  }
  await reload();
  toast("Undone. Press F10 in game to load it.");
}

/* ---------- conflicts ---------- */

function renderConflicts() {
  const high = state.conflicts.filter((c) => c.severity === "high"), low = state.conflicts.filter((c) => c.severity !== "high");
  const issue = (c) => el("div", { class: "issue" }, el("h3", {}, c.title), el("p", { class: "dim" }, c.detail),
    c.kind === "lost" || c.kind === "leftover"
      ? el("div", { class: "actions" },
        el("button", { class: "main", onclick: guard(() => review([c.kind === "lost" ? { mod: c.parties[0].mod, restore: true } : { mod: c.parties[0].mod, bake: true }], () => {})) },
          c.kind === "lost" ? "Put my look back" : "Finish the bake"),
        el("button", { onclick: guard(() => openMod(c.parties[0].mod)) }, "Open mod"))
      : el("ul", {}, c.parties.map((p) => el("li", {}, el("span", {}, p.name, p.what ? el("span", { class: "dim" }, "  " + p.what + (p.hotkey ? ", " + p.hotkey : "")) : null,
        p.always ? el("span", { class: "tag" }, "always on") : null),
        el("span", { class: "keys" },
          c.kind === "part" && p.part ? el("button", { onclick: guard(() => setPart(p.mod, p.part, false, p.partName)) }, "Only switch off " + p.partName) : null,
          c.kind === "part" ? el("button", { onclick: guard(async () => { await setActive(state.mods.filter((m) => m.id === p.mod), false); await render(); }) }, "Disable") : null,
          el("button", { onclick: guard(() => openMod(p.mod, p)) }, p.what ? "Change key" : "Open mod"))))),
    c.items.length ? el("details", {}, el("summary", {}, "Details (" + c.items.length + ")"), el("div", { class: "items" }, c.items.map((i) => el("div", {}, i)))) : null);
  main.replaceChildren(el("div", { class: "page" }, el("h2", {}, "Conflicts"),
    el("p", { class: "dim" }, "Checked between the mods that are enabled. Hotkeys that are switched off or baked do not count."),
    !high.length && !low.length ? el("p", { class: "empty" }, "No conflicts found.") : null,
    high.length ? [el("h3", { class: "group" }, "Fix these"), high.map(issue)] : null,
    low.length ? el("details", { open: !high.length && low.length < 4 }, el("summary", { class: "group" }, "Usually fine (" + low.length + ")"), low.map(issue)) : null));
}

/* ---------- history ---------- */

async function renderHistory() {
  const list = await api("history");
  const parts = (h) => (h.swap ? [h.swap.in && "In: " + h.swap.in, h.swap.out && "Out: " + h.swap.out + " (kept)"].filter(Boolean) : h.files.map((f) => f.path));
  main.replaceChildren(el("div", { class: "page" }, el("h2", {}, "History"),
    el("p", { class: "dim" }, "Every save, newest first. Undoing puts the files back exactly as they were."),
    list.length ? list.map((h) => el("div", { class: "issue" },
      el("h3", {}, h.title), el("p", { class: "dim" }, new Date(h.time).toLocaleString() + (h.undone ? ", undone" : "")),
      el("details", {}, el("summary", {}, h.swap ? "Whole mod" : h.files.length === 1 ? "1 file" : h.files.length + " files"),
        el("div", { class: "items" }, parts(h).map((p) => el("div", {}, p)))),
      h.undone ? null : el("div", { class: "actions" }, el("button", { onclick: guard(() => undo(h)) }, "Undo"))))
      : el("p", { class: "empty" }, "Nothing saved yet. Your changes will show up here.")));
}

/* ---------- settings ---------- */

function downloadSettings(s) {
  const count = el("select", { "aria-label": "Max connections", disabled: Boolean(s.oneConnection), onchange: guard(() => api("connections", { count: Number(count.value) })) },
    [1, 2, 3, 4, 5, 6, 7, 8].map((n) => el("option", { value: String(n), selected: n === (s.connections || 4) }, String(n))));
  return el("div", { class: "setting" }, el("h3", {}, "Downloads"),
    el("label", { class: "check" }, el("input", {
      type: "checkbox", checked: !s.oneConnection,
      onchange: guard(async (e) => { const on = e.target.checked; await api("connections", { fast: on }); count.disabled = !on; }),
    }), "Fast download"),
    el("p", { class: "dim" }, "Uses several connections for each file. GameBanana sends only a little per second over one."),
    el("label", { class: "check" }, "Max connections", count));
}

async function renderSettings() {
  const [{ settings, dataDir }, kept, loader] = await Promise.all([api("settings"), api("kept"), loaderSettings()]);
  const dir = el("input", { type: "text", value: settings.modsDir, "aria-label": "Mods folder", placeholder: "Paste the path of your mod manager or Mods folder" });
  main.replaceChildren(el("div", { class: "page" }, el("h2", {}, "Settings"), loader,
    el("form", {
      class: "setting", onsubmit: guard(async (e) => {
        e.preventDefault(); await api("folder", { dir: dir.value }); await load(); state.view = "mods"; await render();
        toast("Found " + state.mods.length + " mods.");
      }),
    }, el("h3", {}, "Mods folder"), el("div", { class: "line" }, dir, el("button", { class: "main" }, "Use this folder")),
      el("p", { class: "dim" }, "The app only changes .ini files inside this folder. Enabling or disabling a mod renames its folder, the same way FlairX does it.")),
    downloadSettings(settings),
    el("div", { class: "setting" }, el("h3", {}, "Pictures"), el("label", { class: "check" }, el("input", {
      type: "checkbox", checked: settings.blurNsfw,
      onchange: guard(async (e) => { await api("blur", { on: e.target.checked }); state.blur = e.target.checked; }),
    }), "Blur pictures of mods marked NSFW")),
    el("div", { class: "setting" }, el("h3", {}, "Backups and presets"), el("p", { class: "dim" }, dataDir),
      el("div", {}, el("button", { onclick: guard(() => api("open", { what: "data" })) }, "Open folder"))),
    el("div", { class: "setting" }, el("h3", {}, "Removed mods and old versions"),
      el("p", { class: "dim" }, kept.count ? kept.count + (kept.count === 1 ? " folder, " : " folders, ") + size(kept.size) + ". They stay here so History can bring them back. If you need the space, delete folders there yourself; History cannot bring those back."
        : "None yet. Mods you remove or update are kept, so History can bring them back."),
      kept.count ? el("div", {}, el("button", { onclick: guard(() => api("open", { what: "kept" })) }, "Open folder")) : null)));
}

/* ---------- start ---------- */

for (const b of document.querySelectorAll("[data-view]")) b.addEventListener("click", guard(() => go(b.dataset.view, b.dataset.view === "mods" ? "" : undefined)));
for (const i of document.querySelectorAll("[data-icon]")) i.replaceWith(icon(i.dataset.icon));
main.addEventListener("scroll", () => { if (state.view === "mods" && !state.mod) state.listY = main.scrollTop; });
window.addEventListener("beforeunload", (e) => { if (state.mod && pending()) e.preventDefault(); });
document.addEventListener("contextmenu", (e) => { if (!e.target.closest("input, .diff")) e.preventDefault(); });
history.replaceState(place(), "");
guard(async () => { await load(); await render(); watch(); checkAtStart(); })();
