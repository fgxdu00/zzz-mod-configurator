// Presets: named choices of mods, to switch between with one click.
import { $, api, el, icon, main } from "./ui.js";
import { ask, dropMenu, go, guard, load, picture, render, renderPane, show, state, toast } from "./app.js";
import { refreshBadges } from "./browse.js";
import { inGame } from "./play.js";

let sets = [];
export async function learnSets() { sets = await api("sets"); }

const here = (s) => s.mods.filter((x) => state.mods.some((m) => m.key === x.key));
const many = (n) => n + (n === 1 ? " mod" : " mods");
// A preset is in use when exactly its mods are enabled.
function inUse(s) {
  const mods = here(s), on = state.mods.filter((m) => m.active);
  return mods.length === on.length && on.every((m) => mods.some((x) => x.key === m.key));
}

async function use(s) {
  let r;
  try { r = await api("sets/use", { id: s.id }); } finally { await load(); refreshBadges(); renderPane(); await render(); }
  const did = [r.on ? r.on + " enabled" : "", r.off ? r.off + " disabled" : ""].filter(Boolean).join(", ");
  toast("\u201c" + s.name + "\u201d is on" + (did ? ": " + did + "." + inGame() : " already.") + (r.missing.length ? " Not installed any more: " + r.missing.join(", ") + "." : ""),
    did ? { label: "Undo", run: guard(async () => {
      try { await api("sets/use", { mods: r.before }); } finally { await load(); refreshBadges(); renderPane(); await render(); }
      toast("Your mods are as they were." + inGame());
    }) } : null);
}

// The menu on the page with the mods.
export function setMenu() {
  if (!sets.length) return null;
  const now = sets.find(inUse);
  return dropMenu("sets", "Preset: ", now ? now.name : "None", [sets.map((s) => [s.name, s === now, guard(() => use(s))]), [["Edit presets", false, guard(() => go("sets"))]]]);
}

export async function renderSets() {
  await learnSets();
  const row = (s) => {
    const mods = here(s).map((x) => state.mods.find((m) => m.key === x.key)), now = inUse(s), lost = s.mods.length - mods.length;
    return el("div", { class: "issue set" + (now ? " now" : "") },
      el("div", { class: "line split" },
        el("div", {}, el("h3", {}, s.name), el("p", { class: "dim" }, many(mods.length) + (lost ? ", " + lost + " not installed any more" : ""))),
        el("div", { class: "keys" }, now ? el("span", { class: "good" }, "In use") : el("button", { class: "main", onclick: guard(() => use(s)) }, "Use"),
          el("button", { onclick: guard(() => edit(s)) }, "Edit"),
          el("button", { class: "quiet", "aria-label": "Delete " + s.name, title: "Delete", onclick: guard(async () => {
            if (!(await ask("Delete this preset?", "\u201c" + s.name + "\u201d will be gone. Your mods stay as they are.", "Delete"))) return;
            await api("sets/delete", { id: s.id });
            await render();
          }) }, icon("bin")))),
      mods.length ? el("div", { class: "strip" }, mods.slice(0, 12).map((m) => el("span", { title: m.name }, picture(m))), mods.length > 12 ? el("span", { class: "dim more" }, "+" + (mods.length - 12)) : null) : null);
  };
  main.replaceChildren(el("div", { class: "page" }, el("div", { class: "head" }, el("h2", {}, "Presets"), el("span", { class: "grow" }),
    el("button", { class: "with main", onclick: guard(() => edit()) }, icon("plus"), "New preset")),
    el("p", { class: "dim" }, "A preset is a choice of mods. Using one enables its mods and disables all others."),
    sets.length ? sets.map(row) : el("p", { class: "empty" }, "No presets yet. Make one for every situation, such as \u201cHome alone\u201d and \u201cFamily around\u201d.")));
}

// Picks the mods of a new preset, or changes one. A new one starts with what is enabled now.
async function edit(s) {
  const picked = new Set(s ? here(s).map((x) => x.key) : state.mods.filter((m) => m.active).map((m) => m.key));
  const name = el("input", { type: "text", "aria-label": "Name", placeholder: "Name, such as Home alone", maxlength: 60, value: s?.name || "" });
  const search = el("input", { type: "search", placeholder: "Search mods", "aria-label": "Search mods", oninput: () => fill() });
  const count = el("span", { class: "dim" }), body = el("div"), wrong = el("p", { class: "bad", role: "alert" });
  const all = [...state.mods].sort((x, y) => x.category.localeCompare(y.category) || x.name.localeCompare(y.name));
  const say = () => { count.textContent = many(picked.size) + " picked"; };
  const mark = (b, on) => { b.setAttribute("aria-checked", String(on)); b.closest(".card").classList.toggle("picked", on); };
  function fill() {
    const q = search.value.trim().toLowerCase(), shown = all.filter((m) => !q || (m.name + " " + m.category).toLowerCase().includes(q));
    body.replaceChildren(...[...new Set(shown.map((m) => m.category))].flatMap((c) => [el("h3", { class: "who" }, c),
      el("div", { class: "grid small" }, shown.filter((m) => m.category === c).map((m) => el("div", { class: "card" + (picked.has(m.key) ? " picked" : "") }, el("button", {
        class: "open", role: "checkbox", "aria-checked": String(picked.has(m.key)), title: m.name,
        onclick: (e) => { const on = !picked.has(m.key); if (on) picked.add(m.key); else picked.delete(m.key); mark(e.currentTarget, on); say(); },
      }, picture(m), el("span", { class: "mark" }, icon("check")), el("span", { class: "words" }, el("span", { class: "name" }, m.name))))))]));
    if (!shown.length) body.append(el("p", { class: "empty" }, "No mods match."));
    say();
  }
  const set = (keys) => { picked.clear(); keys.forEach((k) => picked.add(k)); fill(); };
  fill();
  let saved;
  const yes = await new Promise((done) => {
    show(false, s ? "Edit preset" : "New preset", [el("div", { class: "line wide" }, name),
      el("div", { class: "picks" }, search, el("button", { onclick: () => set(state.mods.filter((m) => m.active).map((m) => m.key)) }, "Enabled now"),
        el("button", { onclick: () => set([]) }, "None"), el("span", { class: "grow" }), count), body, wrong],
    (close) => [el("button", { onclick: () => close(false) }, "Cancel"), el("button", { class: "main", onclick: async () => {
      // Mods that are missing now stay in the preset, in case they come back.
      const lost = s ? s.mods.filter((x) => !state.mods.some((m) => m.key === x.key)).map((x) => x.key) : [];
      try { saved = await api("sets/save", { id: s?.id || "", name: name.value, mods: [...picked, ...lost] }); close(true); } catch (e) {
        wrong.textContent = e.message[0].toUpperCase() + e.message.slice(1) + ".";
        wrong.scrollIntoView({ block: "nearest" });
        name.focus({ preventScroll: true });
      }
    } }, "Save")], done);
    if (!s) name.focus();
  });
  if (!yes) return;
  await render();
  const now = sets.find((x) => x.id === saved.id);
  toast("Preset saved.", now && !inUse(now) ? { label: "Use it now", run: guard(() => use(now)) } : null);
}
