// The page with all downloads, their speed and the room on the disks.
import { api, el, icon, main } from "./ui.js";
import { binButton, dropMenu, guard, load, onOff, removeMods, state } from "./app.js";
import { again, drop, openPage, rate, reinstall, retry, showInstalled, size, watch } from "./browse.js";
import { addMod } from "./add.js";
import { isBroken, setBroken } from "./broken.js";
import { isFavorite, setFavorite } from "./favorites.js";
import { hasUpdate, isOwn, updateButton, updatePreviews } from "./updates.js";
import { openSettings } from "./settings.js";

const speed = (n) => (n / 1e6).toFixed(n < 1e7 ? 1 : 0) + " MB/s";
function left(s) {
  if (!Number.isFinite(s)) return "";
  const m = Math.floor(s / 60), h = Math.floor(m / 60);
  return h ? h + " h " + (m % 60) + " min left" : m ? m + " min " + Math.floor(s % 60) + " s left" : Math.max(1, Math.round(s)) + " s left";
}
const act = (path, id) => guard(async () => { await api("downloads/" + path, { id }); watch(); tick(); });
const move = (id, before) => guard(async () => { await api("downloads/move", { id, before }); watch(); await tick(); });
let line = []; // the ids of the queue, in order
let dragged = 0;
// Where a download has to go: one up, one down, to the front.
const up = (id) => line[line.indexOf(id) - 1], down = (id) => line[line.indexOf(id) + 2] || 0;
const names = { waiting: "Waiting", paused: "Paused", unpacking: "Unpacking", downloading: "Downloading", failed: "Failed" };
const button = (shape, text, run) => el("button", { class: "tool", title: text, "aria-label": text, onclick: run }, icon(shape));

// The installed mod of a finished download, or the one that a running download replaces.
const modOf = (d) => { const key = d.state === "done" ? d.key : d.old; return key ? state.mods.find((m) => m.key === key) : null; };
// A row is made again when one of these changes. The rest is written into it.
const looks = (d) => { const m = modOf(d); return [d.state, Boolean(d.retry), d.picture, d.on, m?.id, m && hasUpdate(m), m && isFavorite(m), m && isBroken(m)].join("|"); };
// Makes the row again, also if nothing changed, and keeps the focus on the same button.
async function redo(id, label) {
  const find = () => document.querySelector(".load[data-id=\"" + id + "\"]");
  if (find()) find().dataset.looks = "";
  await tick();
  if (label) [...find()?.querySelectorAll("button") || []].find((n) => n.ariaLabel === label)?.focus({ preventScroll: true });
}

// Enable or disable: the installed mod itself, or what happens after installing.
function onSwitch(d, m) {
  if (m) return onOff(m, () => redo(d.id, m.name + " enabled"));
  const label = "Enable " + d.name + " after installing";
  return el("button", { class: "switch", role: "switch", "aria-checked": String(d.on), "aria-label": label, title: d.on ? "Install it disabled" : "Enable it right after installing",
    onclick: async (e) => {
      e.currentTarget.disabled = true;
      await guard(() => api("downloads/want", { id: d.id, on: !d.on }))();
      await redo(d.id, label);
    } }, el("span", { class: "track" }), el("span", {}, d.on ? "Will be enabled" : "Will be disabled"));
}

function keys(d, more) {
  const m = modOf(d), site = d.mod > 0;
  const bin = (text) => el("button", { class: "bin", title: text, "aria-label": text + ": " + d.name, onclick: guard(async () => { await drop(d.id); tick(); }) }, icon("bin"));
  if (d.state === "done") {
    if (!m) return [site ? el("button", { onclick: guard(async () => { await retry(d.id); tick(); }) }, "Install again") : null, el("button", { onclick: guard(() => openSettings("backups")) }, "Backups"), more];
    return [onSwitch(d, m), hasUpdate(m) ? updateButton(m) : isOwn(m) ? el("button", { title: "Replace it with a newer version from your own files", onclick: guard(() => addMod(m)) }, "Add newer version")
      : el("button", { title: again, onclick: guard(async () => { await reinstall(m); tick(); }) }, "Reinstall"),
    el("button", { onclick: guard(() => showInstalled(d.key)) }, "Show"), binButton(m.name, async () => { try { await removeMods([m]); } finally { await redo(d.id); } }), more];
  }
  return [onSwitch(d, m),
    d.state === "paused" ? button("play", "Resume", act("resume", d.id)) : site && (d.state === "downloading" || d.state === "waiting") ? button("pause", "Pause", act("pause", d.id)) : null,
    (d.state === "failed" || d.retry) && site ? el("button", { onclick: guard(async () => { await retry(d.id); tick(); }) }, "Try again") : null,
    site && d.state !== "unpacking" ? button("refresh", "Start over: delete what is loaded and load it again", act("over", d.id)) : null,
    bin(d.state === "failed" ? "Take off the list and delete what was loaded" : "Cancel and delete what was loaded"), more];
}

function row(d) {
  const mod = modOf(d);
  const queued = d.mod > 0 && d.state !== "done" && d.state !== "failed" && d.state !== "unpacking";
  const more = dropMenu("", "", "\u22ef", [queued ? [["Download first", false, () => move(d.id, line[0])()], ["Move to the end", false, () => move(d.id, 0)()]] : [], [
    d.mod > 0 ? ["Open mod page", false, guard(() => openPage(d.mod))] : null,
    d.mod > 0 ? ["Open in the web browser", false, guard(() => api("web", { url: "https://gamebanana.com/mods/" + d.mod }))] : null,
    mod ? ["Open folder", false, guard(() => api("open", { mod: mod.id }))] : null,
    mod ? [isFavorite(mod) ? "Remove from favorites" : "Add to favorites", false, guard(async () => { await setFavorite(mod, !isFavorite(mod)); tick(); })] : null,
    mod && d.mod > 0 ? ["Update preview", false, guard(async () => { await updatePreviews([mod]); tick(); })] : null,
    mod ? [isBroken(mod) ? "Not broken any more" : "Mark as broken", false, guard(async () => { await setBroken(mod, !isBroken(mod)); tick(); })] : null,
    d.state === "done" ? ["Take off this list", false, guard(async () => { await drop(d.id); tick(); })] : null].filter(Boolean)].filter((g) => g.length));
  more.firstChild.setAttribute("aria-label", "More about " + d.name);
  const busy = d.state !== "done" && d.state !== "failed";
  const step = (shape, text, to) => el("button", { class: "quiet", "data-step": shape, title: text, "aria-label": text + ": " + d.name, onclick: guard(async () => {
    await move(d.id, to(d.id))();
    const n = document.querySelector(".load[data-id=\"" + d.id + "\"]"); // keep the focus for the next press
    (n?.querySelector("[data-step=" + shape + "]:not(:disabled)") || n?.querySelector("[data-step]:not(:disabled)"))?.focus();
  }) }, icon(shape));
  const order = queued ? el("div", { class: "order", title: "Drag to change the order" }, step("up", "Move up", up), el("span", { "data-t": "place" }), step("down", "Move down", down)) : null;
  return el("div", { class: "issue load" + (queued ? " queued" : ""), draggable: queued ? "true" : null,
    ondragstart: (e) => { dragged = d.id; e.dataTransfer.effectAllowed = "move"; e.dataTransfer.setData("text/plain", d.name); e.currentTarget.classList.add("drag"); },
    ondragend: (e) => { dragged = 0; e.currentTarget.classList.remove("drag"); for (const n of document.querySelectorAll(".load")) n.classList.remove("over", "under"); },
    ondragover: (e) => {
      if (!dragged || !queued) return;
      e.preventDefault(); e.stopPropagation();
      const n = e.currentTarget, r = n.getBoundingClientRect(), below = e.clientY > r.top + r.height / 2;
      n.classList.toggle("over", !below); n.classList.toggle("under", below);
    },
    ondragleave: (e) => { if (!e.currentTarget.contains(e.relatedTarget)) e.currentTarget.classList.remove("over", "under"); },
    ondrop: (e) => {
      if (!dragged || !queued) return;
      e.preventDefault(); e.stopPropagation();
      const from = dragged, below = e.currentTarget.classList.contains("under"), rest = line.filter((x) => x !== from), to = below ? rest[rest.indexOf(d.id) + 1] || 0 : d.id;
      dragged = 0;
      if (from !== d.id) move(from, to)();
    }, "data-id": d.id, "data-state": d.state, "data-looks": looks(d) }, order,
    el("div", { class: "shotbox" }, d.picture ? el("img", { src: d.picture, alt: "", class: d.adult && state.blur ? "blur" : null }) : null),
    el("div", { class: "about" }, el("h3", {}, d.name),
      busy ? el("progress", { max: 1, "aria-label": d.name }) : null,
      el("p", { class: d.state === "failed" ? "bad" : "dim", "data-t": "now" }),
      busy ? el("p", { class: "dim facts" }, el("span", {}, icon("download"), el("span", { "data-t": "got" })), el("span", {}, icon("disk"), el("span", { "data-t": "written" }))) : null),
    el("div", { class: "keys" }, keys(d, d.mod > 0 || mod || d.state === "done" ? more : null)));
}

function write(n, d) {
  const put = (k, text) => { const t = n.querySelector("[data-t=" + k + "]"); if (t && t.textContent !== text) t.textContent = text; };
  const all = d.total || d.size, part = d.state === "unpacking" ? 0 : d.got / all, by = d.state === "downloading" ? rate(d) : 0, still = d.state === "downloading" && d.quiet >= 5;
  put("now", d.state === "failed" ? d.error[0].toUpperCase() + d.error.slice(1) + "." : d.state === "done" ? (d.again ? "Reinstalled" : d.update ? "Updated" : d.mod < 0 ? "Added" : "Installed") + (d.size ? ", " + size(d.size) : "") + (modOf(d) ? "" : ". It is not in the mods folder any more.")
    : [d.retry ? "GameBanana\u2019s server is not answering. Next try in " + left(d.retry).replace(" left", "") : still ? "Waiting for GameBanana\u2019s server" : names[d.state], all && d.state !== "unpacking" ? Math.floor(part * 100) + "%" : "", by ? speed(by) : "", by ? left((d.total - d.got) / by) : ""].filter(Boolean).join("  \u00b7  "));
  put("place", String(line.indexOf(d.id) + 1));
  for (const [k, off] of [["up", line[0] === d.id], ["down", line[line.length - 1] === d.id]]) { const b = n.querySelector("[data-step=" + k + "]"); if (b) b.disabled = off; }
  put("got", "Downloaded " + (d.state === "unpacking" ? size(d.size) : (d.got ? size(d.got) : "0")) + (all && d.state !== "unpacking" ? " of " + size(all) : ""));
  put("written", "Written " + (d.written ? size(d.written) : "0"));
  const bar = n.querySelector("progress");
  if (bar) { if (d.state === "unpacking" || d.state === "downloading" && !all) bar.removeAttribute("value"); else bar.value = all ? part : 0; }
}

// A line of the last minute. Its top is the fastest second.
function graph(kind, list) {
  const ns = "http://www.w3.org/2000/svg", s = document.createElementNS(ns, "svg"), top = Math.max(1, ...list);
  s.setAttribute("viewBox", "0 0 118 44"); s.setAttribute("preserveAspectRatio", "none"); s.setAttribute("class", "graph " + kind); s.setAttribute("aria-hidden", "true");
  const at = [...Array(60 - list.length).fill(0), ...list].map((v, i) => i * 2 + "," + (42 - v / top * 39).toFixed(1));
  for (const [tag, points] of [["polygon", "0,44 " + at.join(" ") + " 118,44"], ["polyline", at.join(" ")]]) {
    const p = document.createElementNS(ns, tag); p.setAttribute("points", points); s.append(p);
  }
  return s;
}

let tick = async () => {};
const looked = new Set();
export async function renderDownloads() {
  const groups = { now: el("div"), done: el("div") }, tools = el("div", { class: "keys" }), empty = el("p", { class: "empty" }, "Nothing is downloading. Mods you install in Browse show up here and load one after the other.");
  const doneHead = el("div", { class: "line split finished" }, el("h3", {}, "Finished"), el("button", { class: "quiet", onclick: act("clear", 0) }, "Clear the list"));
  const net = el("div"), disk = el("div"), drives = el("div");
  const page = el("div", { class: "loads" }, el("div", { class: "head" }, el("h2", {}, "Downloads"), el("span", { class: "grow" }), tools,
    button("settings", "Download settings", guard(() => openSettings("browse"))), button("folder", "Open the mods folder", guard(() => api("open", { what: "mods" })))),
  el("div", {}, empty, groups.now, doneHead, groups.done),
  el("aside", {}, el("h3", {}, "Speed"), net, disk, el("h3", {}, "Disk space"), drives));
  main.replaceChildren(page);

  function fill(box, list) {
    const have = new Map([...box.children].map((n) => [n.dataset.id, n]));
    list.forEach((d, i) => {
      let n = have.get(String(d.id));
      have.delete(String(d.id));
      if (!n || n.dataset.looks !== looks(d)) { const fresh = row(d); if (n) n.replaceWith(fresh); n = fresh; }
      write(n, d);
      if (box.children[i] !== n) box.insertBefore(n, box.children[i] || null);
    });
    for (const n of have.values()) n.remove();
  }
  const chart = (box, shape, kind, text, list) => box.replaceChildren(el("div", { class: "rate" }, el("div", {}, el("strong", {}, icon(shape), text), el("span", { class: "dim" }, speed(list[list.length - 1] || 0))), graph(kind, list)));

  tick = async () => {
    if (!page.isConnected || dragged) return;
    const [ds, seconds] = await Promise.all([api("downloads"), api("traffic")]);
    if (!page.isConnected || dragged) return;
    // A mod that was just installed may not be in the list of mods yet.
    const lost = ds.filter((d) => d.state === "done" && !modOf(d) && !looked.has(d.id));
    if (lost.length) { for (const d of lost) looked.add(d.id); await load(); if (!page.isConnected || dragged) return; }
    // The queue in its order. What is unpacked now and mods from the user's own files come before it, failed ones after it.
    const rank = (d) => d.state === "failed" ? 2 : d.state === "unpacking" || d.mod < 0 ? 0 : 1;
    const now = ds.filter((d) => d.state !== "done").sort((x, y) => rank(x) - rank(y)), done = ds.filter((d) => d.state === "done").reverse();
    line = now.filter((d) => rank(d) === 1).map((d) => d.id);
    fill(groups.now, now);
    fill(groups.done, done);
    empty.hidden = now.length > 0 || done.length > 0;
    doneHead.hidden = !done.length;
    const runs = now.some((d) => d.mod > 0 && (d.state === "downloading" || d.state === "waiting")), rests = now.some((d) => d.state === "paused"), mode = runs + "/" + rests + "/" + now.length;
    if (tools.dataset.mode !== mode) {
      tools.dataset.mode = mode;
      tools.replaceChildren(...(now.length > 1 ? [runs ? el("button", { onclick: act("pause", 0) }, "Pause all") : "", rests ? el("button", { onclick: act("resume", 0) }, "Resume all") : ""] : []));
    }
    chart(net, "download", "net", "Download", seconds.map((t) => t.net));
    chart(disk, "disk", "write", "Written", seconds.map((t) => t.disk));
  };
  const room = async () => {
    const { drives: list, mods } = await api("drives");
    drives.replaceChildren(...list.map((d) => {
      const own = mods.toLowerCase().startsWith(d.path.toLowerCase()), part = 1 - d.free / d.total;
      return el("div", { class: "drive" }, el("div", { class: "line split" }, el("strong", {}, (d.name || "Local disk") + " (" + d.path.slice(0, 2) + ")"), el("span", { class: "dim" }, size(d.free) + " free of " + size(d.total))),
        el("progress", { class: "disk" + (part > 0.9 ? " full" : ""), max: 1, value: part, "aria-label": "Used" }),
        own ? [el("p", { class: "dim" }, "Mods are installed here:"), el("div", { class: "line" }, el("span", { class: "path", title: mods }, mods), el("button", { onclick: guard(() => openSettings("general")) }, "Change"))] : null);
    }));
  };
  await Promise.all([tick(), room()]);
  const often = setInterval(() => { if (page.isConnected) tick().catch(() => {}); else clearInterval(often); }, 700);
  const seldom = setInterval(() => { if (page.isConnected) room().catch(() => {}); else clearInterval(seldom); }, 10000);
}
