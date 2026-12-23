// The browsing history: mods on GameBanana that were looked at or installed, by day.
import { api, el, icon, main } from "./ui.js";
import { ask, guard, segment, state, toast } from "./app.js";
import { openPage } from "./browse.js";

const h = { search: "", what: "" };
const words = { viewed: "Viewed", installed: "Installed", updated: "Updated", reinstalled: "Reinstalled" };
const portion = 100; // rows that are made at once

function dayName(d) {
  const midnight = (x) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime(), now = new Date();
  const n = Math.round((midnight(now) - midnight(d)) / 864e5);
  return n === 0 ? "Today" : n === 1 ? "Yesterday" : d.toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long", year: d.getFullYear() === now.getFullYear() ? undefined : "numeric" });
}

export async function renderHistory() {
  let list = await api("visits"), shown = portion;
  const search = el("input", { type: "search", placeholder: "Search history", "aria-label": "Search history", value: h.search, oninput: (e) => { h.search = e.target.value; shown = portion; fill(); } });
  const body = el("div", { class: "visits" }), kinds = el("div"), clear = el("button", { class: "with", onclick: guard(async () => {
    if (!(await ask("Clear the browsing history?", "The list of mods you viewed and installed will be empty. Your mods and backups stay.", "Clear"))) return;
    await api("visits/forget", {});
    list = [];
    fill();
    toast("History cleared.");
  }) }, icon("bin"), "Clear history");

  const row = (v) => {
    const t = new Date(v.time);
    return el("div", { class: "visit" },
      el("button", { class: "open", onclick: guard(() => openPage(v.mod)) },
        el("span", { class: "thumb" }, v.image ? el("img", { src: v.image, alt: "", loading: "lazy", class: v.adult && state.blur ? "blur" : null, onerror: (e) => { e.target.style.visibility = "hidden"; } }) : null),
        el("span", { class: "words" }, el("span", { class: "cut", title: v.name }, v.name), el("span", { class: "dim cut" }, [v.author, v.category].filter(Boolean).join(", "))),
        el("span", { class: v.what === "viewed" ? "dim" : "did" }, words[v.what] || ""),
        el("span", { class: "dim" }, t.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" }))),
      el("button", { class: "quiet", title: "Take this out of the history", "aria-label": "Take " + v.name + " out of the history", onclick: guard(async () => {
        await api("visits/forget", { mod: v.mod, what: v.what, time: v.time });
        list = list.filter((x) => x !== v);
        fill();
      }) }, icon("off")));
  };

  function fill() {
    const q = h.search.trim().toLowerCase();
    const some = list.filter((v) => (!h.what || (h.what === "viewed") === (v.what === "viewed")) && (!q || (v.name + " " + v.author + " " + v.category).toLowerCase().includes(q)));
    kinds.replaceChildren(segment([["", "All"], ["viewed", "Viewed"], ["installed", "Installed"]], h.what, (v) => { h.what = v; shown = portion; fill(); }, "What to show"));
    clear.hidden = !list.length;
    let day = "";
    body.replaceChildren(...some.slice(0, shown).flatMap((v) => {
      const d = dayName(new Date(v.time)), first = d !== day;
      day = d;
      return first ? [el("h3", {}, d), row(v)] : [row(v)];
    }), some.length > shown ? el("button", { onclick: () => { shown += portion; fill(); } }, "Show more") : "",
      some.length ? "" : el("p", { class: "empty" }, list.length ? "Nothing matches." : "Nothing here yet. Mods you look at or install in Browse show up here."));
  }
  main.replaceChildren(el("div", { class: "page" }, el("div", { class: "head" }, el("h2", {}, "History"), el("span", { class: "grow" }), search), el("div", { class: "filters" }, kinds, el("div", { class: "right" }, clear)), body));
  fill();
}
