// Mods that the user marked as broken. Nothing else sets or removes the mark.
import { $, api, el, icon } from "./ui.js";
import { guard, renderPane, state, toast } from "./app.js";
import { refreshBadges } from "./browse.js";
import { modID } from "./updates.js";

let list = [];
export const learnBroken = (l) => { list = l; };
export const isBroken = (m) => list.some((x) => x.key === m.key);
export const brokenPage = (id) => list.some((x) => x.page === id);

export async function setBroken(m, on) {
  await change({ key: m.key, on });
  toast(on ? m.name + " is marked as broken." + (m.active ? " It is still enabled." : "") : m.name + " is no longer marked as broken.", { label: "Undo", run: guard(async () => { await change({ key: m.key, on: !on }); }) });
}
async function change(what) {
  await api("broken", what);
  list = await api("broken");
  if (state.view === "mods" && !state.mod) { state.refill?.(); return; }
  renderPane();
  for (const b of document.querySelectorAll(".bug")) look(b, isBroken(b.mod), b.mod.name);
  refreshBadges();
}

function look(b, on, name) {
  b.setAttribute("aria-pressed", String(on));
  b.title = on ? "Marked as broken. Click to take the mark away" : "Mark as broken";
  b.ariaLabel = name + " is broken";
  const text = $("span", b);
  if (text) text.textContent = on ? "Marked as broken" : "Mark as broken";
}
// The bug of an installed mod, on its card or with words on its page.
export function bug(m, big) {
  const b = el("button", { class: big ? "bug with" : "bug", onclick: guard(async () => {
    await setBroken(m, !isBroken(m));
    if (!b.isConnected) [...document.querySelectorAll(".bug")].find((x) => x.mod.key === m.key)?.focus({ preventScroll: true });
  }) }, icon("bug"), big ? el("span") : null);
  b.mod = m;
  look(b, isBroken(m), m.name);
  return b;
}

// For the page of a mod that was removed.
export const brokenNote = (id) => (brokenPage(id) && !state.mods.some((m) => modID(m.url) === id)
  ? el("div", { class: "note" }, el("span", {}, "You marked this mod as broken."), el("button", { onclick: guard(() => change({ page: id, on: false })) }, "Remove mark")) : null);
