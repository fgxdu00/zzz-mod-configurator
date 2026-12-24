// Finds out which installed mods have a newer version on GameBanana. It only looks: installing
// one is always the user's click.
import { $, api, el, icon } from "./ui.js";
import { go, guard, leave, load, renderPane, state, toast } from "./app.js";
import { isBroken } from "./broken.js";
import { startInstall } from "./browse.js";

const known = new Map(); // what the site said about each page, or null if the page is gone
let at = 0, busy = false, failed = "", again = 0;

const day = (t) => { const d = new Date(t * 1000), p = (n) => String(n).padStart(2, "0"); return d.getFullYear() + "-" + p(d.getMonth() + 1) + "-" + p(d.getDate()); };
export const modID = (url) => Number(/^https:\/\/gamebanana\.com\/mods\/(\d+)\/?(?:[?#].*)?$/.exec(url || "")?.[1] || 0);
// Mods from this app know the exact version they came from, others only the day they were installed.
export const isOld = (m, c) => (m.posted ? c.updated > m.posted : Boolean(m.updated) && day(c.updated) > m.updated);

const pageOf = (m) => known.get(modID(m.url));
export const hasUpdate = (m) => { const c = pageOf(m); return Boolean(c) && isOld(m, c); };
export const updates = () => state.mods.filter(hasUpdate);
// Mods without a page were added by hand, so there is nothing to look for.
export const isOwn = (m) => !modID(m.url);
const isGone = (m) => !isOwn(m) && known.get(modID(m.url)) === null;
const only = { news: hasUpdate, own: isOwn, gone: isGone, broken: (m) => isBroken(m) }; // what the buttons above the mods narrow the list down to
export const wanted = (m) => !only[state.only] || only[state.only](m);

const ids = () => [...new Set(state.mods.map((m) => modID(m.url)).filter(Boolean))];
export function learn(cards, asked = ids()) {
  for (const id of asked) known.set(id, null);
  for (const c of cards) known.set(c.id, c);
}

function redraw() {
  if (state.view === "mods" && !state.mod) { if (!$(".context")) state.refill?.(); } else renderPane();
  const n = updates().length;
  $("#news").textContent = n;
  $("#news").hidden = !n;
  if (state.mod) $("#version")?.replaceWith(versionNote(state.mod.mod));
}
// After the list of mods changed: badges follow, and new mods are looked up too.
export function followMods() {
  const n = updates().length;
  $("#news").textContent = n;
  $("#news").hidden = !n;
  if (at && !busy && ids().some((id) => !known.has(id))) check().catch(() => {});
}

async function check() {
  busy = true;
  failed = "";
  redraw();
  try {
    const asked = ids();
    learn(await api("gb/installed?fresh=1"), asked);
    at = Date.now();
  } catch (e) { failed = e.message; throw e; } finally { busy = false; redraw(); }
}

const count = (n) => n + (n === 1 ? " mod has an update." : " mods have an update.");
const showThem = () => ({ label: "Show", run: guard(async () => { if (!(await leave())) return; state.only = "news"; state.search = ""; await go("mods", ""); }) });

// At every start. Without internet it tries a few more times and says nothing.
export async function checkAtStart() {
  if (!state.mods.length) return;
  try {
    await check();
    const n = updates().length;
    if (n) toast(count(n), showThem());
  } catch { if (++again < 4) setTimeout(() => { if (!at && !busy) checkAtStart(); }, again * 30000); }
}

export async function checkNow() {
  if (busy) return;
  await load();
  await check();
  const n = updates().length, gone = state.mods.filter(isGone).length, all = state.mods.filter((m) => !isOwn(m)).length - gone;
  toast((n ? count(n) : all ? "No updates. " + (all === 1 ? "The mod" : "All " + all + " mods") + " from GameBanana " + (all === 1 ? "is" : "are") + " up to date." : "None of your mods has a GameBanana page to check.") +
    (gone && all ? " The page of " + gone + (gone === 1 ? " mod" : " mods") + " is gone." : ""), n ? showThem() : null);
}

/* ---------- what is shown ---------- */

export const checkButton = () => el("button", {
  class: "with", id: "check", disabled: busy, onclick: guard(checkNow),
  title: failed ? "The last check did not work: " + failed : at ? "Last checked at " + new Date(at).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" }) : null,
}, icon("refresh"), busy ? "Checking\u2026" : "Check for updates");

export function newsButtons(fill) {
  const button = (kind, text, title) => {
    const n = state.mods.filter(only[kind]).length, on = state.only === kind;
    if (!n && on) state.only = "";
    return n ? el("button", { class: "only-" + kind, "aria-pressed": String(on), title: on ? "Show all mods" : title, onclick: () => { state.only = on ? "" : kind; fill(); } }, text(n)) : "";
  };
  return [button("news", (n) => n + (n === 1 ? " update" : " updates"), "Show only mods with an update"),
    button("own", (n) => n + " added by you", "Show only mods that did not come from GameBanana"),
    button("gone", (n) => n + (n === 1 ? " page is gone" : " pages are gone"), "Show only mods whose GameBanana page is gone, so they can\u2019t be checked"),
    button("broken", (n) => n + " broken", "Show only mods that you marked as broken")];
}

export const updateTag = (m) => (hasUpdate(m) ? el("span", { class: "tagged update" }, "Update available") : null);
export const updateButton = (m) => (hasUpdate(m) ? el("button", { class: "get", "aria-label": "Update " + m.name, onclick: guard(() => update(m)) }, "Update") : null);

export async function update(m) {
  const c = pageOf(m);
  if (c) await startInstall(c.id, 0, c, m.id);
}

// The line about the version on the page of a mod.
export function versionNote(m) {
  const box = el("div", { id: "version" });
  if (hasUpdate(m)) {
    box.className = "note";
    box.append(el("span", {}, "The author posted a new version on " + new Date(pageOf(m).updated * 1000).toLocaleDateString(undefined, { day: "numeric", month: "long", year: "numeric" }) + "."),
      el("button", { onclick: guard(async () => { if (await leave()) await update(m); }) }, "Update"));
  } else if (isGone(m)) {
    box.append(el("p", { class: "dim" }, "The GameBanana page of this mod is gone, so it can\u2019t be checked for updates."));
  }
  return box;
}
