// The frame around the pages: who is looking, which page they are on, and
// keeping what is shown as fresh as what RAS knows.

import { h } from "./dom.js";
import * as api from "./api.js";
import * as views from "./views.js";
import { mood } from "./line.js";

const root = document.getElementById("app");
const EVERY = 2000; // how often RAS is asked what it knows

// ui is what the person has open or typed. RAS knows none of it.
const ui = { typed: {}, problems: {}, shown: {}, grants: {}, asking: null, invite: null, focus: false };
const read = {}; // what was read from the ledger, by release ("" for all of it)
let state = null, verified = null, checkedAt = 0, timer = 0;

const pages = [
  { path: "now", label: "Now", view: views.now },
  { path: "services", label: "Services", view: views.services, one: views.service },
  { path: "releases", label: "Releases", view: views.releases, one: views.release },
  { path: "machines", label: "Machines", view: views.machines },
  { path: "agents", label: "Agents", view: views.agents },
  { path: "ledger", label: "Ledger", view: views.ledger },
];

function route() {
  const [, path = "now", id] = location.hash.split("/");
  return { page: pages.find((p) => p.path === path) || pages[0], id: id && decodeURIComponent(id) };
}

const ctx = {
  api, ui,
  get state() { return state; },
  draw,
  go: (path) => { location.hash = `#${path}`; },
  open: (asking) => { ui.asking = asking; ui.focus = Boolean(asking); draw(); },
  toggle: (key) => { ui.shown[key] = !ui.shown[key]; draw(); },
  // run does one thing a person asked for, says so if RAS refused, and
  // shows what RAS knows afterwards.
  run: async (key, action) => {
    delete ui.problems[key];
    try {
      await action();
      ui.asking = null;
    } catch (err) {
      if (err instanceof api.Refused) return leave(err.message);
      ui.problems[key] = err.message;
    }
    await refresh();
  },
  // events returns what the ledger holds for a release, oldest first, or
  // null while it is being read. It is read again as the page stays open.
  events: (release) => {
    const have = (read[release] ||= { at: 0, events: null, busy: false });
    if (!have.busy && Date.now() - have.at > EVERY) {
      have.busy = true;
      api.get(`/api/events?limit=${release ? 300 : 400}${release ? `&release=${encodeURIComponent(release)}` : ""}`)
        .then((events) => { const fresh = events.length !== have.events?.length; have.events = events.reverse(); if (fresh) draw(); })
        .catch(() => {})
        .finally(() => { have.at = Date.now(); have.busy = false; });
    }
    return have.events;
  },
  // verified returns whether the ledger checks out, asked now and then.
  verified: () => {
    if (Date.now() - checkedAt > 30000) {
      checkedAt = Date.now();
      api.get("/api/ledger/verify").then((answer) => { verified = answer; draw(); }).catch(() => {});
    }
    return verified;
  },
};

function shell(page, content) {
  const waiting = state.releases.filter((r) => mood(r) === "waiting").length;
  return h("div", { class: "shell" },
    h("aside", { class: "rail" },
      h("a", { class: "brand", href: "#/now" }, h("img", { src: "/ui/mark.svg", alt: "" }), h("div", {}, h("b", {}, "RAS"), h("span", {}, location.host))),
      h("nav", { "aria-label": "Pages" }, pages.map((p) => h("a", { href: `#/${p.path}`, "aria-current": p === page ? "page" : null },
        p.label, p.path === "now" && waiting > 0 && h("span", { class: "count", title: "waiting for a person" }, waiting)))),
      h("div", { class: "foot" },
        h("span", {}, state.me.name),
        h("span", { class: "faint" }, `${state.events} events recorded`),
        h("button", { class: "btn plain", onclick: () => leave("") }, "Leave"))),
    h("main", { class: "page" }, content));
}

// draw shows the page again from what is known now. What the person was
// typing, and where in it, is put back.
function draw() {
  if (!state) return;
  const { page, id } = route();
  const active = document.activeElement;
  const keep = active?.dataset?.keep, caret = keep && active.selectionStart;
  root.replaceChildren(shell(page, id && page.one ? page.one(ctx, id) : page.view(ctx)));
  const again = keep ? root.querySelector(`[data-keep="${CSS.escape(keep)}"]`) : ui.focus ? root.querySelector("[autofocus]") : null;
  if (again) {
    again.focus({ preventScroll: true });
    if (caret != null && again.setSelectionRange) again.setSelectionRange(caret, caret);
  }
  ui.focus = false;
  document.title = `${page.label} · RAS`;
}

async function refresh() {
  try {
    state = await api.get("/api/state");
  } catch (err) {
    if (err instanceof api.Refused) return leave(err.message);
    if (!state) return door(err.message);
  }
  draw();
}

function watch() {
  clearInterval(timer);
  timer = setInterval(() => { if (document.visibilityState === "visible") refresh(); }, EVERY);
}

// door asks who is looking. RAS knows people by their token.
function door(problem) {
  clearInterval(timer);
  state = null;
  const input = h("input", { class: "field", type: "password", autocomplete: "off", placeholder: "Your RAS token", "aria-label": "Your RAS token" });
  root.replaceChildren(h("div", { class: "door" },
    h("form", { onsubmit: (e) => { e.preventDefault(); api.token.set(input.value); start(); } },
      h("h1", {}, "RAS knows people by their token."),
      h("p", {}, "Paste yours to see what is running and what is moving. It stays in this tab and is forgotten when the tab closes."),
      input,
      h("button", { class: "btn main", type: "submit" }, "Open"),
      problem && h("p", { class: "problem" }, problem))));
  input.focus();
}

function leave(problem) {
  api.token.clear();
  door(problem);
}

async function start() {
  if (!api.token.get()) return door("");
  await refresh();
  if (state) watch();
}

// A token may be handed over in the address's fragment, which a browser
// never sends anywhere: #t=TOKEN. It is taken out of the address at once.
if (location.hash.startsWith("#t=")) {
  api.token.set(decodeURIComponent(location.hash.slice(3)));
  history.replaceState(null, "", location.pathname);
}
addEventListener("hashchange", () => { ui.asking = null; draw(); scrollTo(0, 0); });
document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible" && state) refresh(); });
start();
