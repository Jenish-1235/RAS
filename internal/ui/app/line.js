// The line: a release drawn as a track through its stages. Each stage is a
// stretch of track that ends at a stop. The steps of a stage are ticks
// along its stretch, and the release is wherever its current step is.

import { h } from "./dom.js";

// mood is the one state a release is in, which is the only colour it gets.
export function mood(release) {
  const needs = release.explanation?.needs;
  if (release.status === "progressing") return needs === "approval" || needs === "resume" ? "waiting" : "moving";
  if (release.status === "paused") return "waiting";
  if (release.status === "rolling-back" || release.status === "rolled-back") return "stopped";
  return release.status === "completed" ? "live" : "past";
}

// what says a step in words: "25%", "100%", or the job it runs.
export function what(step) {
  return step.run ? step.run : `${step.weight}%`;
}

// releaseLine draws a release. Small, it fits a row; large, it names its steps.
export function releaseLine(release, large = false) {
  const top = large ? 30 : 9, left = 7, r = large ? 6 : 4.5;
  const stages = release.stages, steps = release.steps || [];
  // Small, every stage is as long as the next, so rows line up. Large,
  // a stage is as long as its steps need to be named.
  const lengths = stages.map((_, i) => (large ? ((steps[i] || []).length + 1) * 62 : 78));
  const starts = lengths.map((_, i) => left + lengths.slice(0, i).reduce((sum, n) => sum + n, 0));
  const width = left + lengths.reduce((sum, n) => sum + n, 0) + (large ? 60 : 30), height = large ? 74 : 34;
  const feel = mood(release);
  const svg = h("svg", { class: `line ${feel}`, width, height, viewBox: `0 0 ${width} ${height}`, role: "img", "aria-label": release.explanation?.sentence || "" });
  const asking = feel === "waiting" && release.status === "progressing" ? stages.findIndex((st) => st.status === "pending") : -1;

  stages.forEach((stage, i) => {
    const from = starts[i], to = from + lengths[i];
    const its = steps[i] || [];
    const at = (j) => from + ((j + 1) * lengths[i]) / (its.length + 1);
    // How far along this stretch the release has come.
    let reached = from;
    if (stage.status === "completed") reached = to;
    else its.forEach((step, j) => { if (step.state === "done" || step.state === "now") reached = at(j); });
    svg.append(h("path", { class: "rail-off", d: `M${from} ${top}H${to}` }));
    if (reached > from) svg.append(h("path", { class: "rail-on", d: `M${from} ${top}H${reached}` }));

    its.forEach((step, j) => {
      const x = at(j), tall = large ? 6 : 4;
      svg.append(h("path", { class: `tick ${step.state}`, d: `M${x} ${top - tall}V${top + tall}` }, h("title", {}, `${what(step)} on ${stage.name}: ${step.state}`)));
      if (large) svg.append(h("text", { x, y: top - 13, class: step.state === "now" ? "at" : "" }, what(step)));
      if (step.state === "now" && feel === "moving") {
        svg.append(h("circle", { class: "halo", cx: x, cy: top, r: r + 4 }), h("circle", { class: "here", cx: x, cy: top, r }));
      }
    });
    if (i === asking) {
      const x = from + (large ? 26 : 18);
      svg.append(h("circle", { class: "halo", cx: x, cy: top, r: r + 4 }), h("circle", { class: "stop ask", cx: x, cy: top, r }, h("title", {}, `Waiting for approval before ${stage.name}`)));
    }
    const failed = its.some((step) => step.state === "failed");
    const state = stage.status === "completed" ? "done" : failed ? "failed" : "";
    svg.append(h("circle", { class: `stop ${state}`, cx: to, cy: top, r }));
    svg.append(h("text", { x: to, y: top + (large ? 26 : 21), class: stage.status === "progressing" || i === asking ? "at" : "" }, stage.name));
  });
  return svg;
}

// serviceLine draws what a service runs on each stage of its path: a full
// stop where the newest version is live, a ring where an older one is, and
// an empty stop where nothing runs.
export function serviceLine(service, large = false) {
  const stretch = large ? 190 : 78, top = large ? 14 : 9, left = large ? 84 : 30, r = large ? 6 : 4.5;
  const path = service.path || [], live = service.live || [];
  const width = left * 2 + Math.max(0, path.length - 1) * stretch, height = large ? 58 : 34;
  const svg = h("svg", { class: "line", width, height, viewBox: `0 0 ${width} ${height}`, role: "img", "aria-label": `${service.name} on ${path.map((st) => st.name).join(", ")}` });
  if (path.length > 1) svg.append(h("path", { class: "rail-off", d: `M${left} ${top}H${left + (path.length - 1) * stretch}` }));
  path.forEach((stage, i) => {
    const x = left + i * stretch, tag = live[i];
    const state = !tag ? "" : tag === service.latest ? "done" : "behind";
    svg.append(h("circle", { class: `stop ${state}`, cx: x, cy: top, r }, h("title", {}, tag ? `${stage.name} runs ${tag}` : `Nothing runs on ${stage.name}`)));
    svg.append(h("text", { x, y: top + (large ? 24 : 21), class: tag ? "at" : "" }, stage.name));
    if (large) svg.append(h("text", { x, y: top + 40 }, tag ? short(tag) : "nothing"));
  });
  return svg;
}

// short trims a long version tag to what tells versions apart.
export function short(tag) {
  return tag.length > 24 ? `${tag.slice(0, 22)}…` : tag;
}
