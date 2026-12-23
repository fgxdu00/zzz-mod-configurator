// The settings, on tabs, and the backups.
import { api, el, main } from "./ui.js";
import { ask, go, guard, load, render, state, toast, undo } from "./app.js";
import { applySettings, size } from "./browse.js";
import { loaderSettings } from "./play.js";

const tabs = { general: ["General", general], game: ["Game", async () => [await loaderSettings()]], browse: ["Browse", browse], backups: ["Backups", backups] };
let tab = "general";

export async function openSettings(name) { tab = name; await go("settings"); }

export async function renderSettings() {
  const body = await tabs[tab][1](), names = Object.keys(tabs), at = tab;
  const open = (name) => guard(async () => { tab = name; await render(); main.querySelector("[role=tab][aria-selected=true]")?.focus({ preventScroll: true }); })();
  main.replaceChildren(el("div", { class: "page" }, el("h2", {}, "Settings"),
    el("div", { class: "tabs", role: "tablist", "aria-label": "Settings" }, names.map((n) => el("button", {
      role: "tab", id: "tab-" + n, "aria-selected": String(n === at), "aria-controls": "tab-body", tabindex: n === at ? null : -1, onclick: () => open(n),
      onkeydown: (e) => { const by = { ArrowRight: 1, ArrowLeft: -1 }[e.key]; if (by && !e.altKey) { e.preventDefault(); open(names[(names.indexOf(n) + by + names.length) % names.length]); } },
    }, tabs[n][0]))),
    el("div", { role: "tabpanel", id: "tab-body", "aria-labelledby": "tab-" + at }, body)));
}

const part = (title, ...rest) => el("div", { class: "setting" }, el("h3", {}, title), rest);
const tick = (text, checked, run) => el("label", { class: "check" }, el("input", { type: "checkbox", checked, onchange: guard((e) => run(e.target.checked)) }), text);

async function general() {
  const { settings, dataDir } = await api("settings");
  const dir = el("input", { type: "text", value: settings.modsDir, "aria-label": "Mods folder", placeholder: "Paste the path of your mod manager or Mods folder" });
  return [
    el("form", {
      class: "setting", onsubmit: guard(async (e) => {
        e.preventDefault(); await api("folder", { dir: dir.value }); await load(); state.view = "mods"; await render();
        toast("Found " + state.mods.length + " mods.");
      }),
    }, el("h3", {}, "Mods folder"), el("div", { class: "line" }, dir, el("button", { class: "main" }, "Use this folder")),
      el("p", { class: "dim" }, "The app only changes .ini files inside this folder. Enabling or disabling a mod renames its folder, the same way FlairX does it.")),
    part("Pictures", tick("Blur pictures of mods marked NSFW", settings.blurNsfw, async (on) => { await api("blur", { on }); state.blur = on; })),
    part("App data", el("p", { class: "dim" }, "Settings, presets, history and backups are in " + dataDir),
      el("div", {}, el("button", { onclick: guard(() => api("open", { what: "data" })) }, "Open folder"))),
  ];
}

function downloads(s) {
  const count = el("select", { disabled: Boolean(s.oneConnection), onchange: guard(() => api("connections", { count: Number(count.value) })) },
    [1, 2, 4, 6, 8, 12, 16].map((n) => el("option", { value: n, selected: n === (s.connections || 16) }, n)));
  return part("Downloads", tick("Fast download", !s.oneConnection, async (on) => { await api("connections", { fast: on }); count.disabled = !on; }),
    el("p", { class: "dim" }, "Uses several connections for each file. GameBanana often sends only a little per second over one."),
    el("label", { class: "pick" }, el("span", {}, "Max connections"), count));
}

async function browse() {
  const { settings } = await api("settings");
  const set = (change) => async (on) => { await api("browse", change(on)); applySettings((await api("settings")).settings); };
  return [
    downloads(settings),
    part("Mods to show", tick("Hide adult mods", Boolean(settings.hideAdult), set((on) => ({ hideAdult: on })))),
    part("Installing", tick("Enable new mods right after installing", Boolean(settings.enableNew), set((on) => ({ enableNew: on }))),
      el("p", { class: "dim" }, "You can still choose for each mod.")),
    part("Browsing history", tick("Remember the mods I view and install", !settings.noVisits, set((on) => ({ noVisits: !on }))),
      el("p", { class: "dim" }, "They are listed under History, only on this PC. Switching this off keeps what is there already.")),
  ];
}

/* ---------- backups ---------- */

const times = [[0, "Forever"], [90, "90 days"], [30, "30 days"], [7, "7 days"], [1, "1 day"]], sizes = [[0, "No limit"], [50, "50 GB"], [20, "20 GB"], [10, "10 GB"], [5, "5 GB"]];
const amount = (n) => n + (n === 1 ? " backup" : " backups");

async function backups() {
  const [{ settings }, list] = await Promise.all([api("settings"), api("backups")]);
  const now = { modDays: settings.keepMods || 0, configDays: settings.keepConfigs || 0, maxGB: settings.keepGB || 0 };
  const choice = (label, key, options) => {
    const box = el("select", { onchange: guard(async () => {
      const next = { ...now, [key]: Number(box.value) };
      try {
        const { count, size: bytes } = await api("backups/keep", { ...next, try: true });
        if (count && !(await ask("Delete older backups?", "This setting deletes " + amount(count) + " now (" + size(bytes) + "). You can\u2019t undo those changes afterwards. Your installed mods stay as they are.", "Delete"))) { box.value = now[key]; return; }
        await api("backups/keep", next);
      } catch (e) { box.value = now[key]; throw e; }
      await render();
      toast("Saved.");
    }) }, options.map(([v, text]) => el("option", { value: v }, text)));
    box.value = now[key];
    return el("label", { class: "pick" }, el("span", {}, label), box);
  };
  const sum = (some) => some.reduce((n, b) => n + b.size, 0), mods = list.filter((b) => b.mod && b.size), configs = list.filter((b) => !b.mod);
  const drop = (some, title, text) => guard(async () => {
    if (!(await ask(title, text + " Your installed mods stay as they are.", "Delete"))) return;
    try { await api("backups/delete", { ids: some.map((b) => b.id) }); } finally { await render(); }
    toast(some.length === 1 ? "Backup deleted." : "Backups deleted.");
  });
  const row = (b) => el("div", { class: "issue" }, el("div", { class: "line split" }, el("div", {}, el("h3", {}, b.title),
    el("p", { class: "dim" }, [new Date(b.time).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" }), b.size ? size(b.size) : "", b.undone ? "undone" : ""].filter(Boolean).join(", "))),
    el("div", { class: "keys" }, b.undone ? null : el("button", { onclick: guard(() => undo(b)) }, "Undo"),
      el("button", { class: "quiet", onclick: drop([b], "Delete this backup?", "You can\u2019t undo \u201c" + b.title + "\u201d afterwards.") }, "Delete"))),
    b.paths.length ? el("details", {}, el("summary", {}, b.mod ? "Whole mod" : b.paths.length === 1 ? "1 file" : b.paths.length + " files"), el("div", { class: "items" }, b.paths.map((p) => el("div", {}, p)))) : null);
  let shown = 30;
  const rows = el("div"), fill = () => rows.replaceChildren(...list.slice(0, shown).map(row), list.length > shown ? el("button", { class: "gap", onclick: () => { shown += 100; fill(); } }, "Show more") : "",
    list.length ? "" : el("p", { class: "empty" }, "No backups yet. They are made by themselves when you change, update or remove a mod."));
  fill();
  return [
    part("How long to keep backups",
      el("p", { class: "dim" }, "Before a mod is changed, updated or removed, the app saves the old version, so you can undo it."),
      choice("Removed mods and old versions", "modDays", times), choice("Most space for those, oldest go first", "maxGB", sizes), choice("Changes to a mod\u2019s settings, such as baking and hotkeys", "configDays", times),
      el("p", { class: "dim" }, "Older ones are deleted when the app starts. Backups from the last 24 hours always stay, so Undo works.")),
    part("Space used", el("p", {}, mods.length + (mods.length === 1 ? " mod, " : " mods, ") + size(sum(mods)) + " and " + configs.length + (configs.length === 1 ? " change" : " changes") + " to settings, " + size(sum(configs))),
      el("div", { class: "line wrap" }, el("button", { onclick: guard(() => api("open", { what: "data" })) }, "Open folder"),
        list.length ? el("button", { class: "remove", onclick: drop(list, "Delete all backups?", "This frees " + size(sum(list)) + ". You can\u2019t undo any earlier change afterwards, and removed mods are gone for good.") }, "Delete all backups") : null)),
    part("Saved changes", rows),
  ];
}
