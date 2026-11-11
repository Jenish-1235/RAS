// The pages. Each one opens with the answer to the question it is for, in
// a sentence, and puts what backs the answer underneath.

import { h, clock, day, span, ago, until, plural, list } from "./dom.js";
import { releaseLine, serviceLine, mood, what, short } from "./line.js";

const DAY = 86400e3;

// ---- pieces every page shares ----

const answer = (sentence, after) => [h("h1", { class: "answer" }, sentence), after && h("p", { class: "after" }, after)];
const part = (title, note) => h("h2", { class: "part" }, title, note != null && h("small", {}, note));
const empty = (sentence) => h("p", { class: "empty" }, sentence);
const tag = (text) => h("span", { class: "mono" }, text);

const moods = { moving: "Moving", waiting: "Waiting", live: "Live", stopped: "Rolled back", past: "Replaced" };
function stateOf(release) {
  const feel = mood(release);
  const word = release.status === "rolling-back" ? "Rolling back" : release.status === "paused" ? "Paused" : moods[feel];
  return h("span", { class: `state ${feel}` }, word);
}

// keep marks a field whose typing must survive the page being drawn again.
function field(ctx, key, attrs) {
  return h("input", { class: "field", "data-keep": key, value: ctx.ui.typed[key] || "", oninput: (e) => { ctx.ui.typed[key] = e.target.value; if (attrs.live) ctx.draw(); }, ...attrs });
}

// The things a person can do to a release, in the order they matter.
const verbs = [
  { action: "release.approve", verb: "approve", label: "Approve", main: true },
  { action: "release.resume", verb: "resume", label: "Resume", main: true },
  { action: "release.skip-wait", verb: "skip-wait", label: "End the wait", asks: "Why end it early?" },
  { action: "release.pause", verb: "pause", label: "Pause", asks: "Why pause it?" },
  { action: "release.rollback", verb: "rollback", label: "Roll back", asks: "Why roll it back?" },
];

// In a list a release shows the one thing it waits for and the way out;
// its own page shows everything that can be done to it.
function acts(ctx, release, detail) {
  const can = verbs.filter((v) => release.actions?.includes(v.action));
  const shown = detail ? can : can.filter((v) => v.main || v.verb === "rollback" || (v.verb === "pause" && !can.some((x) => x.main)));
  return shown.map((v) =>
    h("button", {
      class: `btn${v.main ? " main" : !detail && v.verb === "rollback" ? " plain" : ""}`,
      onclick: () => (v.asks ? ctx.open({ release: release.id, verb: v }) : ctx.run(`release:${release.id}`, () => ctx.api.post(`/api/releases/${release.id}/${v.verb}`))),
    }, v.label));
}

// asking is the one question put before something that is hard to take back.
function asking(ctx, release) {
  const open = ctx.ui.asking;
  const problem = ctx.ui.problems[`release:${release.id}`];
  if (open?.release !== release.id) return problem && h("div", { class: "ask problem" }, problem);
  const key = `why:${release.id}`;
  const go = () => ctx.run(`release:${release.id}`, () => ctx.api.post(`/api/releases/${release.id}/${open.verb.verb}`, { reason: ctx.ui.typed[key] || "" }));
  return h("form", { class: "ask", onsubmit: (e) => { e.preventDefault(); go(); } },
    field(ctx, key, { placeholder: open.verb.asks, "aria-label": open.verb.asks, autofocus: true }),
    h("button", { class: "btn main", type: "submit" }, open.verb.label),
    h("button", { class: "btn plain", type: "button", onclick: () => ctx.open(null) }, "Never mind"),
    problem && h("span", { class: "problem" }, problem));
}

function releaseRow(ctx, release) {
  const feel = mood(release);
  const open = ctx.ui.asking?.release === release.id;
  return h("div", { class: `row release${open ? " open" : ""}`, onclick: (e) => { if (!e.target.closest("button, input, a, form")) ctx.go(`/releases/${release.id}`); } },
    h("div", { class: "who" }, h("a", { href: `#/releases/${release.id}` }, h("b", {}, release.service)), tag(short(release.version.tag))),
    releaseLine(release),
    h("div", { class: `says${feel === "waiting" ? " act" : ""}` }, release.explanation.brief || release.explanation.sentence),
    h("div", { class: "acts" }, feel === "moving" || feel === "waiting" || release.status === "rolling-back" ? acts(ctx, release) : stateOf(release)),
    asking(ctx, release));
}

const needsPerson = (r) => mood(r) === "waiting";
const inMotion = (r) => mood(r) === "moving" || r.status === "rolling-back";

// ---- now ----

export function now(ctx) {
  const { state } = ctx;
  const waiting = state.releases.filter(needsPerson);
  const moving = state.releases.filter(inMotion);
  const built = state.services.filter((s) => s.waiting);
  const since = Date.parse(state.at) - DAY;
  const finished = state.releases.filter((r) => r.finishedAt && Date.parse(r.finishedAt) > since).slice(0, 12);
  return [
    answer(state.headline),
    waiting.length > 0 && [part("Waiting for a person", waiting.length), h("div", { class: "list" }, waiting.map((r) => releaseRow(ctx, r)))],
    moving.length > 0 && [part("Moving", moving.length), h("div", { class: "list" }, moving.map((r) => releaseRow(ctx, r)))],
    built.length > 0 && [part("Built, and waiting to be released", built.length), h("div", { class: "list" }, built.map((s) => builtRow(ctx, s)))],
    part("Finished in the last day", finished.length || null),
    finished.length ? h("div", { class: "list" }, finished.map((r) => releaseRow(ctx, r))) : empty("Nothing was released in the last day."),
  ];
}

function builtRow(ctx, service) {
  const key = `start:${service.name}`;
  return h("div", { class: "row release" },
    h("div", { class: "who" }, h("a", { href: `#/services/${service.name}` }, h("b", {}, service.name)), tag(short(service.waiting))),
    serviceLine(service),
    h("div", { class: "says act" }, ctx.ui.problems[key] ? h("span", { class: "problem" }, ctx.ui.problems[key]) : "It is built and checked. It goes out when someone asks."),
    h("div", { class: "acts" }, h("button", { class: "btn main", onclick: () => ctx.run(key, () => ctx.api.post("/api/releases", { service: service.name, version: service.waiting })) }, "Release")));
}

// ---- services ----

const healthWords = { healthy: ["is healthy", "are healthy"], quiet: ["has no traffic to judge", "have no traffic to judge"], burning: ["is using its error budget too fast", "are using their error budget too fast"], spent: ["has spent its error budget", "have spent their error budget"], unknown: ["isn't measured yet", "aren't measured yet"] };

export function services(ctx) {
  const all = ctx.state.services;
  const counts = {};
  for (const s of all) counts[s.health?.state || "unknown"] = (counts[s.health?.state || "unknown"] || 0) + 1;
  const tally = Object.keys(healthWords).filter((k) => counts[k]).map((k) => `${counts[k]} ${healthWords[k][counts[k] === 1 ? 0 : 1]}`);
  const typed = (ctx.ui.typed["find:services"] || "").toLowerCase();
  const shown = all.filter((s) => !typed || s.name.includes(typed) || (s.origin?.path || "").toLowerCase().includes(typed));
  return [
    answer(`${plural(all.length, "service runs", "services run")} here.`, tally.length ? `${list(tally)}.`.replace(/^./, (c) => c.toUpperCase()) : null),
    h("div", { class: "part tools" }, field(ctx, "find:services", { class: "field find", placeholder: "Find a service or a project", "aria-label": "Find a service", live: true })),
    shown.length ? h("div", { class: "list" }, shown.map((s) => serviceRow(s))) : empty("No service is called that."),
  ];
}

function serviceRow(service) {
  const moving = service.active ? "A release is under way. " : "";
  const says = service.waiting ? `${short(service.waiting)} is built and waits to be released.` : moving + (service.health?.sentence || "Not measured yet.");
  return h("a", { class: "row service", href: `#/services/${service.name}` },
    h("div", { class: "who" }, h("b", {}, service.name), h("span", { class: "faint" }, service.origin?.path || service.owner || "in the settings")),
    serviceLine(service),
    h("div", { class: `says${service.waiting ? " act" : ""}` }, says));
}

const checkWords = (c) => {
  const name = c.metric === "error-rate" ? "the error rate" : "p95 latency";
  if (c.maxIncreasePercent) return `${name} gets more than ${c.maxIncreasePercent}% worse than the version before`;
  return `${name} goes above ${c.max}${c.metric === "error-rate" ? "%" : " ms"}`;
};
const stepWords = (s) => (s.run ? `run the ${s.run} job` : `${s.weight}% of traffic${s.holdSeconds ? ` for ${span(s.holdSeconds)}` : ""}`);

export function service(ctx, name) {
  const s = ctx.state.services.find((x) => x.name === name);
  if (!s) return [h("a", { class: "crumb", href: "#/services" }, "← Services"), answer(`RAS has no service called ${name}.`)];
  const running = [...new Set((s.live || []).filter(Boolean))];
  const sentence = running.length === 0 ? `${s.name} isn't running anywhere yet.`
    : running.length === 1 && s.live.every(Boolean) ? `${s.name} runs ${running[0]} on every stage.`
    : `${s.name} runs ${list(s.path.map((st, i) => `${s.live[i] || "nothing"} on ${st.name}`))}.`;
  const history = ctx.state.releases.filter((r) => r.service === s.name).slice(0, 15);
  const key = `start:${s.name}`;
  return [
    h("a", { class: "crumb", href: "#/services" }, "← Services"),
    answer(sentence, s.health?.sentence),
    h("div", { class: "big-line" }, serviceLine(s, true)),
    s.waiting && h("div", { class: "ask" }, h("span", {}, tag(s.waiting), " is built and waits to be released."),
      h("button", { class: "btn main", onclick: () => ctx.run(key, () => ctx.api.post("/api/releases", { service: s.name, version: s.waiting })) }, "Release it"),
      ctx.ui.problems[key] && h("span", { class: "problem" }, ctx.ui.problems[key])),
    part("What it is"),
    h("dl", { class: "facts" },
      h("dt", {}, "Built from"), h("dd", {}, s.origin ? `${s.origin.path}${s.commit ? `, commit ${s.commit.slice(0, 8)}` : ""}` : "handed over by hand or by its own pipeline"),
      s.port && [h("dt", {}, "Reached on"), h("dd", {}, `port ${s.port} of each machine`)],
      h("dt", {}, "Released"), h("dd", {}, s.releaseOn === "push" ? "every time its pipeline hands over a build" : "when someone asks"),
      s.slo && [h("dt", {}, "Promise"), h("dd", {}, `${s.slo.availability}% of requests succeed over ${s.slo.windowDays} days`)],
      s.proof && [h("dt", {}, "Last drill"), h("dd", {}, `${ago(s.proof.at)}: a deliberately broken build was ${s.proof.caught ? "caught and rolled back" : "not caught"}`)]),
    part("The path every version takes"),
    h("div", { class: "steps" }, s.path.map((st) => h("div", { class: "step" },
      h("span", {}, h("b", {}, st.name)),
      h("span", {}, `${st.approval ? "A person approves, then " : ""}${list(st.steps.map(stepWords))}.`.replace(/^./, (c) => c.toUpperCase()),
        st.checks?.length ? h("span", { class: "quiet" }, ` It is rolled back if ${list(st.checks.map(checkWords)).replace(/ and /g, " or ")}.`) : null),
      h("span", { class: "faint" }, st.target === st.name ? "" : `on ${st.target}`)))),
    part("Its releases", history.length || null),
    history.length ? h("div", { class: "list" }, history.map((r) => releaseRow(ctx, r))) : empty("Nothing of it was released yet."),
  ];
}

// ---- releases ----

export function releases(ctx) {
  const all = ctx.state.releases;
  const count = (status) => all.filter((r) => r.status === status).length;
  const ended = [[count("completed"), "went live"], [count("rolled-back"), "were rolled back"], [count("superseded"), "were replaced by a newer one"]].filter(([n]) => n).map(([n, words]) => `${n} ${words}`);
  const typed = (ctx.ui.typed["find:releases"] || "").toLowerCase();
  const shown = all.filter((r) => !typed || r.service.includes(typed) || r.version.tag.includes(typed) || r.id.includes(typed)).slice(0, 80);
  return [
    answer(`${plural(all.length, "release")} since ${day(ctx.state.first)}.`, ended.length ? `${list(ended)}.`.replace(/^./, (c) => c.toUpperCase()) : null),
    h("div", { class: "part tools" }, field(ctx, "find:releases", { class: "field find", placeholder: "Find by service, version or number", "aria-label": "Find a release", live: true })),
    shown.length ? h("div", { class: "list" }, shown.map((r) => releaseRow(ctx, r))) : empty("No release matches that."),
  ];
}

const stepEnd = { done: (s) => `done${s.seconds ? ` in ${span(s.seconds)}` : ""}`, now: () => "now", next: () => "to come", failed: () => "failed", stopped: () => "stopped here", skipped: () => "not reached" };
const metric = (r) => (r.metric === "error-rate" ? `error rate ${Number(r.candidate).toFixed(2)}% (limit ${Number(r.limit).toFixed(2)}%)` : `p95 ${Math.round(r.candidate)} ms (limit ${Math.round(r.limit)} ms)`);

export function release(ctx, id) {
  const r = ctx.state.releases.find((x) => x.id === id);
  if (!r) return [h("a", { class: "crumb", href: "#/releases" }, "← Releases"), answer(`RAS has no release ${id}.`)];
  const events = ctx.events(id);
  const by = ctx.state.names[r.startedBy] || r.startedBy;
  return [
    h("a", { class: "crumb", href: "#/releases" }, "← Releases"),
    answer(r.explanation.sentence, [h("a", { href: `#/services/${r.service}` }, h("b", {}, r.service)), " ", tag(r.version.tag), `, release ${r.id}, started by ${by} ${ago(r.startedAt)}`]),
    h("div", { class: "big-line" }, releaseLine(r, true)),
    h("div", { class: "ask" }, stateOf(r), acts(ctx, r, true)),
    asking(ctx, r),
    part("Step by step"),
    h("div", { class: "steps" }, r.stages.flatMap((st, i) => (r.steps[i] || []).map((step, j) => h("div", { class: "step" },
      h("span", { class: "stage" }, j === 0 ? st.name : ""),
      h("span", {}, step.run ? `Run the ${step.run} job` : `Move to ${what(step)}${st.steps[j]?.holdSeconds ? ` and hold for ${span(st.steps[j].holdSeconds)}` : ""}`,
        step.state === "done" && j === (r.steps[i].length - 1) && st.results?.length ? h("span", { class: "quiet" }, `, with ${st.results.map(metric).join(" and ")}`) : null),
      h("span", { class: step.state === "failed" ? "problem" : step.state === "now" ? "" : "faint" }, stepEnd[step.state]?.(step) || step.state, step.endedAt ? ` at ${clock(step.endedAt)}` : ""))))),
    part("The version"),
    h("dl", { class: "facts" },
      r.version.commit && [h("dt", {}, "Commit"), h("dd", {}, tag(r.version.commit))],
      r.version.ref && [h("dt", {}, "Image"), h("dd", {}, tag(r.version.ref))],
      h("dt", {}, "Handed over"), h("dd", {}, `by ${ctx.state.names[r.version.pushedBy] || r.version.pushedBy}, ${day(r.version.pushedAt)} at ${clock(r.version.pushedAt)}`),
      r.finishedAt && [h("dt", {}, "Took"), h("dd", {}, span((Date.parse(r.finishedAt) - Date.parse(r.startedAt)) / 1000))]),
    part("What happened", events ? events.length : null),
    events ? h("div", { class: "list" }, events.map((e) => eventRow(ctx, e))) : empty("Reading the ledger…"),
  ];
}

function eventRow(ctx, e) {
  return h("div", { class: "row event" },
    h("span", { class: "time" }, clock(e.at)),
    h("span", { class: "by quiet" }, ctx.state.names[e.actor] || e.actor),
    h("span", { class: e.type === "action.denied" || e.type === "step.failed" || e.type === "job.failed" ? "problem" : "" }, e.summary));
}

// ---- machines ----

export function machines(ctx) {
  const targets = ctx.state.targets;
  const hosts = targets.flatMap((t) => t.hosts || []);
  const online = hosts.filter((x) => x.online).length;
  const stagesOf = (target) => [...new Set(ctx.state.services.flatMap((s) => s.path.filter((st) => st.target === target).map((st) => st.name)))];
  const sentence = hosts.length === 0 ? "No machine has joined yet." : online === hosts.length ? `${plural(hosts.length, "machine")}, all online.` : `${online} of ${plural(hosts.length, "machine")} ${online === 1 ? "is" : "are"} online.`;
  return [
    answer(sentence, "Each machine runs RAS's agent, which calls in and is told what to run. RAS never reaches into a machine."),
    targets.map((t) => {
      const made = t.kind === "hosts";
      const invite = ctx.ui.invite?.target === t.name ? ctx.ui.invite : null;
      const key = `invite:${t.name}`;
      return [
        part(t.name, `${made ? "the machines" : "a platform"} ${stagesOf(t.name).length ? `${list(stagesOf(t.name))} runs on` : "no service runs on yet"}`),
        !made ? empty("This platform runs the code itself: there is no machine to keep.")
          : (t.hosts || []).length ? h("div", { class: "list" }, t.hosts.map((x) => hostRow(ctx, t, x))) : empty("No machine has joined this group."),
        made && ctx.state.me.kind === "person" && h("div", { class: "ask" },
          h("button", { class: "btn", onclick: () => ctx.run(key, async () => { ctx.ui.invite = { target: t.name, ...(await ctx.api.post("/api/hosts", { target: t.name, name: "" })) }; }) }, "Add a machine"),
          ctx.ui.problems[key] && h("span", { class: "problem" }, ctx.ui.problems[key])),
        invite && [h("p", { class: "quiet" }, `Run this on the machine within ${until(invite.expires)}. It works once.`),
          h("div", { class: "code" }, `curl -fsSL ${location.origin}/join.sh | sudo sh -s -- ${invite.code}`)],
      ];
    }),
  ];
}

function hostRow(ctx, target, host) {
  const names = Object.keys(host.services || {}).sort();
  const wrong = names.filter((n) => host.services[n].state !== "running");
  const open = ctx.ui.shown[`host:${target.name}/${host.id}`];
  return h("div", { class: `row host${open ? " open" : ""}`, onclick: () => ctx.toggle(`host:${target.name}/${host.id}`) },
    h("div", { class: "who" }, h("b", {}, host.id), h("span", { class: `state ${host.online ? "live" : "stopped"}` }, host.online ? "online" : "not heard from")),
    h("div", { class: "says" },
      wrong.length ? h("span", { class: "problem" }, wrong.map((n) => `${n} is ${host.services[n].state}${host.services[n].detail ? `: ${host.services[n].detail}` : ""}`).join(". ")) : `${plural(names.length, "service")} running.`,
      open && h("div", { class: "chips" }, names.map((n) => h("span", { class: "chip" }, n, h("span", { class: "mono faint" }, digest(host.services[n].version)))))));
}

// digest is the end of an image's name that tells one build from another.
const digest = (version) => (version || "").split("sha256:").pop().slice(0, 10);

// ---- agents ----

const may = { "release.start": "start a release", "release.pause": "pause", "release.resume": "resume", "release.rollback": "roll back", "release.drill": "run a drill", "release.review": "review a release", "service.attach": "attach" };
const hours = [[1, "an hour"], [4, "4 hours"], [8, "8 hours"], [24, "a day"], [168, "a week"]];

export function agents(ctx) {
  const all = ctx.state.agents, at = Date.parse(ctx.state.at);
  const live = (a) => (a.grants || []).filter((g) => Date.parse(g.expires) > at);
  const granted = all.filter((a) => live(a).length).length;
  const sentence = all.length === 0 ? "No agent has a token here." : `${plural(all.length, "agent")} can read everything and change only what a person grants.`;
  const after = all.length === 0 ? "Give an agent a token in the settings. It then does only what a person lets it do, for as long as they say."
    : granted ? `${plural(granted, "agent has", "agents have")} a live grant.` : "No grant is live, so none of them can change anything.";
  return [answer(sentence, after), all.map((a) => {
    const open = ctx.ui.shown[`grant:${a.id}`];
    return [
      part(a.name, `acted ${plural(a.acted, "time")}, refused ${plural(a.denied, "time")}`),
      live(a).length ? h("div", { class: "list" }, live(a).map((g) => h("div", { class: "row grant" },
        h("span", {}, `May ${list(g.actions.map((x) => may[x] || x))} on ${g.services.includes("*") ? "every service" : list(g.services)}.`),
        h("span", { class: "quiet" }, `${until(g.expires, at)} left, from ${ctx.state.names[g.by] || g.by}`),
        h("button", { class: "btn", onclick: () => ctx.run(`revoke:${g.id}`, () => ctx.api.remove(`/api/grants/${g.id}`)) }, "Take back"))))
        : empty("No live grant: it can only read."),
      ctx.state.me.kind === "person" && (open ? grantForm(ctx, a) : h("div", { class: "ask" }, h("button", { class: "btn", onclick: () => ctx.toggle(`grant:${a.id}`) }, `Let ${a.name} do something`))),
    ];
  })];
}

function grantForm(ctx, agent) {
  const draft = (ctx.ui.grants[agent.id] ||= { actions: [], services: [], hours: 1 });
  const key = `grant:${agent.id}`;
  const pick = (set, value) => () => { const i = set.indexOf(value); if (i < 0) set.push(value); else set.splice(i, 1); ctx.draw(); };
  const box = (set, value, label) => h("label", { class: "chip" }, h("input", { type: "checkbox", checked: set.includes(value), onchange: pick(set, value) }), label);
  const attaches = draft.actions.includes("service.attach");
  const fresh = (ctx.ui.typed[`new:${agent.id}`] || "").split(/[\s,]+/).filter(Boolean);
  const send = () => ctx.run(key, async () => {
    await ctx.api.post("/api/grants", { agent: agent.id, actions: draft.actions, services: [...draft.services, ...(attaches ? fresh : [])], hours: Number(draft.hours) });
    delete ctx.ui.grants[agent.id]; delete ctx.ui.typed[`new:${agent.id}`]; ctx.ui.shown[key] = false;
  });
  return h("form", { class: "form", onsubmit: (e) => { e.preventDefault(); send(); } },
    h("div", {}, h("b", {}, `Let ${agent.name}`), h("div", { class: "chips" }, Object.entries(may).map(([value, label]) => box(draft.actions, value, label)))),
    h("div", {}, h("b", {}, "on"), h("div", { class: "chips" }, box(draft.services, "*", "every service"), !draft.services.includes("*") && ctx.state.services.map((s) => box(draft.services, s.name, s.name))),
      attaches && [field(ctx, `new:${agent.id}`, { placeholder: "Services it may attach, by name: cart, catalog", "aria-label": "Services it may attach" }),
        h("span", { class: "hint" }, "Attaching reaches only services named here. Every service doesn't cover ones that don't exist yet.")]),
    h("label", {}, h("b", {}, "for"), h("select", { class: "field", "data-keep": `hours:${agent.id}`, onchange: (e) => { draft.hours = e.target.value; } }, hours.map(([n, label]) => h("option", { value: n, selected: String(draft.hours) === String(n) }, label)))),
    h("div", { class: "acts" }, h("button", { class: "btn main", type: "submit" }, "Grant it"), h("button", { class: "btn plain", type: "button", onclick: () => ctx.toggle(key) }, "Never mind")),
    ctx.ui.problems[key] && h("span", { class: "problem" }, ctx.ui.problems[key]),
    h("span", { class: "hint" }, "An agent always has to say why, and can never approve, end a wait, add a machine or change a grant."));
}

// ---- ledger ----

export function ledger(ctx) {
  const check = ctx.verified(), events = ctx.events("");
  const typed = (ctx.ui.typed["find:ledger"] || "").toLowerCase();
  const shown = (events || []).filter((e) => !typed || e.summary.toLowerCase().includes(typed) || (ctx.state.names[e.actor] || e.actor).toLowerCase().includes(typed) || e.type.includes(typed));
  const sentence = !check ? `${plural(ctx.state.events, "event")} since ${day(ctx.state.first)}.`
    : check.intact ? `${plural(check.events, "event")} since ${day(ctx.state.first)}. Nothing was changed or removed.`
    : `The ledger doesn't check out: ${check.problem}.`;
  let last = "";
  return [
    h("h1", { class: `answer${check && !check.intact ? " problem" : ""}` }, sentence),
    h("p", { class: "after" }, "Every change to RAS is one of these, in order. Each carries the hash of the one before it, so the record can't be edited quietly."),
    h("div", { class: "part tools" }, field(ctx, "find:ledger", { class: "field find", placeholder: "Find by what happened, who did it, or kind", "aria-label": "Find an event", live: true })),
    !events ? empty("Reading the ledger…") : shown.length === 0 ? empty("Nothing in the last events matches that.")
      : h("div", { class: "list" }, [...shown].reverse().map((e) => {
        const date = day(e.at), first = date !== last;
        last = date;
        return [first && h("div", { class: "row event" }, h("b", {}, date)), eventRow(ctx, e)];
      })),
  ];
}
