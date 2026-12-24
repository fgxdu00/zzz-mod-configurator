// Finds mods on GameBanana and installs them.
import { $, main, dialog, el, icon, api, mentioned } from "./ui.js";
import { isOld, learn, modID, previewHint, updatePreviews, updates } from "./updates.js";
import { brokenNote, brokenPage, bug } from "./broken.js";
import { star } from "./favorites.js";
import { inGame } from "./play.js";
import { view } from "./viewer.js";
import { ask, removeHint, state, toast, checkParts, binButton, guard, show, visit, load, openMod, pending, onOff, reload, removeMods, setActive, go, render, renderPane, dropMenu, sinceText } from "./app.js";

const sortNames = {
  updated: "Recently updated", new: "Newest", downloads: "Most downloaded", likes: "Most liked", views: "Most viewed",
};
const b = {
  cats: null, cat: 0, member: null, mine: false, search: "", sort: "updated", adult: "", missing: false, enableNew: false,
  who: 0, // a character, inside a category of another kind such as UI
  mod: null, picture: 0, updates: 0,
};
const lists = new Map(); // the last few lists with their cards, so going back is instant
let list = null, timer;

const compact = new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 });
const plural = (n, word) => compact.format(n) + " " + word + (n === 1 ? "" : "s");
export const size = (n) => (n >= 1e9 ? (n / 1e9).toFixed(2) + " GB" : n >= 1e6 ? (n / 1e6).toFixed(n < 1e7 ? 1 : 0) + " MB" : Math.max(1, Math.round(n / 1e3)) + " KB");
const web = (url) => guard(() => api("web", { url }));

export function applySettings(s) {
  b.sort = sortNames[s.browseSort] ? s.browseSort : "updated";
  if (b.adult !== "only") b.adult = s.hideAdult ? "hide" : "";
  b.enableNew = Boolean(s.enableNew);
}
export const place = () => ({ id: b.mod?.id || 0, cat: b.cat, who: b.who, member: b.member, mine: b.mine });

/* ---------- which mods are installed ---------- */

export const installed = (id) => state.mods.filter((m) => modID(m.url) === id);
const busy = new Map(); // mods that are being installed now, and whether as an update
function standing(c) {
  if (busy.has(c.id)) return "busy";
  const mine = installed(c.id);
  return !mine.length ? "" : mine.some((m) => isOld(m, c)) ? "update" : "installed";
}

/* ---------- lists ---------- */

const key = () => JSON.stringify([b.cat, b.member?.id, b.mine, b.mine ? "" : b.search.trim(), b.sort, b.adult, b.missing, b.who]);

function openList(fresh) {
  const k = key();
  list = fresh ? null : lists.get(k);
  if (fresh) lists.clear();
  if (list) { lists.delete(k); lists.set(k, list); return; }
  const grid = el("div", { class: "grid wide" }), end = el("div", { class: "end" });
  list = { key: k, grid, end, node: el("div", {}, grid, end), y: 0, page: 0, more: true, busy: false, ids: new Set(), cards: [], total: 0 };
  lists.set(k, list);
  if (lists.size > 8) lists.delete(lists.keys().next().value);
  more(list, fresh);
}

const watcher = new IntersectionObserver((es) => { if (es.some((e) => e.isIntersecting) && list && !list.failed) more(list); }, { root: main, rootMargin: "1800px" });

async function more(l, fresh) {
  if (l.busy || !l.more) return;
  l.busy = true;
  l.failed = false;
  l.end.replaceChildren(...(l.page ? [] : [el("div", { class: "grid wide" }, Array.from({ length: 12 }, () => el("div", { class: "card ghost" }, el("span", { class: "pic" }))))]));
  try {
    let page;
    const [cat, member, , q, sort, adult, missing, who] = JSON.parse(l.key);
    if (b.mine && l.key === key()) {
      const mods = await api("gb/installed");
      learn(mods);
      const rank = { update: 0, busy: 0, installed: 1, "": 2 };
      mods.sort((x, y) => rank[standing(x)] - rank[standing(y)] || y.updated - x.updated);
      page = { mods, total: mods.length, more: false };
      renderPane();
    } else {
      const p = new URLSearchParams({ page: l.page + 1, sort });
      if (cat) p.set("cat", cat);
      if (member) p.set("member", member);
      if (q) p.set("q", q);
      if (who) p.set("who", who);
      if (fresh) p.set("fresh", 1);
      page = await api("gb/list?" + p);
    }
    l.page++;
    l.more = page.more;
    l.total = page.total;
    // New mods push others to the next page, so the same mod can come twice.
    if (page.similar && page.mods.length) l.grid.before(el("p", { class: "dim similar" }, "Nothing has this in its name. These are similar:"));
    const cards = page.mods.filter((c) => !l.ids.has(c.id) && (b.mine || (adult === "hide" ? !c.adult : adult === "only" ? c.adult : true) && !(missing && installed(c.id).length)));
    for (const c of cards) l.ids.add(c.id);
    l.cards.push(...cards);
    l.grid.append(...cards.map(card));
    l.end.replaceChildren(l.more ? "" : el("p", { class: "empty" }, l.cards.length ? "" : b.mine
      ? "None of your mods has a GameBanana page saved with it. Mods you install here will show up." : "No mods match."));
  } catch (e) {
    l.failed = true;
    l.end.replaceChildren(problem(e, () => more(l)));
  } finally {
    l.busy = false;
    if (list === l) { count(); watcher.unobserve(l.end); if (l.more) watcher.observe(l.end); }
  }
}

const problem = (e, again) => el("div", { class: "empty" }, el("p", {}, e.message), el("button", { onclick: again }, "Try again"));

function image(src, adult, extra = "") {
  return el("img", {
    class: "pic" + (adult && state.blur ? " blur" : "") + extra, src, alt: "", loading: "lazy", decoding: "async",
    onload: (e) => e.target.classList.add("in"), onerror: (e) => e.target.classList.add("none"),
  });
}

function badge(c) {
  const s = standing(c);
  if (s !== "update" && brokenPage(c.id)) return el("span", { class: "tagged broken", title: "You marked it as broken" }, "Broken");
  return s && s !== "busy" ? el("span", { class: "tagged " + s }, s === "update" ? "Update available" : "Installed") : null;
}

// What a card shows about the installed mod. The card is made again when this changes.
const stamp = (c) => standing(c) + (installed(c.id).some((m) => m.active) ? "+" : "") + (brokenPage(c.id) ? "!" : "");

// Switches the installed mod on or off. If it is there several times, it asks which one to switch on.
function toggle(c) {
  const mods = installed(c.id), on = mods.some((m) => m.active);
  if (!mods.length || standing(c) === "busy") return null;
  return el("button", {
    class: "switch", role: "switch", "aria-checked": String(on), "aria-label": c.name + " enabled", title: on ? "Enabled. Click to disable" : "Disabled. Click to enable",
    onclick: guard(async (e) => {
      const some = on ? mods.filter((m) => m.active) : await which(mods, "Enable " + c.name, "Enable", mods.slice(0, 1));
      if (!some?.length) return;
      const t = e.target.closest("button");
      t.disabled = true;
      t.setAttribute("aria-checked", String(!on));
      try { await setActive(some, !on); } finally { t.disabled = false; t.setAttribute("aria-checked", String(on)); refreshBadges(); }
    }),
  }, el("span", { class: "track" }));
}

export function card(c) {
  let ahead;
  const s = standing(c), mine = installed(c.id);
  return el("div", {
    class: "card gb", "data-id": c.id, "data-s": stamp(c),
    onpointerenter: () => { ahead = setTimeout(() => api("gb/mod?id=" + c.id).catch(() => {}), 160); }, // ready before the click
    onpointerleave: () => clearTimeout(ahead),
  },
    el("button", { class: "open", onclick: guard(() => (state.view === "favorites" && installed(c.id).length ? openMod(installed(c.id)[0].id) : openPage(c.id, c))) },
      el("span", { class: "clip" }, c.image ? image(c.image, c.adult) : el("span", { class: "pic" }), badge(c)),
      el("span", { class: "words" }, el("span", { class: "name", title: c.name }, c.name),
        el("span", { class: "state" }, el("span", { class: "cut" }, c.author), el("span", {}, c.updated ? sinceText(b.sort === "new" ? c.added : c.updated) : "")))),
    star(c),
    el("div", { class: "foot" },
      el("span", { class: "dim", title: c.likes + " likes" }, icon("like"), compact.format(c.likes || 0)),
      mine.length ? toggle(c) : c.downloads ? el("span", { class: "dim", title: c.downloads + " downloads" }, icon("download"), compact.format(c.downloads))
        : el("span", { class: "dim", title: c.views + " views" }, icon("eye"), compact.format(c.views || 0)),
      s === "update" ? binButton(c.name, () => removeInstalled(c)) : null, action(c)));
}

// Install, Update or Remove, whichever fits the mod now.
function action(c, extra = "") {
  const s = standing(c), text = { busy: busy.get(c.id) ? "Updating\u2026" : "Installing\u2026", update: "Update", installed: "Remove", "": "Install" }[s];
  return el("button", {
    class: (extra + (s === "installed" ? " remove" : extra ? " main" : "")).trim() || null, disabled: s === "busy", "aria-label": extra ? null : text + " " + c.name,
    title: s === "installed" ? removeHint() : null,
    onclick: guard(() => (s === "installed" ? removeInstalled(c) : startInstall(c.id, 0, c))),
  }, text);
}

// Asks which copies of a mod are meant, if there are several.
async function which(mods, title, verb, ticked = mods) {
  if (mods.length < 2) return mods;
  const pick = new Set(ticked);
  let ok;
  const body = el("fieldset", {}, el("legend", {}, "Which ones?"), mods.map((m) => el("label", { class: "choice" }, el("input", {
    type: "checkbox", checked: pick.has(m), onchange: (e) => { if (e.target.checked) pick.add(m); else pick.delete(m); ok.disabled = !pick.size; },
  }), el("span", {}, m.category + " / " + m.name, el("span", { class: "dim" }, m.active ? "enabled" : "disabled")))));
  const yes = await new Promise((done) => show(true, title, body, (close) => [
    el("button", { onclick: () => close(false) }, "Cancel"), ok = el("button", { class: "main", autofocus: true, onclick: () => close(true) }, verb)], done));
  return yes ? [...pick] : null;
}

async function removeInstalled(c) {
  const mods = await which(installed(c.id), "Remove " + c.name, "Remove");
  if (mods?.length) await removeMods(mods);
}

// Installing changes only the badges, so the cards stay where they are.
export function refreshBadges() {
  for (const [k, l] of lists) {
    if (l !== list && JSON.parse(k)[2]) { lists.delete(k); continue; } // the list of installed mods is made again
    l.cards.forEach((c, i) => {
      const old = l.grid.children[i], s = stamp(c);
      if (old && old.dataset.s !== s) {
        const had = old.contains(document.activeElement), n = card(c);
        old.replaceWith(n);
        if (had) (n.querySelector(".foot button:enabled") || n.querySelector(".open")).focus({ preventScroll: true });
      }
    });
  }
  if (b.mod && state.view === "browse") aside();
  if (state.view === "favorites" && !state.mod) state.refill?.();
}

function count() {
  const n = $("#count");
  if (!n || !list) return;
  n.textContent = !list.page ? "" : (b.adult || b.missing) && !b.mine ? list.cards.length + " shown" : list.total ? new Intl.NumberFormat("en").format(list.total) + (list.total === 1 ? " mod" : " mods") : "";
}

/* ---------- the page with the list ---------- */

export async function renderBrowse() {
  if (b.mod) { renderPage(); return; }
  const search = el("input", {
    type: "search", placeholder: "Search GameBanana", "aria-label": "Search GameBanana", value: b.search, spellcheck: "false",
    oninput: (e) => { clearTimeout(timer); timer = setTimeout(() => find(e.target.value), 350); },
    onkeydown: (e) => { if (e.key === "Enter") { clearTimeout(timer); find(e.target.value); } },
  });
  const find = guard(async (text) => {
    const id = modID(text.trim());
    if (id) { search.value = b.search; await openPage(id); return; }
    if (text.trim() === b.search.trim() && !b.mine) return;
    b.search = text;
    b.mine = false;
    renderPane();
    fill(true);
  });
  const title = el("h2"), filters = el("div", { class: "filters" }), body = el("div");
  main.replaceChildren(el("div", { class: "list" }, el("div", { class: "head" }, title, el("span", { class: "dim", id: "count" }), el("span", { class: "grow" }), search), filters, body));

  function fill(top, fresh) {
    if (list && body.contains(list.node)) list.y = main.scrollTop;
    openList(fresh);
    title.textContent = b.mine ? "Installed from GameBanana" : b.member ? "Mods by " + b.member.name : b.who ? name(b.cat) + ": " + name(b.who) : name(b.cat) || "Browse mods";
    filters.replaceChildren(
      ...(b.mine ? [] : [kindMenu(), whoMenu(), showMenu(() => fill(true))]),
      b.member ? el("button", { class: "quiet", onclick: guard(() => goBrowse({ cat: b.cat, who: b.who })) }, "Show all authors") : "",
      el("div", { class: "right" },
        el("button", { class: "with only", title: "Look for new mods now", "aria-label": "Refresh", onclick: () => fill(true, true) }, icon("refresh")),
        b.mine ? null : dropMenu("sort", "Sort: ", sortNames[b.sort], [Object.entries(sortNames).map(([k, text]) => [text, k === b.sort, guard(async () => {
          b.sort = k; fill(true); focusMenu("sort"); await api("browse", { sort: k });
        })])])));
    body.replaceChildren(list.node);
    count();
    watcher.disconnect();
    if (list.more) watcher.observe(list.end);
    main.scrollTop = top ? 0 : list.y;
  }
  b.refill = fill;
  fill();
}

/* ---------- filters ---------- */

const focusMenu = (which) => $("[data-menu=" + which + "] > button")?.focus();
// The category with all characters is by far the biggest one.
const skins = () => (b.cats || []).reduce((x, c) => (c.count > (x?.count || 0) ? c : x), null);
const inside = (c, id) => Boolean(c) && all([c]).some((k) => k.id === id);
const kinds = () => (b.cats || []).flatMap((c) => [c, ...(c.kids.length > 3 ? [] : c.kids)]).filter((c) => c.count);
const kind = () => (kinds().find((c) => c.id === b.cat) || (b.cats || []).find((c) => inside(c, b.cat)))?.id || 0;
const who = () => b.who || (b.cat !== skins()?.id && inside(skins(), b.cat) ? b.cat : 0);

function kindMenu() {
  const now = kind(), set = (id) => guard(async () => {
    const w = who();
    await goBrowse(!id ? { member: b.member } : id === skins().id ? { cat: w || id, member: b.member } : { cat: id, who: w, member: b.member });
    focusMenu("kind");
  });
  return dropMenu("mods", "Kind: ", now ? name(now) : "All", [[["All", !now, set(0)]], [...kinds()].sort((x, y) => y.count - x.count).map((c) => [c.name, c.id === now, set(c.id)])]);
}

// A character has a category of its own for skins. For UI and other mods, the names tell.
function whoMenu() {
  const now = who(), k = kind(), skin = !k || k === skins()?.id, set = (id) => guard(async () => {
    await goBrowse(skin ? { cat: id || k, member: b.member } : { cat: b.cat, who: id, member: b.member });
    focusMenu("character");
  });
  const list = all(skins()?.kids || []).filter((c) => c.count).sort((x, y) => x.name.localeCompare(y.name));
  return dropMenu("", "Character: ", now ? name(now) : "All", [[["All", !now, set(0)]], list.map((c) => [c.name, c.id === now, set(c.id)])], "Find a character");
}

function showMenu(fill) {
  const set = (change) => guard(async () => { Object.assign(b, change); fill(); focusMenu("show"); if ("adult" in change) await api("browse", { hideAdult: b.adult === "hide" }); });
  const title = b.adult && b.missing ? "2 filters" : b.missing ? "Not installed" : { "": "Everything", hide: "No adult mods", only: "Only adult mods" }[b.adult];
  return dropMenu("eye", "Show: ", title, [
    [["Adult mods too", !b.adult, set({ adult: "" })], ["No adult mods", b.adult === "hide", set({ adult: "hide" })], ["Only adult mods", b.adult === "only", set({ adult: "only" })]],
    [["Installed mods too", !b.missing, set({ missing: false })], ["Only mods I do not have", b.missing, set({ missing: true })]]]);
}

main.addEventListener("scroll", () => { if (state.view === "browse" && !b.mod && list && main.contains(list.node)) list.y = main.scrollTop; }, { passive: true });

/* ---------- categories in the left pane ---------- */

const all = (cs) => cs.flatMap((c) => [c, ...all(c.kids)]);
const name = (id) => (id && b.cats && all(b.cats).find((c) => c.id === id)?.name) || "";

export function paneItems() {
  if (!b.cats) { loadCats(); }
  const item = (text, on, run, shape, n) => el("button", { "aria-current": on && !b.mod ? "page" : null, onclick: guard(run) }, shape, el("span", { class: "cat" }, text), n ? el("span", { class: "dim" }, n) : null);
  const pic = (c) => (c.icon ? el("img", { class: "face", src: c.icon, alt: "", loading: "lazy", onerror: (e) => { e.target.style.visibility = "hidden"; } }) : el("span", { class: "face" }));
  const one = (c) => item(c.name, !b.mine && !b.member && b.cat === c.id, () => goBrowse({ cat: c.id }), pic(c), c.count ? compact.format(c.count) : null);
  const cats = [...(b.cats || [])].sort((x, y) => y.count - x.count);
  return [
    item("All mods", !b.mine && !b.member && !b.cat, () => goBrowse({ cat: 0 }), icon("mods")),
    item("Installed", b.mine, () => goBrowse({ mine: true }), icon("check"), updates().length ? plural(updates().length, "update") : null),
    ...cats.map((c) => (c.kids.length
      ? el("details", { class: "tree", open: closed.has(c.id) ? null : true, ontoggle: (e) => { if (e.target.open) closed.delete(c.id); else closed.add(c.id); } },
        el("summary", {}, c.name), one({ ...c, name: "All of " + c.name, icon: "" }), all(c.kids).filter((k) => k.count).sort((x, y) => x.name.localeCompare(y.name)).map(one))
      : one(c))),
  ];
}
// The small picture of a character, in a column of its own. For any other folder it stays empty.
export function face(folder) {
  if (!b.cats) loadCats();
  const c = all(skins()?.kids || []).find((x) => x.icon && x.name.toLowerCase() === folder.toLowerCase());
  return c ? el("img", { class: "face", src: c.icon, alt: "", onerror: (e) => { e.target.style.visibility = "hidden"; } }) : el("span", { class: "face" });
}
const closed = new Set();
let asking = false;
async function loadCats() {
  if (asking) return;
  asking = true;
  try { b.cats = await api("gb/categories"); const most = Math.max(...b.cats.map((c) => c.count)); for (const c of b.cats) if (c.count < most) closed.add(c.id); renderPane(); if (state.view === "browse") { if (!b.mod && !dialog.open && $("[data-menu=kind]")) b.refill?.(); } } catch { setTimeout(() => { asking = false; loadCats(); }, 15000); return; }
  asking = false;
}

export async function goBrowse({ cat = 0, who = 0, member = null, mine = false }) {
  const same = state.view === "browse" && !b.mod && b.cat === cat && b.who === who && b.member?.id === member?.id && b.mine === mine;
  if (same) { main.scrollTop = 0; return; }
  if (mine || member && member.id !== b.member?.id) b.search = "";
  Object.assign(b, { cat, who, member, mine, mod: null });
  visit();
  await render();
}

// Shows the mods for the character that a text mentions, or for another character folder.
export async function findFor(text, category) {
  b.cats ||= await api("gb/categories");
  const list = all(skins()?.kids || []), hit = mentioned(text, list.map((c) => c.name));
  const c = list.find((x) => x.name === hit) || list.find((x) => x.name === category);
  state.mod = null;
  state.view = "browse";
  b.mod = { id: -1 }; // so this counts as a new page
  b.search = "";
  await goBrowse({ cat: c?.id || 0 });
}

// Puts back what a step in the window's history showed.
export function restore(to) {
  Object.assign(b, { cat: to.cat, who: to.who || 0, member: to.member, mine: to.mine });
  if (to.id !== (b.mod?.id || 0)) b.mod = to.id ? { id: to.id } : null;
}
export function closePage() { b.mod = null; }

/* ---------- one mod ---------- */

export async function openPage(id, known) {
  if (state.view === "browse" && b.mod?.id === id) return;
  state.view = "browse";
  state.mod = null;
  b.mod = { id, known };
  visit();
  await render();
}

// The app keeps answers for a few minutes. If the list knows of a newer version, it asks again.
async function details(id, known) {
  const m = await api("gb/mod?id=" + id);
  return known && known.updated > m.updated ? api("gb/mod?fresh=1&id=" + id) : m;
}

async function renderPage() {
  const page = b.mod;
  b.picture = 0;
  main.scrollTop = 0;
  const back = el("button", { class: "quiet back", onclick: () => history.back() }, icon("back"), "Back");
  const frame = (title, body, side) => main.replaceChildren(el("div", { class: "gbmod" }, el("div", { class: "top" }, back, el("h2", {}, title)), body, side));
  if (!page.data) {
    frame(page.known?.name || "Loading\u2026", el("div", { class: "content" }, el("div", { class: "stage ghost" }, page.known?.image ? image(page.known.image, page.known.adult) : null)), el("aside", { id: "side" }));
    try { page.data = await details(page.id, page.known); } catch (e) {
      if (b.mod !== page || state.view !== "browse") return;
      frame(page.known?.name || "This mod cannot be shown", el("div", { class: "content" }, problem(e, renderPage)),
        el("aside", {}, el("button", { onclick: web("https://gamebanana.com/mods/" + page.id) }, "Open on GameBanana")));
      return;
    }
    if (b.mod !== page || state.view !== "browse") return;
    api("visits", { mod: page.id }).catch(() => {});
  }
  const m = page.data;
  frame(m.name, el("div", { class: "content" }, gallery(m),
    m.summary ? el("p", { class: "summary" }, m.summary) : null,
    m.text ? el("section", { class: "text" }, clean(m.text, m.adult, m.name)) : null,
    comments(m)), el("aside", { id: "side" }));
  aside();
}

function aside() {
  const side = $("#side"), m = b.mod?.data;
  if (!side || !m) return;
  const now = m.files.filter((f) => !f.old), old = m.files.filter((f) => f.old), mine = installed(m.id), s = standing(m);
  const fact = (k, v) => (v ? el("div", { class: "fact" }, el("span", { class: "dim" }, k), el("span", {}, v)) : null);
  side.replaceChildren(
    star(m, true), brokenNote(m.id) || "",
    ...mine.map((x) => el("div", { class: "mine" }, onOff(x, refreshBadges), el("div", {}, el("strong", {}, isOld(x, m) ? "Update available" : "Installed"), el("p", { class: "dim" }, x.category + (x.parts.some((p) => !p.on) ? ", " + x.parts.filter((p) => p.on).length + " of " + x.parts.length + " parts on" : ""))),
      el("div", { class: "keys" }, isOld(x, m) ? null : el("button", { title: again, disabled: s === "busy", onclick: guard(() => reinstall(x)) }, "Reinstall"), el("button", { title: previewHint, onclick: guard(() => updatePreviews([x])) }, "Update preview"), el("button", { onclick: guard(() => showInstalled(x.key)) }, "Show")), bug(x, true))),
    now.length || s === "installed" ? action(m, "big") : el("p", { class: "dim" }, "The author offers no file here."),
    s === "update" ? el("button", { class: "remove", onclick: guard(() => removeInstalled(m)) }, "Remove") : "",
    el("div", { class: "facts" },
      el("div", { class: "fact" }, el("span", { class: "dim" }, "Author"), el("button", { class: "link", title: "Show this author's mods", onclick: guard(() => goBrowse({ member: { id: m.memberId, name: m.author } })), disabled: !m.memberId }, m.author)),
      fact("Category", m.category), fact("Version", m.version), fact("Updated", new Date(m.updated * 1000).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" })),
      fact("Added", new Date(m.added * 1000).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" })),
      fact("Downloads", m.downloads ? compact.format(m.downloads) : ""), fact("Likes", m.likes ? compact.format(m.likes) : ""), fact("Views", m.views ? compact.format(m.views) : "")),
    m.old ? el("p", { class: "bad" }, "The author marked this mod as outdated.") : "",
    now.length ? el("div", { class: "files" }, el("h3", {}, now.length === 1 ? "File" : "Files"), now.map((f) => fileRow(m, f))) : "",
    old.length ? el("details", { class: "files" }, el("summary", {}, "Older files (" + old.length + ")"), old.map((f) => fileRow(m, f))) : "",
    el("button", { onclick: web(m.url) }, "Open on GameBanana"));
}

function fileRow(m, f) {
  return el("div", { class: "file-row" }, el("div", {}, el("div", { class: "fname" }, f.name),
    f.note ? el("div", { class: "dim" }, f.note) : null,
    el("div", { class: "dim" }, [size(f.size), sinceText(f.added), f.downloads ? plural(f.downloads, "download") : ""].filter(Boolean).join(", ")),
    f.unsafe ? el("div", { class: "bad" }, "The site's virus check warns about this file.") : null),
    f.unsafe ? null : el("button", { title: "Install this file", "aria-label": "Install " + f.name, onclick: guard(() => startInstall(m.id, f.id)) }, icon("download")));
}

export async function showInstalled(k) {
  if (!state.mods.some((m) => m.key === k)) await load();
  const m = state.mods.find((x) => x.key === k);
  if (!m) throw new Error("That mod is not in the mods folder any more.");
  state.view = "mods";
  b.mod = null;
  await openMod(m.id);
}

function gallery(m) {
  if (!m.pictures.length) return null;
  const n = m.pictures.length;
  let open = !(m.adult && state.blur);
  const big = el("img", { alt: "", decoding: "async" }), stage = el("div", { class: "stage", tabindex: 0, role: "group", "aria-label": "Pictures" });
  const strip = el("div", { class: "strip" }, m.pictures.map((p, i) => el("button", { "aria-label": "Picture " + (i + 1), onclick: () => pick(i) },
    el("img", { src: p.small || p.large, alt: "", loading: "lazy", class: open ? "" : "blur" }))));
  function pick(i) {
    b.picture = (i + n) % n;
    const p = m.pictures[b.picture];
    big.src = p.small || p.large; // the small one is there at once
    const full = new Image();
    full.onload = () => { if (m.pictures[b.picture] === p) big.src = p.large; };
    full.src = p.large;
    new Image().src = m.pictures[(b.picture + 1) % n].large;
    [...strip.children].forEach((x, j) => x.setAttribute("aria-current", String(j === b.picture)));
    strip.children[b.picture].scrollIntoView({ block: "nearest", inline: "nearest" });
  }
  const arrow = (by, text) => el("button", { class: "arrow " + (by < 0 ? "left" : "right-side"), "aria-label": text, onclick: (e) => { e.stopPropagation(); pick(b.picture + by); } }, icon(by < 0 ? "prev" : "next"));
  const uncover = el("button", { class: "uncover", onclick: (e) => { e.stopPropagation(); open = true; big.className = ""; uncover.remove(); strip.querySelectorAll("img").forEach((x) => { x.className = ""; }); } }, "Adult content. Show pictures");
  big.className = open ? "" : "blur";
  stage.append(big, ...(n > 1 ? [arrow(-1, "Previous picture"), arrow(1, "Next picture")] : []), ...(open ? [] : [uncover]));
  stage.addEventListener("keydown", (e) => { if (e.key === "ArrowLeft" && !e.altKey) pick(b.picture - 1); if (e.key === "ArrowRight" && !e.altKey) pick(b.picture + 1); });
  const closer = () => view({ title: m.name, pictures: m.pictures, at: b.picture, done: (i) => { if (i !== b.picture) pick(i); } });
  big.addEventListener("click", () => { if (open) closer(); });
  stage.append(el("button", { class: "look", title: "Look closer", "aria-label": "Look closer", onclick: () => { if (!open) uncover.click(); closer(); } }, icon("look")));
  queueMicrotask(() => pick(0));
  return el("div", { class: "gallery" }, stage, n > 1 ? strip : null);
}

// Builds the author's text again from a short list of harmless elements.
const plain = new Set("P BR B STRONG I EM U S DEL SUP SUB UL OL LI BLOCKQUOTE CODE PRE HR TABLE THEAD TBODY TR TD TH".split(" "));
const skip = new Set("SCRIPT STYLE TEMPLATE NOSCRIPT SVG MATH OBJECT EMBED FORM INPUT BUTTON SELECT TEXTAREA LINK META HEAD TITLE".split(" "));
function clean(html, adult, title) {
  const doc = new DOMParser().parseFromString(html, "text/html"); // nothing in it runs or loads
  const address = (u) => { try { const x = new URL(u, "https://gamebanana.com/"); return x.protocol === "https:" ? x.href : x.protocol === "http:" ? x.href.replace("http:", "https:") : ""; } catch { return ""; } };
  const link = (u, kids) => el("a", { href: "#", title: u, onclick: (e) => { e.preventDefault(); const id = modID(u); if (id) guard(openPage)(id); else web(u)(); } }, kids);
  function walk(node, level) {
    const out = [];
    for (const x of node.childNodes) {
      if (x.nodeType === 3) { out.push(x.data); continue; }
      if (x.nodeType !== 1 || skip.has(x.tagName)) continue;
      const kids = level < 40 ? walk(x, level + 1) : [];
      if (x.tagName === "BR") { // at most one empty line in a row
        const said = out.filter((n) => typeof n !== "string" || n.trim());
        if (said.slice(-2).length === 2 && said.slice(-2).every((n) => n.tagName === "BR")) continue;
      }
      if (plain.has(x.tagName)) out.push(el(x.tagName.toLowerCase(), {}, kids));
      else if (/^H[1-6]$/.test(x.tagName)) out.push(el("h4", {}, kids));
      else if (x.tagName === "A") { const u = address(x.getAttribute("href")); out.push(...(u && x.hasAttribute("href") ? [link(u, kids.length ? kids : [u])] : kids)); }
      else if (x.tagName === "IMG") { const u = address(x.getAttribute("src")); if (/^https:\/\/images\.gamebanana\.com\//.test(u)) out.push(el("img", { src: u, alt: x.getAttribute("alt") || "", loading: "lazy", class: adult && state.blur ? "blur" : "" })); }
      else if (x.tagName === "IFRAME") { const u = address(x.getAttribute("src")); if (u) out.push(link(u.replace("www.youtube.com/embed/", "www.youtube.com/watch?v="), ["Watch the video"])); }
      else if (x.tagName === "DIV" || x.tagName === "SECTION") out.push(el("div", {}, kids));
      else out.push(...kids);
    }
    return out;
  }
  for (const x of [...doc.querySelectorAll("p, div")].reverse()) if (!x.textContent.trim() && !x.querySelector("img, iframe")) x.replaceWith(doc.createElement("br"));
  const text = el("div", {}, walk(doc.body, 0));
  text.addEventListener("click", (e) => { // a picture in the text, unless it is a link
    if (e.target.tagName !== "IMG" || e.target.closest("a")) return;
    const all = [...text.querySelectorAll("img")].filter((x) => !x.closest("a"));
    view({ title, pictures: all.map((x) => ({ large: x.src })), at: all.indexOf(e.target), covered: e.target.classList.contains("blur") });
  });
  return text;
}

function comments(m) {
  if (!m.comments) return null;
  const box = el("div");
  let page = 0;
  const next = guard(async (e) => {
    const b2 = e.currentTarget;
    b2.disabled = true;
    try {
      const r = await api("gb/comments?id=" + m.id + "&page=" + ++page);
      box.append(...r.comments.map((c) => el("div", { class: "comment" }, el("div", {}, el("strong", {}, c.author), el("span", { class: "dim" }, " " + sinceText(c.added))), el("div", { class: "text" }, clean(c.text, false, "Comment by " + c.author)))));
      if (r.more) b2.textContent = "More comments"; else b2.remove();
    } catch (x) { page--; throw x; } finally { b2.disabled = false; }
  });
  return el("section", {}, el("h3", {}, "Comments"), box, el("button", { onclick: next }, "Show comments (" + m.comments + ")"));
}

/* ---------- installing ---------- */

export const again = "Download this mod again and put it in place of the installed one. If it has several files, you pick them again.";

// Folders for characters: the ones there are, and those the site knows.
const allFolders = (first) => [...new Map([...first, ...all(b.cats || []).filter((c) => !c.kids.length && !c.name.includes("/")).map((c) => c.name), "UI", "Other Misc"].map((c) => [c.toLowerCase(), c])).values()];
export async function folderNames() {
  if (!b.cats) await Promise.race([api("gb/categories").then((c) => { b.cats = c; }).catch(() => {}), new Promise((r) => setTimeout(r, 2500))]);
  return allFolders([...new Set(state.mods.map((m) => m.category))]).sort((x, y) => x.localeCompare(y));
}
export const enableNew = () => b.enableNew;

// Installs a mod again in place of what is there. Only a mod with several files needs a question.
export const reinstall = (m) => startInstall(modID(m.url), 0, null, m.id, true);

export const keptText = () => (state.noBackups ? "Backups of mods are switched off, so the old version and your changes to it are deleted." : "The old version and your changes to it are kept in Settings, Backups.");

export async function startInstall(id, fileID, known, which, again) {
  const m = b.mod?.id === id && b.mod.data || await details(id, known);
  const files = m.files.filter((f) => !f.unsafe && (!f.old || f.id === fileID)), mine = installed(id);
  if (!files.length) throw new Error("The author offers no file here that can be installed.");
  const parts = files.filter((f) => /\b[1-9]\s*\/\s*[2-9]\b/.test(f.note)); // "1/2 Core", "2/2 Assets"
  // Files for different characters of a group belong together too, and so do those that make up the installed mod.
  const old = mine.find((x) => x.id === which) || mine.find((x) => isOld(x, m)), plain = (s) => s.toLowerCase().replace(/\.[^.]*$/, "").replace(/_[0-9a-f]{5}$/, "").replace(/[\s_]+/g, " ");
  const group = all(b.cats || []).find((c) => c.name === m.category && c.kids.length)?.kids.map((c) => c.name) || [];
  const who = files.map((f) => mentioned(f.name, group)), had = files.some((f) => old?.picked?.includes(f.id)) ? files.filter((f) => old.picked.includes(f.id)) : files.filter((f) => old?.parts.some((p) => plain(p.name) === plain(f.name)));
  const sets = [had, parts, who.length > 1 && who.every(Boolean) && new Set(who).size === who.length ? files : []];
  const first = files.find((f) => f.id === fileID) || files[0], pick = new Set((!fileID && (again && had.length ? had : sets.find((s) => s.length > 1))) || (parts.includes(first) ? parts : [first]));
  // An outdated version is the one to replace first.
  let replace = old?.id || "", named = false;
  const folders = [...new Set(state.mods.map((x) => x.category))];
  const match = folders.find((c) => c.toLowerCase() === m.category.toLowerCase()) || folders.find((c) => c.toLowerCase() === m.folder.toLowerCase()) || m.folder || "Other Misc";
  const names = allFolders([match, ...folders]);
  const suggest = () => (files.length > 1 && mine.length ? m.name + " - " + ([...pick][0] || first).name.replace(/\.[^.]*$/, "") : m.name);
  const title = el("input", { type: "text", value: suggest(), maxlength: 120, oninput: () => { named = true; } });
  const folder = el("select", {}, names.sort((x, y) => (y === match) - (x === match) || x.localeCompare(y)).map((c) => el("option", { value: c }, c)));
  const on = el("input", { type: "checkbox", checked: b.enableNew });
  const fresh = el("div", { class: "form" }, el("label", {}, "Name", title), el("label", {}, "Character folder", folder), el("label", { class: "check" }, on, "Enable it right after installing"));
  const kept = el("p", { class: "dim" }, keptText());
  const radio = (group, value, checked, run, ...text) => el("label", { class: "choice" }, el("input", { type: "radio", name: group, value, checked, onchange: run }), el("span", {}, text));
  const swap = () => { fresh.hidden = Boolean(replace); kept.hidden = !replace; };
  const body = el("div", {},
    files.length > 1 ? el("fieldset", {}, el("legend", {}, "Which file?"), el("p", { class: "dim" }, "Tick several to put them together into one mod. You can switch each of them on and off later."),
      files.map((f) => el("label", { class: "choice" }, el("input", {
        type: "checkbox", name: "file", value: f.id, checked: pick.has(f),
        onchange: (e) => { if (e.target.checked) pick.add(f); else pick.delete(f); if (!named) title.value = suggest(); ok.disabled = !pick.size; },
      }), el("span", {}, el("span", { class: "fname" }, f.name), f.note ? el("span", { class: "dim" }, f.note) : null, el("span", { class: "dim" }, size(f.size) + ", " + sinceText(f.added))))))
      : el("p", { class: "dim" }, first.name + ", " + size(first.size)),
    mine.length && !again ? el("fieldset", {}, el("legend", {}, "You have this mod already"),
      mine.map((x) => radio("old", x.id, x.id === replace, () => { replace = x.id; swap(); }, "Replace " + x.category + " / " + x.name)),
      radio("old", "", !replace, () => { replace = ""; swap(); }, "Install next to it")) : null,
    fresh, kept);
  swap();
  let ok;
  const yes = again && files.length === 1 || await new Promise((done) => show(true, again ? "Reinstall " + old.name : m.name, body, (close) => [
    el("button", { onclick: () => close(false) }, "Cancel"), ok = el("button", { class: "main", autofocus: true, onclick: () => close(true) }, again ? "Reinstall" : "Install")], done));
  if (!yes) return;
  if (again && files.length === 1 && state.noBackups && !(await ask("Reinstall " + old.name + "?", keptText(), "Reinstall"))) return;
  if (!replace && on.checked !== b.enableNew) { b.enableNew = on.checked; api("browse", { enableNew: b.enableNew }).catch(() => {}); }
  await api("install", { mod: id, files: [...pick].map((f) => f.id), name: title.value, category: folder.value, on: on.checked, replace, again: Boolean(again) });
  watch();
}

/* ---------- downloads in the left pane ---------- */

const failedFor = 30000; // a failed install goes away by itself, but not under the mouse or while you are in another window

let watching = false;
const told = new Set();
export async function watch() {
  if (watching) return;
  watching = true;
  try {
    for (;;) {
      const ds = await api("downloads");
      const done = ds.filter((d) => d.state === "done" && !d.told && !told.has(d.id));
      for (const d of done) told.add(d.id);
      for (const d of done) busy.delete(d.mod);
      if (done.length && !dialog.open) {
        await load();
        refreshBadges();
        if (state.view === "mods" && !state.mod) state.refill?.(); else if (done.some((d) => d.key === state.mod?.mod.key) && !pending()) await reload(); else renderPane();
      }
      const now = ds.filter((d) => d.state !== "done" && d.state !== "failed");
      if (now.length !== busy.size || now.some((d) => !busy.has(d.mod))) {
        busy.clear();
        for (const d of now) busy.set(d.mod, d.update);
        refreshBadges();
      }
      for (const d of done) {
        api("downloads/told", { id: d.id }).catch(() => {});
        if (d.on && checkParts(d.key, d.name + (d.again ? " is reinstalled." : d.update ? " is updated." : " is installed."))) continue;
        toast(d.name + (d.again ? " is reinstalled" : d.update ? " is updated" : d.mod < 0 ? " is added" : " is installed") + (d.on ? "." + inGame() : d.update ? "." : " and disabled.") + (d.leftOut ? " Left out " + d.leftOut.length + (d.leftOut.length === 1 ? " program." : " programs.") : ""),
          { label: "Show", run: guard(() => showInstalled(d.key)) });
      }
      const open = ds.filter((d) => d.state !== "done");
      draw(open);
      if (!open.some((d) => d.state !== "failed" && d.state !== "paused")) return;
      await new Promise((r) => setTimeout(r, 350));
    }
  } catch { /* the next install starts it again */ } finally { watching = false; }
}

// The speed of a download over the last few seconds, in bytes per second.
const seen = new Map();
export function rate(d) {
  const now = performance.now(), last = seen.get(d.id) || [];
  if (last.length && d.got < last[last.length - 1].got) last.length = 0;
  last.push({ now, got: d.got });
  while (last.length > 2 && now - last[0].now > 4000) last.shift();
  seen.set(d.id, last);
  const time = now - last[0].now;
  return time < 1000 ? 0 : (d.got - last[0].got) / time * 1000;
}
const speed = (d) => { const n = rate(d); return n ? ", " + (n / 1e6).toFixed(1) + " MB/s" : ""; };

export async function drop(id) { await api("downloads/drop", { id }); watch(); }
export async function retry(id) { await api("downloads/retry", { id }); watch(); }

const quiet = new Set(); // failed ones that the pane does not show any more; the page with the downloads does

function draw(ds) {
  const n0 = ds.filter((d) => d.state !== "failed").length;
  $("#loading").textContent = n0;
  $("#loading").hidden = !n0;
  ds = ds.filter((d) => !quiet.has(d.id));
  const box = $("#downloads"), have = new Map([...box.children].map((n) => [n.dataset.id, n]));
  box.hidden = !ds.length;
  for (const d of ds) {
    const id = String(d.id), text = { waiting: d.retry ? "GameBanana is not answering. Next try in " + d.retry + " s" : "Waiting", unpacking: "Unpacking", paused: "Paused" + (d.total ? ", " + size(d.got) + " of " + size(d.total) : ""), failed: d.error, downloading: d.total ? size(d.got) + " of " + size(d.total) + (d.quiet >= 5 ? ", waiting for the server" : speed(d)) : "Starting" }[d.state];
    let n = have.get(id);
    have.delete(id);
    if (!n || n.dataset.state !== d.state) {
      const close = guard(async () => { if (d.state === "failed") quiet.add(d.id); else await drop(d.id); n.remove(); box.hidden = !box.children.length; });
      const fresh = el("div", { class: "dl", "data-id": id, "data-state": d.state },
        el("div", { class: "line" }, el("button", { class: "cat", title: "Open the downloads", onclick: guard(() => go("downloads")) }, d.name),
          d.state === "paused" ? el("button", { "aria-label": "Resume " + d.name, title: "Resume", onclick: guard(async () => { await api("downloads/resume", { id: d.id }); watch(); }) }, icon("play")) : null, el("button", { "aria-label": (d.state === "failed" ? "Close " : "Cancel ") + d.name, title: d.state === "failed" ? "Close" : "Cancel", onclick: close }, icon("off"))),
        d.state === "failed" ? null : el("progress", { max: 1, "aria-label": d.name }), el("div", { class: "dim info" }),
        d.state === "failed" ? el("div", { class: "line" }, d.mod < 0 ? null : el("button", { class: "again", onclick: guard(() => retry(d.id)) }, "Try again"), el("button", { class: "again", onclick: close }, "Dismiss")) : null);
      if (d.state === "failed") {
        let timer;
        const wait = () => { clearTimeout(timer); timer = setTimeout(() => { if (!fresh.isConnected) return; if (document.hasFocus()) close(); else wait(); }, failedFor); };
        fresh.addEventListener("pointerenter", () => clearTimeout(timer));
        fresh.addEventListener("pointerleave", wait);
        wait();
      }
      if (n) n.replaceWith(fresh); else box.append(fresh);
      n = fresh;
    }
    n.querySelector(".info").textContent = text;
    const bar = n.querySelector("progress");
    if (bar) { if ((d.state === "downloading" || d.state === "paused") && d.total) bar.value = d.got / d.total; else bar.removeAttribute("value"); }
  }
  for (const n of have.values()) n.remove();
}
