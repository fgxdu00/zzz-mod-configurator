// The app's own XXMI: setting it up, copying mods into it, starting the game.
import { ask, guard, leave, load, render, show, state, toast } from "./app.js";
import { size } from "./browse.js";
import { $, api, dialog, el } from "./ui.js";

const flairx = "Paste the path of the other mod manager or of its Mods folder";
let loader = null, open = false;

// What the user has to do so that the game loads a change. Nothing, if the game is closed or loads it by itself.
export function inGame() {
  if (!loader?.own) return " Press F10 in game.";
  if (!loader.playing.running) return "";
  if (!loader.reload || (!loader.listens && !loader.admin) || loader.playing.minimized) return " Press F10 in game.";
  if (!loader.listens) return " It loads when you go back to the game.";
  return " The game is loading it.";
}

// Keeps the buttons in the left pane up to date.
export async function refreshLoader() {
  loader = await api("xxmi");
  const busy = loader.job?.state === "running", play = $("#play");
  play.lastChild.textContent = busy ? "Setting up XXMI…" : loader.installed ? "Play" : "Set up XXMI";
  play.classList.toggle("ready", loader.installed && !busy);
  play.hidden = false;
  $("#loader").hidden = !loader.update || busy;
  $("#game").hidden = !loader.listens;
  return loader;
}

export function startPlay() {
  $("#play").addEventListener("click", guard(async () => {
    await refreshLoader();
    if (loader.job?.state === "running") return progress();
    if (loader.installed) return play(); else return setUp();
  }));
  $("#loader").addEventListener("click", guard(update));
  $("#again").addEventListener("click", guard(async () => { await api("game", { reload: true }); toast("The game is loading the mods again."); }));
  $("#hide").addEventListener("click", guard(async () => { await api("game", { reload: false }); toast("Character mods are switched in the game. Press it again to switch them back."); }));
}

// Windows does not ask again if the app itself runs as administrator.
const permission = () => (loader.admin ? "" : " Windows asks for permission first.");

async function play() {
  if (!(await leave())) return;
  if (!loader.own) {
    if (!(await ask("Play with the app's own mods?", "The list now shows mods from another folder. The game loads only the mods in " + loader.mods + ".", "Show these and play"))) return;
    await api("xxmi/own", {});
    await load();
    await render();
  }
  await api("play", {});
  toast(loader.skip ? "The game is starting." + permission() : "XXMI is opening." + permission() + " Then press Start in its window.");
}

async function update() {
  await api("play", { update: true });
  toast("XXMI is opening to update itself." + permission());
}

// What would be copied from a folder, in words.
function amount(s) {
  const n = s.mods === 1 ? "1 mod" : s.mods + " mods";
  if (!s.mods && !s.bytes) return "Every mod there is here already.";
  return n + ", " + size(s.bytes) + (s.have ? ". " + s.have + " more are here already and stay as they are" : "")
    + (s.free >= 0 ? ". Free space: " + size(s.free) : "") + ".";
}

async function setUp() {
  const copy = el("input", { type: "checkbox", checked: true }), info = el("p", { class: "dim" }, "Counting the mods…");
  const from = el("input", { type: "text", "aria-label": "Folder to copy mods from", placeholder: flairx });
  const look = async () => {
    try {
      const s = await api("xxmi/look?dir=" + encodeURIComponent(from.value));
      from.value = s.dir;
      info.textContent = amount(s);
    } catch (e) { info.textContent = from.value ? e.message + "." : "Paste a path above, or take the tick away to start without mods."; }
  };
  from.addEventListener("change", look);
  copy.addEventListener("change", () => { from.disabled = !copy.checked; });
  look();
  const yes = await new Promise((done) => show(false, "Set up XXMI", [
    el("p", {}, "XXMI is the free loader that puts mods into the game. The app downloads it from its official GitHub pages (about 65 MB), checks the signatures and installs it in its own folder:"),
    el("p", { class: "file" }, loader.dir),
    el("label", { class: "check" }, copy, "Copy my mods from this folder"),
    el("div", { class: "line wide" }, from), info,
    el("p", { class: "dim" }, "The originals are only read and stay where they are. What is on or off, looks saved in game and XXMI's settings come along. From then on, both folders are separate."),
  ], (close) => [el("button", { onclick: () => close(false) }, "Cancel"), el("button", { class: "main", onclick: () => close(true) }, "Set up")], done));
  if (!yes) return;
  if (copy.checked && !from.value) { toast("Choose the folder to copy mods from.", null, true); return; }
  await api("xxmi/setup", { install: true, from: copy.checked ? from.value : "" });
  progress();
}

// Follows the setup. Closing the dialog does not stop it.
async function progress() {
  if (open) return;
  open = true;
  const stage = el("p", {}, "Starting"), bar = el("progress", { "aria-label": "Setup" }), info = el("p", { class: "dim" });
  show(true, "Setting up XXMI", [stage, bar, info], (close) => [
    el("button", { onclick: guard(() => api("xxmi/stop", {})) }, "Stop"),
    el("button", { class: "main", onclick: () => close() }, "Hide")], () => { open = false; });
  for (;;) {
    let job;
    try { job = (await refreshLoader()).job; } catch { return; }
    if (job.state === "running") {
      stage.textContent = job.stage;
      if (job.total > 0) { bar.max = job.total; bar.value = job.done; info.textContent = size(job.done) + " of " + size(job.total); }
      else { bar.removeAttribute("value"); info.textContent = ""; }
      await new Promise((r) => setTimeout(r, 500));
      if (open) continue;
      return follow();
    }
    if (open) dialog.close();
    return finished(job);
  }
}

// Waits for the end without a dialog.
async function follow() {
  for (;;) {
    await new Promise((r) => setTimeout(r, 1000));
    if (open) return;
    try {
      const { job } = await refreshLoader();
      if (job.state !== "running") return finished(job);
    } catch { return; }
  }
}

const finished = (job) => guard(async () => {
  if (job.state === "failed") { toast(job.error[0].toUpperCase() + job.error.slice(1) + ".", null, true, 30000); return; }
  if (job.state === "stopped") { toast("Stopped. What was copied so far stays, and the next time goes on from there."); return; }
  await load();
  state.view = "mods";
  state.mod = null;
  await render();
  toast("Ready. The app now has its own XXMI and " + state.mods.length + " mods. Press Play to start the game.", null, false, 20000);
})();

/* ---------- its part of the settings ---------- */

export async function loaderSettings() {
  const l = await refreshLoader();
  if (!l.installed) {
    return el("div", { class: "setting" }, el("h3", {}, "XXMI"),
      el("p", { class: "dim" }, "With its own XXMI, the app starts the game with mods by itself and needs no other mod manager."),
      el("div", {}, el("button", { class: "main", onclick: guard(async () => { if ((await refreshLoader()).job?.state === "running") progress(); else await setUp(); }) }, "Set up XXMI")));
  }
  const part = (name, have, now) => el("div", {}, name + " " + have + (now && now !== have && l.update ? ", newest " + now : ""));
  const from = el("input", { type: "text", "aria-label": "Folder to copy mods from", placeholder: flairx });
  return el("div", { class: "setting" }, el("h3", {}, "XXMI"),
    el("label", { class: "check" }, el("input", {
      type: "checkbox", checked: l.skip,
      onchange: guard(async (e) => { await api("xxmi/skip", { on: e.target.checked }); await refreshLoader(); }),
    }), "Skip XXMI launcher"),
    el("p", { class: "dim" }, "On: Play starts the game right away. If XXMI found an update the last time, it asks about it first. Off: the XXMI window opens, updates itself and starts the game when you press Start."),
    el("label", { class: "check" }, el("input", { type: "checkbox", checked: l.reload, onchange: guard(async (e) => { await api("xxmi/tune", { reload: e.target.checked }); await refreshLoader(); }) }), "Load changes in the running game by itself"),
    el("p", { class: "dim" }, "When you change mods here while the game is running, the app presses F10 for you. " + (l.admin ? "The app runs as administrator, so this also works while you play." : "As a regular user it can do that only while its own window is in front. To load mods while you play, let it run as administrator in Settings, General.") + " The game must not be minimized."
      + (l.playing.running && l.own && !l.listens ? " This works after the next start of the game." : "")),
    el("label", { class: "check" }, el("input", { type: "checkbox", checked: l.cache, onchange: guard(async (e) => { await api("xxmi/tune", { cache: e.target.checked }); await refreshLoader(); }) }), "Keep a shader cache"),
    el("p", { class: "dim" }, "Sets cache_shaders in d3dx.ini, so mods stutter less while they load. It counts from the next start of the game."),
    el("div", { class: "dim" }, part("XXMI Launcher", l.versions.launcher, l.latest.launcher), part("XXMI library", l.versions.library, l.latest.library), part("ZZMI", l.versions.zzmi, l.latest.zzmi),
      l.game ? el("div", {}, "Game: " + l.game) : null),
    el("div", { class: "line wrap" },
      l.update ? el("button", { class: "main", onclick: guard(update) }, "Update XXMI") : el("button", {
        onclick: guard(async () => { await api("xxmi/check", {}); const n = await refreshLoader(); await render(); toast(n.update ? "There is an update for XXMI." : "XXMI is up to date."); }),
      }, "Check for updates"),
      el("button", { onclick: guard(() => api("open", { what: "xxmi" })) }, "Open folder"),
      el("button", {
        onclick: guard(async () => {
          if (!(await ask("Repair XXMI?", "The app downloads the newest official version again and replaces XXMI's own files. Mods and settings stay as they are.", "Repair"))) return;
          await api("xxmi/setup", { install: true, from: "" });
          progress();
        }),
      }, "Repair")),
    l.own ? null : el("div", { class: "line wrap" }, el("span", {}, "The list shows mods from another folder now."),
      el("button", { onclick: guard(async () => { await api("xxmi/own", {}); await load(); await render(); }) }, "Show the app's own mods")),
    el("form", {
      class: "line", onsubmit: guard(async (e) => {
        e.preventDefault();
        const s = await api("xxmi/look?dir=" + encodeURIComponent(from.value || "?"));
        if (!s.mods && !s.bytes) { toast(amount(s)); return; }
        if (!(await ask("Copy these mods?", amount(s) + " The originals stay where they are.", "Copy"))) return;
        await api("xxmi/setup", { install: false, from: s.dir });
        progress();
      }),
    }, from, el("button", {}, "Copy mods from there")));
}
