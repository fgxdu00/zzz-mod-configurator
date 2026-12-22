// Adds mods from the user's own files: an archive, a folder or loose files, picked or dropped.
import { api, dialog, el, icon, mentioned } from "./ui.js";
import { guard, leave, show, state } from "./app.js";
import { enableNew, folderNames, size, watch } from "./browse.js";

const archive = /\.(zip|7z|rar|tar|tgz|tar\.(gz|bz2|xz))$/i, image = /\.(jpe?g|png|webp|gif)$/i;

/* ---------- which files ---------- */

// An item becomes one mod: { name, files: [[path, File]] }. An archive is renamed to .zip, since
// the app looks at the content and not at the name.
const packed = (f) => ({ name: f.name.replace(archive, ""), files: [["mod.zip", f]] });
function loose(files) {
  if (!files.length) return [];
  const main = files.find((f) => /\.ini$/i.test(f.name)) || files[0];
  return [{ name: main.name.replace(/\.[^.]*$/, ""), files: files.map((f) => [f.name, f]) }];
}
const group = (files) => [...files.filter((f) => archive.test(f.name)).map(packed), ...loose(files.filter((f) => !archive.test(f.name)))];

const fileOf = (entry) => new Promise((ok, no) => entry.file(ok, no));
async function walk(dir, path = "") {
  const out = [], reader = dir.createReader();
  for (;;) { // a folder comes in portions
    const some = await new Promise((ok, no) => reader.readEntries(ok, no));
    if (!some.length) return out;
    for (const e of some) {
      if (e.isDirectory) out.push(...await walk(e, path + e.name + "/")); else out.push([path + e.name, await fileOf(e)]);
    }
  }
}
async function dropped(entries) {
  const files = [], out = [];
  for (const e of entries) if (e.isDirectory) out.push({ name: e.name, files: await walk(e) }); else files.push(await fileOf(e));
  return [...group(files), ...out];
}

function pick(props, use) {
  const input = el("input", { type: "file", hidden: true, ...props, onchange: guard(async () => { const f = [...input.files]; input.remove(); if (f.length) await use(f); }), oncancel: () => input.remove() });
  document.body.append(input);
  input.click();
}
const pickFiles = (use) => pick({ multiple: true }, (f) => use(group(f)));
const pickFolder = (use) => pick({ webkitdirectory: true }, (files) => {
  const name = files[0].webkitRelativePath.split("/")[0];
  return use([{ name, files: files.map((f) => [f.webkitRelativePath.slice(name.length + 1), f]) }]);
});

/* ---------- the window ---------- */

// A click next to the window closes it. The press has to start there too, so that selecting
// text and letting go outside does not.
let closeOutside = null, pressed = false;
const outside = (e) => { const r = dialog.getBoundingClientRect(); return e.target === dialog && (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom); };
dialog.addEventListener("pointerdown", (e) => { pressed = e.button === 0 && outside(e); });
dialog.addEventListener("click", (e) => { if (pressed && outside(e)) closeOutside?.(); pressed = false; });

// Asks for files first. With old, the mod becomes the newer version of that one.
export async function addMod(old) {
  const items = await new Promise((done) => {
    let close;
    const use = (items) => close(items);
    close = show(true, old ? "New version of " + old.name : "Add a mod", el("div", { class: "drop" }, icon("plus"),
      el("p", {}, "Drop an archive or a folder here"),
      el("div", { class: "keys" }, el("button", { onclick: () => pickFiles(use) }, "Choose files"), el("button", { onclick: () => pickFolder(use) }, "Choose folder")),
      el("p", { class: "dim" }, "zip, 7z, rar, tar or the unpacked mod. For a folder, Windows may ask whether to upload the files. They only go into this app, and yours stay where they are.")),
    (shut) => [el("button", { onclick: () => shut(null) }, "Cancel")], done);
    dropInto = use;
    closeOutside = () => close(null);
  });
  dropInto = closeOutside = null;
  if (items) await addItems(items, old);
}

async function addItems(items, old) {
  items = items.filter((i) => i.files.length);
  if (!items.length) throw new Error("There are no files in there.");
  if (old && items.length > 1) throw new Error("That is more than one mod. Pick the files of one mod.");
  for (const [n, item] of items.entries()) if (!(await form(item, old, items.length > 1 ? " (" + (n + 1) + " of " + items.length + ")" : ""))) return;
}

async function form(item, old, count) {
  const names = await folderNames(), total = item.files.reduce((n, [, f]) => n + f.size, 0);
  const text = item.name + " " + item.files.slice(0, 400).map(([p]) => p).join(" ");
  const guess = old?.category || mentioned(item.name, names) || state.cat || mentioned(text, names) || "";
  const clean = item.name.replace(/^DISABLED[_ ]*/i, "").replace(/_/g, " ").trim();
  let picture = null, stop = false;
  const title = el("input", { type: "text", value: clean, maxlength: 120, required: true });
  const folder = el("select", { onchange: () => { fillOld(); ready(); } }, guess ? null : el("option", { value: "" }, "Choose\u2026"), names.map((c) => el("option", { value: c }, c)));
  folder.value = guess;
  const on = el("input", { type: "checkbox", checked: enableNew() });
  const replace = el("select", { onchange: () => swap() });
  const fillOld = () => {
    const mine = state.mods.filter((m) => m.category === folder.value);
    replace.replaceChildren(el("option", { value: "" }, "Nothing, add it as a new mod"), ...mine.map((m) => el("option", { value: m.id }, m.name)));
    const same = mine.find((m) => m.name.toLowerCase() === clean.toLowerCase());
    replace.value = old ? old.id : same?.id || "";
    replace.closest("label")?.toggleAttribute("hidden", !mine.length);
    swap();
  };
  const fresh = el("div", { class: "form" }, el("label", {}, "Name", title), el("label", { class: "check" }, on, "Enable it right after adding"));
  const kept = el("p", { class: "dim" }, "The old version and your changes to it are kept. History brings them back.");
  const swap = () => { fresh.hidden = Boolean(replace.value); kept.hidden = !replace.value; };
  const shot = el("button", { type: "button", onclick: () => pick({ accept: "image/*" }, ([f]) => { if (!image.test(f.name)) throw new Error("That is not a picture the app knows (jpg, png, webp or gif)."); picture = f; shot.textContent = f.name; }) }, "Choose picture");
  const bar = el("progress", { max: 1, value: 0, hidden: true, "aria-label": "Copying" });
  const parts = el("div", {}, el("p", { class: "dim" }, (item.files.length === 1 ? "1 file, " : item.files.length + " files, ") + size(total)),
    el("div", { class: "form" }, old ? null : el("label", {}, "Character folder", folder), old ? null : el("label", {}, "Replaces", replace)), fresh,
    el("div", { class: "form" }, el("div", { class: "line shot" }, el("span", { class: "dim" }, "Picture (optional)"), shot)), kept);
  let ok, running = "", next = 0;
  const ready = () => { if (ok) ok.disabled = !folder.value; };
  const send = guard(async () => {
    ok.disabled = true;
    parts.inert = true;
    bar.hidden = false;
    try {
      running = (await api("add/start", {})).id;
      const all = [...item.files, ...(picture ? [["", picture]] : [])];
      next = 0;
      let got = 0;
      await Promise.all([1, 2, 3, 4].map(async () => {
        while (next < all.length && !stop) {
          const [path, f] = all[next++];
          await put(running, path, f);
          bar.value = (got += f.size) / ((total + (picture?.size || 0)) || 1);
        }
      }));
      if (stop) { api("add/cancel", { id: running }).catch(() => {}); return; }
      await api("add/finish", { id: running, name: title.value, category: folder.value, on: on.checked, replace: replace.value });
      running = "";
      watch();
      shut(true);
    } catch (e) {
      const id = running;
      running = "";
      next = Infinity;
      if (id) api("add/cancel", { id }).catch(() => {});
      ready();
      parts.inert = false;
      bar.hidden = true;
      if (!stop) problem.textContent = e.message;
    }
  });
  const problem = el("p", { class: "bad", role: "alert" });
  let shut;
  const added = new Promise((done) => {
    shut = show(true, (old ? "New version of " + old.name : "Add mod") + count, el("div", {}, parts, bar, problem),
      (close) => [el("button", { onclick: () => close(false) }, "Cancel"), ok = el("button", { class: "main", autofocus: true, onclick: () => { problem.textContent = ""; send(); } }, old ? "Update" : "Add")], done);
  });
  fillOld();
  ready();
  closeOutside = () => { if (!running) shut(false); }; // not in the middle of copying
  const yes = await added;
  closeOutside = null;
  if (!yes) { stop = true; if (running) api("add/cancel", { id: running }).catch(() => {}); }
  return yes;
}

async function put(id, path, f) {
  let r;
  try { r = await fetch("/api/add/file?" + new URLSearchParams(path ? { id, path } : { id, picture: 1 }), { method: "POST", headers: { "X-ZMC": "1", "Content-Type": "application/octet-stream" }, body: f }); } catch {
    throw new Error(f.name + " could not be read. If it is open in another program, close that and try again.");
  }
  if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || "The files could not be copied.");
}

/* ---------- dropping on the window ---------- */

let dropInto = null, over = 0;
const hasFiles = (e) => [...(e.dataTransfer?.types || [])].includes("Files");
const mark = (on) => document.body.classList.toggle("dropping", on);
addEventListener("dragenter", (e) => { if (hasFiles(e)) { e.preventDefault(); over++; mark(!dialog.open || Boolean(dropInto)); } });
addEventListener("dragleave", (e) => { if (hasFiles(e) && --over <= 0) { over = 0; mark(false); } });
addEventListener("dragover", (e) => { if (hasFiles(e)) { e.preventDefault(); e.dataTransfer.dropEffect = dialog.open && !dropInto ? "none" : "copy"; } });
addEventListener("drop", (e) => {
  if (!hasFiles(e)) return;
  e.preventDefault(); // or the window would open the file
  over = 0;
  mark(false);
  if (dialog.open && !dropInto) return;
  const entries = [...e.dataTransfer.items].map((i) => i.webkitGetAsEntry?.()).filter(Boolean), use = dropInto; // only readable right now
  guard(async () => {
    const items = await dropped(entries);
    if (use) use(items); else if (await leave()) await addItems(items);
  })();
});
