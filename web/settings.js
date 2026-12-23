// The settings, on tabs, and the backups.
import { api, el, main } from "./ui.js";
import { ask, go, guard, leave, load, render, sinceText, state, toast, undo } from "./app.js";
import { applySettings, size } from "./browse.js";
import { changes, installUpdate, offer } from "./newversion.js";
import { loaderSettings } from "./play.js";

const tabs = { general: ["General", general], game: ["Game", async () => [await loaderSettings()]], browse: ["Browse", browse], backups: ["Backups", backups], updates: ["Updates", updates] };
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
  const { settings, dataDir, isAdmin } = await api("settings");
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
    rights(Boolean(settings.admin), isAdmin),
    part("App data", el("p", { class: "dim" }, "Settings, presets, history and backups are in " + dataDir),
      el("div", {}, el("button", { onclick: guard(() => api("open", { what: "data" })) }, "Open folder"))),
  ];
}

function rights(admin, now) {
  const choice = (text, value) => el("label", { class: "check" }, el("input", { type: "radio", name: "rights", checked: admin === value, onchange: guard(async () => {
    await api("admin", { on: value });
    if (value !== now && await ask("Restart the app now?", value ? "It runs as administrator from the next start. Windows then asks for permission every time you open the app." : "It runs as a regular user from the next start.", "Restart") && await leave()) await api("restart", {});
    else await render();
  }) }), text);
  return part("Rights", choice("Run as a regular user", false), choice("Run as administrator", true),
    el("p", { class: "dim" }, "As administrator, the app loads finished downloads and other changes in the game while you play. Windows does not let a regular user\u2019s app do that, so then they load when you open the app\u2019s window. Windows asks for permission at every start."),
    admin !== now ? el("p", { class: "dim" }, now ? "The app runs as administrator right now." : "The app runs as a regular user right now.") : null);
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

/* ---------- updates of this app ---------- */

const repo = "https://github.com/fgxdu00/zzz-mod-configurator";

const since = (time) => (Date.now() - Date.parse(time) < 60000 ? "just now" : sinceText(Date.parse(time) / 1000));

async function updates() {
  const now = el("div", { class: "setting" }), news = el("div", { class: "setting" }), how = el("div", { class: "setting" }), back = el("div", { class: "setting" });
  const web = (url) => guard(() => api("web", { url }));
  const start = (path, body = {}) => guard(async () => { if (await leave()) await api(path, body); });
  let last = "", timer = 0, hand = false; // hand: the user pressed Check now
  const show = async () => {
    const s = await api("update"), busy = s.checking || s.loading;
    if (hand && !s.checking) { hand = false; offer(s, true); }
    clearTimeout(timer);
    timer = setTimeout(() => { if (now.isConnected) show().catch(() => {}); }, busy ? 400 : 5000);
    const looks = JSON.stringify([s, s.checked && since(s.checked)]);
    if (looks === last) return;
    last = looks;
    const focus = document.activeElement?.textContent, had = now.contains(document.activeElement);
    const check = el("button", { disabled: busy, onclick: guard(async () => { const p = api("update/check", {}); hand = true; show(); try { await p; } finally { await show(); } }) }, "Check now");
    const get = s.newest && !s.ready && !s.loading ? el("button", { class: "main", onclick: guard(() => installUpdate(false)) }, "Update to " + s.newest) : null;
    const text = s.loading ? "Downloading version " + s.newest + ", " + size(s.got) + " of " + size(s.total) : s.checking ? "Looking for a new version\u2026"
      : s.ready ? (s.waiting ? "Version " + s.waiting : "A new version") + " is downloaded. Restart the app to install it, or it is installed at the next start."
      : s.newest ? "Version " + s.newest + " is available." + (s.skipped ? " You went back from it, so it is not installed by itself." : "") : s.checked ? "You have the newest version." : "";
    now.replaceChildren(...[el("h3", {}, "ZZZ Mod Configurator " + s.version), text ? el("p", { role: "status" }, text) : null,
      s.loading ? el("progress", { max: s.total || 1, value: s.got, "aria-label": "Update" }) : null,
      s.error ? el("p", { class: "bad" }, s.error[0].toUpperCase() + s.error.slice(1) + ".") : null,
      el("div", { class: "line wrap" }, s.ready ? el("button", { class: "main", onclick: start("update") }, "Restart now") : null, get, check,
        s.checked ? el("span", { class: "dim" }, "Checked " + since(s.checked)) : null)].filter(Boolean));
    if (had) [...now.querySelectorAll("button")].find((b) => b.textContent === focus)?.focus({ preventScroll: true });
    news.replaceChildren(el("h3", {}, "What\u2019s new"), ...changes(s.news),
      el("div", {}, el("button", { onclick: web(s.news[0]?.page || repo + "/releases") }, s.news.length ? "Open on GitHub" : "All versions on GitHub")));
    how.replaceChildren(el("h3", {}, "New versions"), ...[["", "Install by themselves", "The app looks for a new version when it starts and every few hours, shows what is new, downloads and installs it, and opens again."],
      ["tell", "Only tell me", "The app shows what is new, and you decide when to install it."], ["off", "Don\u2019t look for them", "You can still press Check now."]].map(([v, name, about]) =>
      el("label", { class: "choice" }, el("input", { type: "radio", name: "mode", value: v, checked: s.mode === v, onchange: guard(async () => { await api("update/mode", { mode: v }); if (v !== "off") api("update/check", {}).catch(() => {}); await show(); }) }), el("span", {}, name, el("span", { class: "dim" }, about)))));
    back.hidden = !s.previous;
    back.replaceChildren(el("h3", {}, "Previous version"), el("p", { class: "dim" }, "If something does not work after an update, you can go back. Your mods, settings and backups stay as they are."),
      el("div", {}, el("button", { onclick: guard(async () => {
        if (await ask("Go back to version " + s.previous + "?", "The app restarts. It does not install version " + (s.newest || s.version) + " by itself again, but it takes the next one after it.", "Go back")) await start("update/back")();
      }) }, "Go back to " + s.previous)));
  };
  await show();
  return [now, news, how, back];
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
    part("Automatic backups", tick("Back up mods that are removed or replaced", !settings.noModBackups, async (on) => { await api("backups/auto", { on }); state.noBackups = !on; }),
      el("p", { class: "dim" }, "If this is off, a mod you remove is deleted for good, and so is the old version when you update or reinstall one. The app asks first. Backups that are there already stay until you delete them.")),
    part("How long to keep backups",
      el("p", { class: "dim" }, "The small files for undoing changes to a mod\u2019s settings, such as baking and hotkeys, are always saved."),
      choice("Removed mods and old versions", "modDays", times), choice("Most space for those, oldest go first", "maxGB", sizes), choice("Changes to a mod\u2019s settings, such as baking and hotkeys", "configDays", times),
      el("p", { class: "dim" }, "Older ones are deleted when the app starts. Backups from the last 24 hours always stay, so Undo works.")),
    part("Space used", el("p", {}, mods.length + (mods.length === 1 ? " mod, " : " mods, ") + size(sum(mods)) + " and " + configs.length + (configs.length === 1 ? " change" : " changes") + " to settings, " + size(sum(configs))),
      el("div", { class: "line wrap" }, el("button", { onclick: guard(() => api("open", { what: "data" })) }, "Open folder"),
        list.length ? el("button", { class: "remove", onclick: drop(list, "Delete all backups?", "This frees " + size(sum(list)) + ". You can\u2019t undo any earlier change afterwards, and removed mods are gone for good.") }, "Delete all backups") : null)),
    part("Saved changes", rows),
  ];
}
