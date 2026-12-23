// A new version of the app: a window that shows what is new, gets it, puts it in place and starts it.
import { $, api, dialog, el } from "./ui.js";
import { guard, leave, pending, show, toast } from "./app.js";
import { refreshLoader } from "./play.js";
import { openSettings } from "./settings.js";
import { size } from "./browse.js";

const reading = 12; // seconds to look at the changes before the app restarts by itself
const pause = (ms) => new Promise((r) => setTimeout(r, ms));
let now = {}, asked = "", told = false; // asked is the version whose window was shown already

// The notes of a release: headings, lists and paragraphs. How to download the app is of no use here.
function lines(text) {
  const out = [], plain = (s) => s.replace(/\*\*|`/g, "").replace(/\[([^\]]+)\]\([^)]*\)/g, "$1");
  for (const l of text.split(/^#+ *Download\b/m)[0].split(/\r?\n/)) {
    const [, head, dot, rest] = /^(#+ +)?([-*] +)?(.*)$/.exec(l.trim());
    if (!rest) continue;
    if (dot) { if (out.at(-1)?.tagName !== "UL") out.push(el("ul")); out.at(-1).append(el("li", {}, plain(rest))); } else out.push(el(head ? "h4" : "p", {}, plain(rest)));
  }
  return out;
}
export const changes = (list) => list.map((r) => el("div", { class: "notes" },
  el("p", { class: "dim" }, "Version " + r.version + ", " + new Date(r.time).toLocaleDateString(undefined, { dateStyle: "medium" })), lines(r.notes)));

// The window. With auto it needs no click, but it can be put off.
export async function installUpdate(auto, start = true) {
  if (!(await leave())) return;
  const s = await api("update"), version = s.newest;
  if (!version) return;
  asked = version;
  let open = true, running = false, skipWait = false;
  const text = el("p", { role: "status" }), bar = el("progress", { max: 1, value: 0, hidden: true, "aria-label": "Update" });
  const later = el("button", { onclick: () => close(null) }, "Later"), yes = el("button", { class: "main", onclick: () => { if (running) skipWait = true; else run(false); } }, "Update now");
  const close = show(false, "Version " + version + " is available", el("div", { class: "update" }, el("p", { class: "dim" }, "You have version " + s.version + "."), changes(s.news)), () => [el("div", { class: "grow" }, text, bar), later, yes], () => { open = false; });
  dialog.classList.add("news");

  async function run(wait) {
    running = true; skipWait = false;
    yes.hidden = true;
    text.className = "";
    try {
      let at = await api("update");
      if (!at.ready || at.waiting !== version) {
        text.textContent = "Downloading\u2026";
        await api("update/get", {});
        bar.hidden = false;
        for (let quiet = 0; ;) {
          await pause(250);
          if (!open) return;
          at = await api("update");
          if (at.ready && at.waiting === version) break;
          if (at.loading) { quiet = 0; bar.max = at.total || 1; bar.value = at.got; text.textContent = "Downloading, " + size(at.got) + " of " + size(at.total); }
          else if (++quiet > 6) throw new Error(at.error || "The update did not arrive. Try again");
        }
      }
      bar.hidden = true;
      if (wait) {
        yes.textContent = "Restart now";
        yes.hidden = false;
        for (const end = Date.now() + reading * 1000; !skipWait && Date.now() < end; await pause(200)) {
          if (!open) return;
          text.textContent = "Downloaded. The app restarts in " + Math.ceil((end - Date.now()) / 1000) + " s.";
        }
        yes.hidden = true;
      }
      if (!open) return;
      text.textContent = "Installing\u2026 The app opens again in a moment.";
      later.disabled = true;
      await api("update", {});
    } catch (e) {
      if (!open) return;
      running = false;
      bar.hidden = true;
      later.disabled = yes.hidden = false;
      yes.textContent = "Try again";
      text.className = "bad";
      text.textContent = e.message[0].toUpperCase() + e.message.slice(1).replace(/\.?$/, ".");
    }
  }
  if (start) run(auto);
}

// Opens the window by itself, but never in the middle of something. again also shows it after Later.
export function offer(s, again) {
  if (again) asked = "";
  if (!s.newest || s.skipped || s.busy || s.newest === asked || (s.mode === "off" && !again)) return;
  if (dialog.open || pending() || document.querySelector(".context") || document.activeElement?.matches("input:not([type=checkbox], [type=radio]), textarea")) return;
  guard(() => installUpdate(s.mode === "", s.mode === ""))();
}

async function look() {
  try {
    now = await api("update");
    const b = $("#update"), tell = !now.ready && now.newest && !now.skipped && !now.loading;
    b.hidden = !now.ready && !tell;
    b.lastChild.textContent = tell ? "Update to " + now.newest : "Restart to update";
    if (now.updated && !told && !dialog.open) {
      told = true;
      toast("The app is updated to version " + now.version + ".", { label: "What\u2019s new", run: guard(() => openSettings("updates")) });
    }
    offer(now);
    await refreshLoader();
  } catch { /* the app is closing */ }
  setTimeout(look, now.checking || now.loading || !now.checked ? 1000 : 5000);
}

export function startUpdates() {
  look();
  $("#update").addEventListener("click", guard(async () => {
    if (!now.ready) await installUpdate(false); else if (await leave()) await api("update", {});
  }));
}
