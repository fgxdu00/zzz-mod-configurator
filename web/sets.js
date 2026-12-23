// Presets: named choices of mods, to switch between with one click.
import { $, api, el, icon, main, whenOutside } from "./ui.js";
import { ask, askOver, dropMenu, go, guard, leave, load, picture, render, renderPane, show, state, toast } from "./app.js";
import { refreshBadges } from "./browse.js";
import { inGame } from "./play.js";

let sets = [], current = "", busy = false;
export async function learnSets() {
  const r = await api("sets");
  sets = r.sets;
  current = sets.some((s) => s.id === r.current) ? r.current : "";
  if (!current) { const s = sets.find((x) => x.mods.length && inUse(x)); if (s) await follow(s.id); }
  drawChanges();
}
async function follow(id) { await api("sets/current", { id }); current = id; }

// What is different from the preset in use. Mods that were removed do not count: they stay in the preset.
function changes(s) {
  const has = (m) => s.mods.some((x) => x.key === m.key);
  return { more: state.mods.filter((m) => m.active && !has(m)), less: state.mods.filter((m) => !m.active && has(m)) };
}
const edited = () => { const s = sets.find((x) => x.id === current); return s && !inUse(s) ? s : null; };

// Saves what is enabled now in the preset.
async function keep(s) {
  const lost = s.mods.filter((x) => !state.mods.some((m) => m.key === x.key)).map((x) => x.key), before = s.mods.map((x) => x.key);
  await api("sets/save", { id: s.id, name: s.name, mods: [...state.mods.filter((m) => m.active).map((m) => m.key), ...lost] });
  await again();
  toast("\u201c" + s.name + "\u201d is saved with the mods you have on now.", { label: "Undo", run: guard(async () => { await api("sets/save", { id: s.id, name: s.name, mods: before }); await again(); }) });
}
// Shows the presets as they are now, wherever the user is.
async function again() {
  await load();
  renderPane();
  if (state.view === "sets" && !state.mod) await render(); else if (state.view === "mods" && !state.mod) state.refill();
}

// The question in the left pane. It waits there while more mods are switched, and blocks nothing.
function drawChanges() {
  const box = $("#preset"), s = edited();
  box.hidden = !s;
  if (!s) { box.replaceChildren(); return; }
  const { more, less } = changes(s), all = (list, what) => (list.length ? what + ": " + list.map((m) => m.name).join(", ") : "");
  const press = (run) => guard(async () => { if (busy) return; busy = true; try { await run(); } finally { busy = false; } });
  const had = box.contains(document.activeElement) && document.activeElement.textContent;
  box.replaceChildren(el("div", { class: "line" }, el("strong", { class: "cut", title: s.name }, s.name), el("button", { class: "quiet", title: "Keep the mods like this and leave the preset as it was", "aria-label": "Leave the preset as it was", onclick: press(async () => { await follow(""); await again(); }) }, icon("off"))),
    el("p", { class: "dim", title: [all(more, "Enabled"), all(less, "Disabled")].filter(Boolean).join("\n") }, "Changed: " + [more.length ? more.length + " enabled" : "", less.length ? less.length + " disabled" : ""].filter(Boolean).join(", ")),
    el("div", { class: "line" }, el("button", { class: "main", title: "Save the mods that are enabled now in this preset", onclick: press(() => keep(s)) }, "Save"), el("button", { title: "Enable the mods of the preset again and disable the others", onclick: press(async () => { if (await leave()) await use(s); }) }, "Put back")));
  if (had) [...box.querySelectorAll("button")].find((b) => b.textContent === had)?.focus({ preventScroll: true });
}

const here = (s) => s.mods.filter((x) => state.mods.some((m) => m.key === x.key));
const many = (n) => n + (n === 1 ? " mod" : " mods");
// A preset is in use when exactly its mods are enabled.
function inUse(s) {
  const mods = here(s), on = state.mods.filter((m) => m.active);
  return mods.length === on.length && on.every((m) => mods.some((x) => x.key === m.key));
}

async function use(s) {
  const was = current;
  let r;
  try { r = await api("sets/use", { id: s.id }); } finally {
    await load();
    const open = state.mod && state.mods.find((m) => m.key === state.mod.mod.key);
    if (open) Object.assign(state.mod.mod, { id: open.id, active: open.active }); // its folder has another name now
    refreshBadges(); renderPane(); await render(); }
  const did = [r.on ? r.on + " enabled" : "", r.off ? r.off + " disabled" : ""].filter(Boolean).join(", ");
  toast("\u201c" + s.name + "\u201d is on" + (did ? ": " + did + "." + inGame() : " already.") + (r.missing.length ? " Not installed any more: " + r.missing.join(", ") + "." : ""),
    did ? { label: "Undo", run: guard(async () => {
      try { await api("sets/use", { mods: r.before }); await follow(was); } finally { await load(); refreshBadges(); renderPane(); await render(); }
      toast("Your mods are as they were." + inGame());
    }) } : null);
}

// The menu on the page with the mods.
export function setMenu() {
  if (!sets.length) return null;
  const now = sets.find((s) => s.id === current);
  return dropMenu("sets", "Preset: ", now ? now.name + (inUse(now) ? "" : " (changed)") : "None", [sets.map((s) => [s.name, s === now, guard(() => use(s))]), [["Edit presets", false, guard(() => go("sets"))]]]);
}

export async function renderSets() {
  await learnSets();
  const row = (s) => {
    const mods = here(s).map((x) => state.mods.find((m) => m.key === x.key)), now = inUse(s), mine = edited()?.id === s.id, lost = s.mods.length - mods.length;
    return el("div", { class: "issue set" + (now ? " now" : "") },
      el("div", { class: "line split" },
        el("div", {}, el("h3", {}, s.name), el("p", { class: "dim" }, many(mods.length) + (lost ? ", " + lost + " not installed any more" : ""))),
        el("div", { class: "keys" }, now ? el("span", { class: "good" }, "In use") : mine ? [el("span", { class: "dim" }, "In use, changed"), el("button", { class: "main", onclick: guard(() => keep(s)) }, "Save changes"), el("button", { onclick: guard(() => use(s)) }, "Put back")] : el("button", { class: "main", onclick: guard(() => use(s)) }, "Use"),
          el("button", { onclick: guard(() => edit(s)) }, "Edit"),
          el("button", { class: "quiet", "aria-label": "Delete " + s.name, title: "Delete", onclick: guard(async () => {
            if (!(await ask("Delete this preset?", "\u201c" + s.name + "\u201d will be gone. Your mods stay as they are.", "Delete"))) return;
            await api("sets/delete", { id: s.id });
            await render();
          }) }, icon("bin")))),
      mods.length ? el("div", { class: "minis" }, mods.slice(0, 12).map((m) => el("span", { title: m.name }, picture(m))), mods.length > 12 ? el("span", { class: "dim more" }, "+" + (mods.length - 12)) : null) : null);
  };
  main.replaceChildren(el("div", { class: "page" }, el("div", { class: "head" }, el("h2", {}, "Presets"), el("span", { class: "grow" }),
    el("button", { class: "with main", onclick: guard(() => edit()) }, icon("plus"), "New preset")),
    el("p", { class: "dim" }, "A preset is a choice of mods. Using one enables its mods and disables all others. If you switch mods after that, the app offers to save it in the preset."),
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
  // Closing without saving asks first, if something would be lost.
  const as = () => name.value.trim() + "\n" + [...picked].sort().join("\n"), before = as();
  let saved, asking = false;
  const quit = async (close) => {
    if (asking) return;
    asking = true;
    const yes = as() === before || await askOver("Discard your changes?", s ? "What you changed in \u201c" + s.name + "\u201d is not saved yet." : "This preset is not saved yet.", "Discard", "Keep editing");
    asking = false;
    if (yes) close(false);
  };
  const yes = await new Promise((done) => {
    const shut = show(false, s ? "Edit preset" : "New preset", [el("div", { class: "line wide" }, name),
      el("div", { class: "picks" }, search, el("button", { onclick: () => set(state.mods.filter((m) => m.active).map((m) => m.key)) }, "Enabled now"),
        el("button", { onclick: () => set([]) }, "None"), el("span", { class: "grow" }), count), body, wrong],
    (close) => [el("button", { onclick: () => quit(close) }, "Cancel"), el("button", { class: "main", onclick: async () => {
      // Mods that are missing now stay in the preset, in case they come back.
      const lost = s ? s.mods.filter((x) => !state.mods.some((m) => m.key === x.key)).map((x) => x.key) : [];
      try { saved = await api("sets/save", { id: s?.id || "", name: name.value, mods: [...picked, ...lost] }); close(true); } catch (e) {
        wrong.textContent = e.message[0].toUpperCase() + e.message.slice(1) + ".";
        wrong.scrollIntoView({ block: "nearest" });
        name.focus({ preventScroll: true });
      }
    } }, "Save")], done);
    whenOutside(() => quit(shut), true);
    if (!s) name.focus();
  });
  whenOutside(null);
  if (!yes) return;
  await learnSets();
  const now = sets.find((x) => x.id === saved.id);
  if (now && inUse(now) && current !== now.id) { await follow(now.id); drawChanges(); }
  await render();
  toast("Preset saved.", now && !inUse(now) ? { label: "Use it now", run: guard(() => use(now)) } : null);
}
