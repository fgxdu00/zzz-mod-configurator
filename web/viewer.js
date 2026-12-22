// Shows pictures as large as the window, to look at them closely.
import { dialog, el, icon } from "./ui.js";

const biggest = 8; // times the picture's own size

// pictures: [{ large, small }]. covered hides them until a click. done gets the picture shown last.
export function view({ title, pictures, at = 0, covered = false, done = () => {} }) {
  let img, now = 0, scale = 1, x = 0, y = 0, turn = 0, fitted = true, drag = null, moved = false;

  const stage = el("div", { class: "canvas", tabindex: -1 }), note = el("p", { class: "note-over", hidden: true }, "This picture cannot be shown.");
  const percent = el("span", { class: "percent", "aria-live": "polite" }), counter = el("span", { class: "dim" });
  const tool = (shape, text, run) => el("button", { class: "quiet", title: text, "aria-label": text.replace(/ \(.*/, ""), onclick: run }, icon(shape));
  const uncover = covered ? el("button", { class: "uncover", onclick: () => { covered = false; uncover.remove(); box.classList.remove("covered"); } }, "Adult content. Show pictures") : null;
  const strip = pictures.length < 2 ? null : el("div", { class: "strip" }, pictures.map((p, i) => el("button", { "aria-label": "Picture " + (i + 1), onclick: () => go(i) },
    el("img", { src: p.small || p.large, alt: "", loading: "lazy" }))));
  const box = el("div", { class: "viewer-box" + (covered ? " covered" : "") },
    el("div", { class: "tools" }, el("strong", { class: "cut" }, title), counter, el("span", { class: "grow" }),
      tool("minus", "Zoom out (\u2212)", () => step(1 / 1.4)), percent, tool("plus", "Zoom in (+)", () => step(1.4)),
      tool("fit", "Fit the window (0)", () => smooth(fit)), tool("actual", "Actual size (1)", () => smooth(() => zoom(1))), tool("rotate", "Rotate (R)", rotate),
      el("span", { class: "line" }), tool("off", "Close (Esc)", () => dialog.close())),
    stage, strip);

  const size = () => { // of the picture as it is turned now, without zoom
    const w = img?.naturalWidth || 1, h = img?.naturalHeight || 1;
    return turn % 180 ? [h, w] : [w, h];
  };
  const fitting = () => { const [w, h] = size(); return Math.min((stage.clientWidth - 24) / w, (stage.clientHeight - 24) / h, 2); };
  function draw() {
    if (!img?.naturalWidth) return;
    const [w, h] = size(), roomX = Math.max(0, (w * scale - stage.clientWidth) / 2), roomY = Math.max(0, (h * scale - stage.clientHeight) / 2);
    x = Math.max(-roomX, Math.min(roomX, x));
    y = Math.max(-roomY, Math.min(roomY, y));
    img.style.transform = `translate(-50%, -50%) translate(${x}px, ${y}px) scale(${scale}) rotate(${turn}deg)`;
    percent.textContent = Math.round(scale * 100) + "%";
    stage.classList.toggle("movable", roomX > 0 || roomY > 0);
  }
  function fit() { fitted = true; scale = fitting(); x = y = 0; draw(); }
  // Zooms so that the point under the mouse stays there. The point counts from the middle of the stage.
  function zoom(to, px = 0, py = 0) {
    const low = Math.min(fitting(), 1), next = Math.max(low, Math.min(Math.max(biggest, fitting()), to)), k = next / scale;
    x = px - (px - x) * k;
    y = py - (py - y) * k;
    scale = next;
    fitted = Math.abs(scale - fitting()) < 0.001;
    draw();
  }
  function smooth(run) { img?.classList.add("smooth"); run(); }
  const step = (by) => smooth(() => zoom(scale * by));
  function rotate() { smooth(() => { turn += 90; if (fitted) fit(); else { [x, y] = [-y, x]; draw(); } }); }
  const point = (e) => { const r = stage.getBoundingClientRect(); return [e.clientX - r.left - r.width / 2, e.clientY - r.top - r.height / 2]; };

  function go(i) {
    now = (i + pictures.length) % pictures.length;
    const p = pictures[now], pic = el("img", { alt: "Picture " + (now + 1), draggable: "false", decoding: "async" });
    img = pic;
    turn = 0;
    fitted = true;
    note.hidden = true;
    percent.textContent = "";
    counter.textContent = pictures.length > 1 ? now + 1 + " of " + pictures.length : "";
    stage.replaceChildren(pic, note, ...(pictures.length > 1 ? [arrow(-1), arrow(1)] : []), ...(covered ? [uncover] : []));
    let width = 0;
    pic.onload = () => {
      if (img !== pic) return;
      if (width) scale *= width / pic.naturalWidth; // the large picture takes the place of the small one
      width = pic.naturalWidth;
      if (fitted) fit(); else draw();
    };
    pic.onerror = () => { if (img === pic) note.hidden = false; };
    if (p.small && p.small !== p.large) {
      pic.src = p.small;
      const full = new Image();
      full.onload = () => { if (img === pic) pic.src = p.large; };
      full.src = p.large;
    } else pic.src = p.large;
    new Image().src = pictures[(now + 1) % pictures.length].large; // the next one is ready then
    if (strip) {
      [...strip.children].forEach((n, j) => n.setAttribute("aria-current", String(j === now)));
      strip.children[now].scrollIntoView({ block: "nearest", inline: "nearest" });
    }
  }
  const arrow = (by) => el("button", { class: "arrow " + (by < 0 ? "left" : "right-side"), "aria-label": by < 0 ? "Previous picture" : "Next picture", onclick: () => go(now + by) }, icon(by < 0 ? "prev" : "next"));

  stage.addEventListener("wheel", (e) => {
    e.preventDefault();
    if (covered) return;
    img.classList.remove("smooth");
    zoom(scale * Math.exp(-e.deltaY * (e.deltaMode ? 0.05 : e.ctrlKey ? 0.01 : 0.0018)), ...point(e));
  }, { passive: false });
  stage.addEventListener("pointerdown", (e) => {
    if (e.button || e.target.closest("button")) return;
    drag = { x: e.clientX - x, y: e.clientY - y, fromX: e.clientX, fromY: e.clientY };
    moved = false;
    stage.setPointerCapture(e.pointerId);
  });
  stage.addEventListener("pointermove", (e) => {
    if (!drag) return;
    if (Math.hypot(e.clientX - drag.fromX, e.clientY - drag.fromY) > 4) moved = true;
    if (!moved) return;
    img.classList.remove("smooth");
    stage.classList.add("moving");
    x = e.clientX - drag.x;
    y = e.clientY - drag.y;
    draw();
  });
  const drop = (e) => {
    const was = drag;
    drag = null;
    stage.classList.remove("moving");
    if (!was || moved || e.type === "pointercancel") return;
    const r = img.getBoundingClientRect(); // a click beside the picture closes
    if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) dialog.close();
  };
  stage.addEventListener("pointerup", drop);
  stage.addEventListener("pointercancel", drop);
  stage.addEventListener("dblclick", (e) => {
    if (covered || e.target.closest("button")) return;
    smooth(() => { if (fitted) zoom(fitting() < 0.7 ? 1 : fitting() * 2.5, ...point(e)); else fit(); });
  });

  const keys = (e) => {
    if (e.altKey) return;
    const run = { ArrowLeft: () => go(now - 1), ArrowRight: () => go(now + 1), "+": () => step(1.4), "=": () => step(1.4), "-": () => step(1 / 1.4), 0: () => smooth(fit), 1: () => smooth(() => zoom(1)) }[e.key]
      || (e.code === "KeyR" && !e.ctrlKey ? rotate : null);
    if (run) { e.preventDefault(); run(); }
  };
  const resized = new ResizeObserver(() => { if (fitted) fit(); else draw(); });
  dialog.className = "viewer";
  dialog.setAttribute("aria-label", title);
  dialog.removeAttribute("aria-labelledby");
  dialog.replaceChildren(box);
  dialog.addEventListener("keydown", keys);
  dialog.onclose = () => {
    dialog.removeEventListener("keydown", keys);
    dialog.removeAttribute("aria-label");
    resized.disconnect();
    img = null;
    dialog.replaceChildren();
    done(now);
  };
  dialog.showModal();
  stage.focus();
  resized.observe(stage);
  go(at);
}
