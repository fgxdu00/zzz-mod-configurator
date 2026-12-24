// Small helpers that every part of the window uses.
export const $ = (s, r = document) => r.querySelector(s);
export const main = $("#main"), dialog = $("#dialog");

// A click next to the dialog closes it, if that is asked for. The press has to start there too, so
// that selecting text and letting go outside does not. With every, the Esc key and "back" run it as well.
let leaving = null, everyWay = false, pressed = false;
export function whenOutside(run, every = false) { leaving = run; everyWay = every; }
export function leaveDialog() { if (everyWay) leaving(); else dialog.close(); }
export const outside = (e, d) => { const r = d.getBoundingClientRect(); return e.target === d && (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom); };
dialog.addEventListener("pointerdown", (e) => { pressed = e.button === 0 && outside(e, dialog); });
dialog.addEventListener("click", (e) => { if (pressed && outside(e, dialog)) leaving?.(); pressed = false; });
dialog.addEventListener("keydown", (e) => { if (everyWay && e.key === "Escape") { e.preventDefault(); leaving(); } });

// Builds an element. Text always goes in as text, never as HTML.
export function el(tag, props = {}, ...kids) {
  const n = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v == null || v === false) continue;
    if (k.startsWith("on")) n.addEventListener(k.slice(2), v);
    else if (k === "class") n.className = v;
    else if (k === "value" || k === "checked" || k === "disabled") n[k] = v;
    else n.setAttribute(k, v === true ? "" : v);
  }
  n.append(...kids.flat(9).filter((x) => x != null && x !== false));
  return n;
}

const shapes = {
  mods: "M4 5h6v6H4zM14 5h6v6h-6zM4 15h6v4H4zM14 15h6v4h-6z", conflicts: "M12 4 21 19.5H3zM12 10v4.5M12 17v.2",
  history: "M4.5 12a7.5 7.5 0 1 0 2.4-5.5M4.5 4v4h4M12 8v4.5l3 1.8", settings: "M4 7h9M17 7h3M4 17h3M11 17h9M15 5v4M9 15v4",
  sort: "M8 5v14M4.5 15.5 8 19l3.5-3.5M16 19V5M12.5 8.5 16 5l3.5 3.5", select: "M4 6.5l1.8 1.8L9 5M4 16.5l1.8 1.8L9 15M13 7h7M13 17h7",
  back: "M19 12H5M11 6l-6 6 6 6", check: "M5 12.5l4.5 4.5L19 7.5", off: "M6 6l12 12M18 6 6 18",
  folder: "M4 18.5v-13h5l2 2.5h9v10.5z", copy: "M9 9h10v10H9zM15 9V5H5v10h4",
  browse: "M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16M4 12h16M12 4c-5 5-5 11 0 16M12 4c5 5 5 11 0 16", download: "M12 4v11M7 10.5l5 5 5-5M5 19.5h14",
  like: "M12 19.5S4.5 15 4.5 9.5a4 4 0 0 1 7.5-2 4 4 0 0 1 7.5 2C19.5 15 12 19.5 12 19.5z", eye: "M3 12s3.5-6 9-6 9 6 9 6-3.5 6-9 6-9-6-9-6zM12 9.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5",
  plus: "M12 5v14M5 12h14", minus: "M5 12h14", fit: "M4.5 9V4.5H9M15 4.5h4.5V9M19.5 15v4.5H15M9 19.5H4.5V15", actual: "M6 8l2.5-2v12M15 8l2.5-2v12M12 9.8v.2M12 14.8v.2",
  rotate: "M18.5 13a6.5 6.5 0 1 1-2-5.2M18.5 4v4.5H14", look: "M10.5 4.5a6 6 0 1 0 0 12 6 6 0 0 0 0-12M15 15l5 5M10.5 8v5M8 10.5h5",
  up: "M6.5 14.5 12 9l5.5 5.5", down: "M6.5 9.5 12 15l5.5-5.5",
  sets: "M4 5h11v11H4zM8 19.5h11.5V8", pause: "M8.5 6v12M15.5 6v12", disk: "M4 13.5h16V19H4zM4 13.5 6.5 5h11l2.5 8.5M16 16.3h1",
  star: "M12 4l2.5 5.1 5.6.8-4 4 .9 5.6-5-2.7-5 2.7.9-5.6-4-4 5.6-.8z",
  picture: "M4 5.5h16v13H4zM4 15.5l4.5-4.5 4 4 2.5-2.5 5 5M15.5 8.5a1.2 1.2 0 1 0 0 2.4 1.2 1.2 0 0 0 0-2.4",
  bug: "M8 11.5a4 4 0 0 1 8 0V15a4 4 0 0 1-8 0zM12 11v8M9.5 8a2.5 2.5 0 0 1 5 0M8 11 5 9M8 14H4M8.3 16.5 5.5 19M16 11l3-2M16 14h4M15.7 16.5l2.8 2.5M10 5.8 8.8 4M14 5.8 15.2 4",
  play: "M8 5.5v13l10.5-6.5z",
  bin: "M5 7h14M9.5 7V4.5h5V7M7 7l.8 12.5h8.4L17 7M10.5 10.5v5.5M13.5 10.5v5.5",
  refresh: "M19 12a7 7 0 1 1-2.2-5.1M19 4v4h-4", prev: "M14.5 6l-6 6 6 6", next: "M9.5 6l6 6-6 6",
};
export function icon(name) {
  const ns = "http://www.w3.org/2000/svg", s = document.createElementNS(ns, "svg"), p = document.createElementNS(ns, "path");
  s.setAttribute("viewBox", "0 0 24 24"); s.setAttribute("class", "icon"); s.setAttribute("aria-hidden", "true");
  p.setAttribute("d", shapes[name]); s.append(p);
  return s;
}

// Finds the one name that a text mentions, by a word that no other name has.
export function mentioned(text, names) {
  const used = new Map(), t = text.toLowerCase(), words = (n) => new Set(n.toLowerCase().split(/[^\p{L}\p{N}]+/u).filter((w) => w.length > 3));
  for (const n of names) for (const w of words(n)) used.set(w, (used.get(w) || 0) + 1);
  const hits = names.filter((n) => [...words(n)].some((w) => used.get(w) === 1 && t.includes(w)));
  return hits.length === 1 ? hits[0] : null;
}

export async function api(path, body) {
  let r;
  try {
    r = await fetch("/api/" + path, body === undefined ? {} : {
      method: "POST", headers: { "Content-Type": "application/json", "X-ZMC": "1" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The app stopped. Close this window and open it again.");
  }
  const data = await r.json().catch(() => ({ error: "Unexpected answer from the app." }));
  if (!r.ok) throw Object.assign(new Error(data.error), data);
  return data;
}
