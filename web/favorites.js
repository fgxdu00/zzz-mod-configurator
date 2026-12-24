// Mods with a star, installed or not.
import { $, api, el, icon, main } from "./ui.js";
import { guard, onOff, openMod, picture, removeMods, renderPane, segment, state, toast, binButton } from "./app.js";
import { card, installed } from "./browse.js";
import { isBroken } from "./broken.js";
import { isOwn, modID } from "./updates.js";

const f = { list: [], search: "", what: "" };

export const learnFavorites = (list) => { f.list = list; };
// A mod from GameBanana is known by its page and any other by its place in the mods folder.
const refOf = (m) => ("key" in m ? (isOwn(m) ? { key: m.key } : { mod: modID(m.url) }) : { mod: m.id });
const same = (x, ref) => (ref.key ? x.key === ref.key : !x.key && x.card.id === ref.mod);
export const isFavorite = (m) => { const ref = refOf(m); return f.list.some((x) => same(x, ref)); };

// m is an installed mod or a card from the site.
export async function setFavorite(m, on) {
  const ref = refOf(m), before = f.list;
  f.list = on ? [{ key: ref.key || "", time: new Date().toISOString(), card: "key" in m ? { id: ref.mod || 0, name: m.name, author: m.author, category: m.category, updated: 0 } : m }, ...before] : before.filter((x) => !same(x, ref));
  redraw();
  try { await api("favorites", { ...ref, on }); f.list = await api("favorites"); } catch (e) { f.list = before; throw e; } finally { redraw(); }
  toast(m.name + (on ? " is in your favorites." : " is no longer in your favorites."), on ? null : { label: "Undo", run: guard(() => setFavorite(m, true)) });
}

function look(b, on, name) {
  b.setAttribute("aria-pressed", String(on));
  b.title = on ? "Take it out of the favorites" : "Add to favorites";
  b.ariaLabel = name + " is a favorite";
  const text = $("span", b);
  if (text) text.textContent = on ? "In favorites" : "Add to favorites";
}
// The star of a mod, on its card or with words on its page.
export function star(m, big) {
  const b = el("button", { class: big ? "star with" : "star", onclick: guard(() => setFavorite(m, !isFavorite(m))) }, icon("star"), big ? el("span") : null);
  b.mod = m;
  look(b, isFavorite(m), m.name);
  return b;
}
function redraw() {
  if (state.view === "favorites" && !state.mod) { state.refill?.(); return; }
  for (const b of document.querySelectorAll(".star")) look(b, isFavorite(b.mod), b.mod.name);
}

/* ---------- the page ---------- */

const copies = (x) => (x.key ? state.mods.filter((m) => m.key === x.key) : installed(x.card.id));

// A mod that did not come from the site, in the shape of the cards there.
function ownCard(x, m) {
  const c = m || x.card;
  return el("div", { class: "card gb" + (m && !m.active ? " off" : ""), "data-key": x.key },
    el("button", { class: "open", disabled: !m, onclick: guard(() => openMod(m.id)) }, m ? picture(m) : el("span", { class: "clip" }, el("span", { class: "pic" })), m ? el("span", { class: isBroken(m) ? "tagged broken" : "tagged installed" }, isBroken(m) ? "Broken" : "Installed") : null,
      el("span", { class: "words" }, el("span", { class: "name", title: c.name }, c.name), el("span", { class: "state" }, el("span", { class: "cut" }, m ? "Added by you" : "Not in the mods folder any more")))),
    star(m || { key: x.key, name: c.name, url: "" }),
    el("div", { class: "foot" }, m ? [onOff(m, () => state.refill()), el("span", { class: "grow" }), binButton(m.name, () => removeMods([m]))] : null));
}

export async function renderFavorites() {
  const search = el("input", { type: "search", placeholder: "Search favorites", "aria-label": "Search favorites", value: f.search, oninput: (e) => { f.search = e.target.value; fill(); } });
  const kinds = el("div"), grid = el("div");
  main.replaceChildren(el("div", { class: "list" }, el("div", { class: "head" }, el("h2", {}, "Favorites"), el("span", { class: "grow" }), search), el("div", { class: "filters" }, kinds), grid));

  function fill() {
    renderPane();
    const q = f.search.trim().toLowerCase(), all = f.list.map((x) => [x, copies(x)]);
    const kind = { "": () => true, installed: ([, mods]) => mods.length > 0, browser: ([x, mods]) => !x.key && !mods.length };
    const name = (text, k) => text + " (" + all.filter(kind[k]).length + ")";
    kinds.replaceChildren(segment([["", name("All", "")], ["installed", name("Installed", "installed")], ["browser", name("Browser", "browser")]], f.what, (v) => { f.what = v; fill(); }, "Which favorites"));
    const some = all.filter(kind[f.what]).filter(([x, mods]) => !q || [x.card.name, x.card.author, x.card.category, ...mods.map((m) => m.name)].join(" ").toLowerCase().includes(q));
    const y = main.scrollTop;
    grid.replaceChildren(some.length ? el("div", { class: "grid wide" }, some.map(([x, mods]) => (x.key ? ownCard(x, mods[0]) : card(x.card))))
      : el("p", { class: "empty" }, f.list.length ? "Nothing here." : "No favorites yet. Click the star on a mod to keep it here."));
    main.scrollTop = y;
  }
  state.refill = fill;
  fill();
  // Pictures, names and dates may have changed on the site since.
  if (f.list.some((x) => !x.key)) api("favorites/renew").then((list) => {
    if (JSON.stringify(list) === JSON.stringify(f.list)) return;
    f.list = list;
    if (state.view === "favorites" && !state.mod) state.refill();
  }).catch(() => {});
}
