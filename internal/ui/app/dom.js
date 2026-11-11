// Small helpers for building the page and for saying times the way people do.

const SVG = "http://www.w3.org/2000/svg";
const drawn = new Set(["svg", "path", "circle", "line", "text", "g", "rect", "title"]);

// h makes an element. Text always goes in as text, never as markup, so
// nothing a service or a person is called can become part of the page.
export function h(tag, attrs, ...children) {
  const el = drawn.has(tag) ? document.createElementNS(SVG, tag) : document.createElement(tag);
  for (const [name, value] of Object.entries(attrs || {})) {
    if (value == null || value === false) continue;
    if (name.startsWith("on")) el.addEventListener(name.slice(2), value);
    else el.setAttribute(name, value === true ? "" : value);
  }
  for (const child of children.flat(Infinity)) {
    if (child == null || child === false) continue;
    el.append(child.nodeType ? child : document.createTextNode(String(child)));
  }
  return el;
}

const two = (n) => String(n).padStart(2, "0");

// clock is a moment's time of day, to the second.
export function clock(iso) {
  const d = new Date(iso);
  return `${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())}`;
}

const months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

// day is a moment's date: "12 Nov", with the year when it isn't this one.
export function day(iso) {
  const d = new Date(iso);
  const year = d.getFullYear() === new Date().getFullYear() ? "" : ` ${d.getFullYear()}`;
  return `${d.getDate()} ${months[d.getMonth()]}${year}`;
}

// span is a length of time in the two largest units that matter.
export function span(seconds) {
  seconds = Math.max(0, Math.round(seconds));
  if (seconds < 60) return `${seconds} s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)} min${seconds % 60 ? ` ${seconds % 60} s` : ""}`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} h${Math.floor((seconds % 3600) / 60) ? ` ${Math.floor((seconds % 3600) / 60)} min` : ""}`;
  return `${Math.floor(seconds / 86400)} d${Math.floor((seconds % 86400) / 3600) ? ` ${Math.floor((seconds % 86400) / 3600)} h` : ""}`;
}

// ago is how long since a moment, or the date once that is clearer.
export function ago(iso, now = Date.now()) {
  const seconds = (now - new Date(iso).getTime()) / 1000;
  if (seconds < 45) return "just now";
  if (seconds < 86400) return `${span(seconds < 3600 ? Math.round(seconds / 60) * 60 : Math.round(seconds / 3600) * 3600)} ago`;
  return day(iso);
}

// until is how long is left before a moment.
export function until(iso, now = Date.now()) {
  return span((new Date(iso).getTime() - now) / 1000);
}

// plural says a count with its noun: "1 release", "3 releases".
export function plural(n, noun, many = noun + "s") {
  return `${n} ${n === 1 ? noun : many}`;
}

// list joins words the way a sentence does: "a, b and c".
export function list(words) {
  if (words.length < 2) return words.join("");
  return `${words.slice(0, -1).join(", ")} and ${words.at(-1)}`;
}
