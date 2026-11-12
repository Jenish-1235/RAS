// One scroll is one release. Everything that moves on the page is moved by
// how far the reader has scrolled; only the dust and the plain drift by
// themselves, and not at all for a reader who asked for less motion.
document.documentElement.classList.add("js");
const $ = (s, el = document) => el.querySelector(s), $$ = (s, el = document) => [...el.querySelectorAll(s)];
const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
const clamp = (v, lo = 0, hi = 1) => Math.min(hi, Math.max(lo, v));
const within = (p, from, to) => clamp((p - from) / (to - from));
const ease = (t) => t * t * (3 - 2 * t);
// through says how far the reader is through a tall section whose stage stays put.
const through = (el) => { const r = el.getBoundingClientRect(); return clamp(-r.top / (r.height - innerHeight)); };

let mx = 0, my = 0, tx = 0, ty = 0; // where the pointer is, eased, from -1 to 1

// Dust hangs at every depth; the near motes pass faster than the far ones.
const canvas = $("#dust"), pen = canvas.getContext("2d");
let motes = [];
function size() {
  const dpr = Math.min(devicePixelRatio || 1, 2);
  canvas.width = innerWidth * dpr; canvas.height = innerHeight * dpr;
  pen.setTransform(dpr, 0, 0, dpr, 0, 0);
  pen.fillStyle = "#fff";
  if (!motes.length) motes = Array.from({ length: Math.round(innerWidth * innerHeight / 9000) }, () => ({ x: Math.random(), y: Math.random(), z: .15 + Math.random() * .85 }));
}
// The plain under the ring is rows of dots running towards the reader, the
// nearer rows wider apart. It is drawn here, and not as a tilted layer,
// because a browser may drop such a layer while it is out of sight.
function plain(t, lift) {
  const reach = innerHeight * .5, horizon = lift + innerHeight * .52, run = ((scrollY * .9 + t * .012) / 46) % 1;
  for (let row = 1; row < 26; row++) {
    const z = row - run, y = horizon + reach / z, gap = reach * .3 / z, middle = innerWidth / 2 - mx * 24 / z;
    if (z < .4 || y > innerHeight + 4) continue;
    pen.globalAlpha = Math.min(.6, (y - horizon) / innerHeight * 3);
    for (let x = middle - Math.ceil(middle / gap) * gap; x < innerWidth + gap; x += gap) {
      pen.beginPath(); pen.arc(x, y, Math.min(2.2, 1.8 / z + .35), 0, 7); pen.fill();
    }
  }
}
function dust(t) {
  pen.clearRect(0, 0, innerWidth, innerHeight);
  const below = hero.getBoundingClientRect().bottom;
  if (below > 0) plain(t, Math.min(0, below - innerHeight));
  for (const m of motes) {
    const y = (((m.y * innerHeight - scrollY * m.z * .3 - t * m.z * .004) % innerHeight) + innerHeight) % innerHeight;
    pen.globalAlpha = m.z * .55;
    pen.fillRect(m.x * innerWidth - mx * m.z * 18, y, m.z * 1.6, m.z * 1.6);
  }
}

// A statement lights up word by word as it rises through the window.
const lines = $$(".say p, p.say").map((p) => {
  p.innerHTML = p.textContent.split(" ").map((w) => `<span>${w}</span>`).join(" ");
  return { p, words: $$("span", p) };
});
function light() {
  for (const { p, words } of lines) {
    const r = p.getBoundingClientRect(), q = clamp((innerHeight * .88 - r.top) / (innerHeight * .5 + r.height));
    words.forEach((w, i) => w.classList.toggle("lit", i < q * words.length + .5));
  }
}

// The release: where the version is, what each stage shows and which
// sentence is said, all from how far the reader is through the section.
const trip = $(".journey"), comet = $(".comet"), person = $(".person");
const gates = $$(".gate"), stops = [$(".origin"), ...gates], beats = $$(".beats li");
const centre = (el) => el.offsetLeft + el.offsetWidth / 2;
const clock = (s) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, "0")}`;
function journey(back) {
  const p = through(trip), [build, staging, canary, production] = stops.map(centre), door = (canary + production) / 2;
  // First a version that goes all the way, then one that is taken back at canary.
  const way = p < .86
    ? [[0, build], [.1, build], [.22, staging], [.34, staging], [.44, canary], [.56, canary], [.62, door], [.7, door], [.74, production], [.86, production]]
    : [[.86, build], [.9, canary], [.94, canary], [.99, build], [1, build]];
  let i = way.findIndex(([at]) => at > p);
  if (i < 1) i = way.length - 1;
  const [t0, x0] = way[i - 1], [t1, x1] = way[i];
  const asks = p >= .56 && p < .7, worse = p >= .9, bad = worse && p < .975, done = p >= .86;
  comet.style.translate = `${x0 + (x1 - x0) * ease(within(p, t0, t1))}px 0`;
  comet.style.setProperty("--way", (x1 < x0) !== back ? -1 : 1);
  comet.style.color = asks ? "var(--wait)" : worse ? "var(--stop)" : "";
  comet.style.opacity = done ? within(p, .86, .87) * (1 - within(p, .97, .995)) : within(p, 0, .03);
  person.style.translate = `${door}px 0`;
  person.classList.toggle("here", asks);

  const held = within(p, .44, .56), out = within(p, .74, .86), share = out < .08 ? 0 : out < .4 ? 10 : out < .75 ? 50 : 100;
  const shows = [
    { fill: within(p, .22, .34), says: p < .22 ? "" : p < .34 ? "under load" : "passed" },
    { fill: bad ? .35 : held, says: bad ? "worse than before" : p < .44 ? "" : p < .56 ? `holding ${clock(300 * (1 - held))}` : "passed", tone: bad ? "bad" : "" },
    { fill: share / 100, says: asks ? "waits for a person" : share ? `${share}% of machines` : "", tone: asks ? "asks" : "" },
  ];
  gates.forEach((gate, n) => {
    const { fill, says, tone } = shows[n], live = done && !tone;
    gate.className = `gate ${tone || (live ? "live" : "")}`;
    $(".arc", gate).style.strokeDashoffset = 100 - 100 * (live ? 1 : fill);
    $("span", gate).textContent = live ? "live" : says;
  });
  const now = p < .1 ? 0 : p < .34 ? 1 : p < .56 ? 2 : p < .7 ? 3 : p < .86 ? 4 : 5;
  beats.forEach((beat, n) => beat.classList.toggle("now", n === now));
}

// The ledger's chain slides past as its section crosses the window.
const strip = $(".strip"), chain = $(".chain");
function slide() {
  const r = strip.getBoundingClientRect(), q = clamp((innerHeight - r.top) / (innerHeight + r.height));
  chain.style.setProperty("--slide", `${-q * Math.max(0, chain.offsetWidth - innerWidth)}px`);
}

const hero = $(".hero"), sky = $(".sky");
function scene(back) {
  hero.style.setProperty("--h", through(hero).toFixed(4));
  light(); journey(back); slide();
}
let seen = -1;
function frame(t) {
  mx += (tx - mx) * .06; my += (ty - my) * .06;
  if (hero.getBoundingClientRect().bottom > 0) {
    sky.style.setProperty("--mx", mx.toFixed(3)); sky.style.setProperty("--my", my.toFixed(3));
  }
  if (scrollY !== seen) { const back = scrollY < seen; seen = scrollY; scene(back); }
  dust(t);
  requestAnimationFrame(frame);
}
addEventListener("pointermove", (e) => { tx = e.clientX / innerWidth * 2 - 1; ty = e.clientY / innerHeight * 2 - 1; });
addEventListener("resize", () => { size(); seen = -1; if (still) { scene(false); dust(0); } });
size();
if (still) { scene(false); dust(0); addEventListener("scroll", () => { scene(scrollY < seen); seen = scrollY; dust(0); }, { passive: true }); }
else requestAnimationFrame(frame);
