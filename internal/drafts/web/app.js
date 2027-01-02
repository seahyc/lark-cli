"use strict";
const $ = (id) => document.getElementById(id);
const make = (tag, props = {}, ...children) => {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children.filter((c) => c !== null && c !== undefined && c !== ""));
  return node;
};
// Every shortcut needs ⌘ on a Mac and Ctrl elsewhere: a plain key never does anything.
const MAC = /Mac|iPhone|iPad/.test(navigator.platform);
const chord = (k) => (MAC ? { save: "↵", line: "⇧↵", go: "⌘↵", drop: "⌘⇧↵", next: "⌘⇧.", previous: "⌘⇧,", help: "⌘/" } : { save: "↵", line: "⇧ ↵", go: "Ctrl ↵", drop: "Ctrl ⇧ ↵", next: "Ctrl ⇧ .", previous: "Ctrl ⇧ ,", help: "Ctrl /" })[k];
const cap = (k) => make("kbd", { textContent: k, ariaHidden: "true" });
const bytes = (s) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
const text64 = (b) => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");

const VERSION = "PAGE_VERSION";
const LISTS = [
  { key: "pending", name: "Pending", empty: "Nothing waits for you." },
  { key: "working", name: "Working", empty: "No thread is working on one." },
  { key: "settled", name: "Settled", empty: "Nothing was decided in the last three days." },
];
const OPEN = ["pending", "working"]; // what is not decided yet
let items = new Map(LISTS.map((l) => [l.key, []]));
const MOVING = /^#(move|enrol)(=|$)/; // the steps of moving to a new address are not items
let notified = ""; // the notification that led here, to be reported once he is signed in
try { notified = sessionStorage.notified || ""; } catch { /* it is reported from here or not at all */ }
let chosen = MOVING.test(location.hash) ? "" : linked(); // the message in the main pane
// The item a link names. One in a notification carries "~" and the token of that notification.
function linked() {
  const [id, token] = location.hash.slice(1).split("~");
  if (token) { keepNotified(token); history.replaceState(null, "", id ? "#" + id : location.pathname); }
  return id;
}
function keepNotified(token) {
  notified = token;
  try { if (token) sessionStorage.notified = token; else delete sessionStorage.notified; } catch { /* until the page closes */ }
}
// What he wrote and has not sent. It waits for him while he looks at another draft, and
// in this browser when he closes the page.
const typed = new Map(); // draft id -> feedback he began to write
let compare = false; // the earlier version is open
const FOLDS = "folds";
let folded = { settled: true }; // the parts of the list he keeps closed, in this browser
try { folded = { ...folded, ...JSON.parse(localStorage.getItem(FOLDS)) }; } catch { /* nothing readable is kept */ }
const notes = new Map(); // draft id -> his comments, sent together
const picks = new Map(); // question id -> the choice he marked; 0 is his own answer
let shown = "", drawn = "";
let version = ""; // of the list on the page
let app = ""; // only this app's messages; empty for all
let sought = ""; // what he searches the list for
let moving = ""; // the address the page can move to
let vaulted = false; // a machine reports its vault, so approvals have their tab

async function call(path, body, signal) {
  const response = await fetch(path, body === undefined ? { headers: { "X-Page": VERSION }, signal } : {
    method: "POST", headers: { "Content-Type": "application/json", "X-Page": VERSION }, body: JSON.stringify(body),
  });
  const answer = await response.json().catch(() => ({}));
  // An older page may not show everything a message has, so it is never left open.
  if (response.status === 412 && !typed.has(chosen) && !uploading.size && Date.now() - (sessionStorage.reloaded || 0) > 10000) {
    sessionStorage.reloaded = Date.now();
    location.reload();
    await new Promise(() => {});
  }
  if (response.status === 401) { gate(); throw new Error(answer.error || "Sign in again."); }
  if (!response.ok) throw Object.assign(new Error(answer.error || "The server didn’t answer. Try again."), { from: answer.move_from });
  return answer;
}

// ---- telling the owner something ----

let quiet;
// Every notice leaves by itself, after long enough to read it, or on a tap. `stay` is for one that asks
// him to do something first.
function say(message, good, stay) {
  clearTimeout(quiet);
  $("notice").textContent = message;
  $("notice").hidden = !message;
  $("notice").className = good ? "good" : "";
  if (message && !stay) quiet = setTimeout(() => say(""), good ? 5000 : Math.max(8000, message.length * 70));
}
$("notice").onclick = () => say("");

// Buttons say what they do while they do it, and nothing can be pressed twice.
let busy = false;
async function during(button, label, work) {
  if (busy) return;
  busy = true;
  const before = [...button.childNodes];
  button.disabled = true;
  button.replaceChildren(label);
  say("");
  try { await work(); } catch (error) {
    say(error.name === "NotAllowedError" ? "The passkey was not confirmed. Nothing was sent." : error.message);
  }
  busy = false;
  button.disabled = false;
  button.replaceChildren(...before);
  if (going && (document.hidden || Date.now() >= going.due)) advance(); // it had to wait for this to end
}

// ---- passkey ----

async function passkey(options, signal) {
  if (!window.PublicKeyCredential) throw new Error("This browser can’t use your passkey. Open the page in Safari.");
  const got = await navigator.credentials.get({ signal, publicKey: {
    ...options, challenge: bytes(options.challenge),
    allowCredentials: options.allowCredentials.map((c) => ({ ...c, id: bytes(c.id) })),
  } });
  return {
    id: got.id, client_data: text64(got.response.clientDataJSON),
    auth_data: text64(got.response.authenticatorData), signature: text64(got.response.signature),
  };
}

// Signed out, the whole screen is the picture and one invisible button: the passkey
// prompt comes up by itself, and a click, a tap or a key brings it back.
const AGAIN = `${matchMedia("(pointer: coarse)").matches ? "Tap" : "Click"} anywhere to use your passkey.`;
function nudge(text, now) {
  $("gate-text").textContent = text;
  $("gate-text").classList.toggle("now", !!now); // otherwise it only fades in if he is left waiting
}
function stage() {
  $("gate").classList.remove("steps");
  $("gate").querySelector("h1").textContent = "Waiting for you";
  $("sign-in").textContent = $("sign-in").ariaLabel = "Continue with passkey";
  $("sign-in").disabled = false;
  $("sign-in").onclick = knock;
}

let asked = false;
function gate() {
  shown = drawn = "";
  $("app").hidden = true;
  $("side").replaceChildren();
  $("main").replaceChildren();
  stage();
  $("gate").hidden = false;
  const able = !!window.PublicKeyCredential;
  $("gate-help").hidden = able;
  $("sign-in").hidden = !able;
  $("gate-text").hidden = !able;
  $("safari").href = "x-safari-" + location.href;
  if (!able) return;
  if (!$("gate-text").textContent) nudge(AGAIN);
  if (asked) return; // it asks once by itself, never in a loop
  asked = true;
  // A browser refuses a hidden page, so it asks when the page is first seen.
  if (!document.hidden) return knock();
  document.addEventListener("visibilitychange", () => { if (!$("gate").hidden) knock(); }, { once: true });
}

// One prompt at a time. A new click replaces a prompt that never came up.
let knocking = null, entering = false;
async function knock() {
  if (entering || !window.PublicKeyCredential) return;
  knocking?.abort();
  const mine = knocking = new AbortController();
  say("");
  nudge(AGAIN);
  try { await enter(mine.signal); } catch (error) {
    if (!mine.signal.aborted) nudge(`${error.name === "NotAllowedError" ? "Not confirmed." : error.message} ${AGAIN}`, true);
  }
  entering = false;
}

async function enter(signal) {
  const asking = await call("/api/login/begin", {});
  if (signal.aborted) return;
  const credential = await passkey(asking.options, signal);
  entering = true;
  await call("/api/login/finish", { ticket: asking.ticket, credential });
  nudge("");
  if (MOVING.test(location.hash)) return movePage();
  await refresh(true);
}

document.addEventListener("keydown", (e) => {
  if ($("gate").hidden || $("gate").classList.contains("steps") || e.repeat || e.isComposing || e.metaKey || e.ctrlKey || e.altKey) return;
  if (/^(Tab|Escape|Shift|Control|Alt|Meta|CapsLock|F\d+)$/.test(e.key) || e.target.closest?.("a, dialog")) return;
  e.preventDefault();
  knock();
});

// The one button of the page in front of the app: what it says and does.
function door(heading, text, label, meanwhile, work) {
  $("gate").classList.add("steps"); // a step of a move is read first, so it keeps its card
  $("gate-text").hidden = false;
  $("sign-in").ariaLabel = null;
  $("gate").querySelector("h1").textContent = heading;
  $("gate-text").textContent = text;
  $("sign-in").textContent = label;
  $("sign-in").onclick = () => during($("sign-in"), meanwhile, work);
}
stage();

// ---- the picture behind the sign-in ----

// A kaleidoscope falling into itself. Everything drifts: nothing blinks or cuts, and with
// reduced motion it is one still picture. It draws while the sign-in is up and seen.
function trip() {
  const canvas = $("trip"), gl = canvas.getContext("webgl", { antialias: false });
  if (!gl) return;
  const program = gl.createProgram();
  for (const [type, source] of [[gl.VERTEX_SHADER, "attribute vec2 p;void main(){gl_Position=vec4(p,0,1);}"], [gl.FRAGMENT_SHADER, `#ifdef GL_FRAGMENT_PRECISION_HIGH
precision highp float;
#else
precision mediump float;
#endif
uniform vec2 size, look; uniform vec3 tap; uniform float t;
vec3 hue(float x){return .5+.5*cos(6.2832*(x+vec3(0.,.33,.67)));}
mat2 turn(float a){return mat2(cos(a),sin(a),-sin(a),cos(a));}
float fold(float a,float n){float s=6.2832/n;return abs(mod(a,s)-.5*s);}
void main(){
  float unit=min(size.x,size.y);
  vec2 p=(2.*gl_FragCoord.xy-size)/unit;
  vec2 from=p-(2.*tap.xy-size)/unit;
  float ring=length(from)-tap.z*1.6;
  p+=normalize(from+.0001)*.09*sin(ring*14.)*exp(-ring*ring*18.-tap.z*1.4);
  p-=look*.22*exp(-length(p)*.8);
  float r=length(p)+.0001, a=atan(p.y,p.x);
  float deep=log(r)-t*.09;
  float twist=a+t*.04+.35*sin(deep*1.7+t*.07);
  float f=fold(twist,10.);
  vec2 q=vec2(cos(f),sin(f))*(2.4+1.1*sin(deep*2.2))+vec2(deep*1.3,0.);
  float glow=0.;
  for(int i=0;i<5;i++){
    float k=float(i)+1.;
    q+=.58/k*vec2(sin(k*q.y*1.3+t*.17+k),cos(k*q.x*1.1-t*.13+2.*k));
    q*=turn(.5+.05*sin(t*.05));
    glow+=.022/(abs(sin(q.x*1.5+deep*3.)*cos(q.y*1.3-t*.11))+.07)/k;
  }
  float v=.5*sin(q.x*1.5)+.5*cos(q.y*1.7);
  vec3 c=hue(v*.62+deep*.8+.12*sin(a*5.+deep*3.)-t*.028);
  c*=.1+.86*pow(.5+.5*cos(4.*v+deep*9.-t*.2),1.6);
  c+=hue(v*.3-deep*.5+t*.033+.5)*glow*1.3;
  float petals=fold(a-t*.06+.2*sin(r*3.-t*.2),16.);
  c+=hue(r*.6-t*.05)*.22*smoothstep(.2,0.,petals)*smoothstep(.25,1.1,r);
  c*=smoothstep(0.,.22,r);
  c+=hue(t*.04+r*1.5)*.5*exp(-r*r*38.);
  c*=1.-.3*smoothstep(1.2,2.8,r);
  c=mix(vec3(dot(c,vec3(.3,.59,.11))),c,1.35)*vec3(1.04,.84,1.08);
  gl_FragColor=vec4(clamp(c,0.,1.),1.);
}`]]) {
    const shader = gl.createShader(type);
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    gl.attachShader(program, shader);
  }
  gl.linkProgram(program);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) { canvas.hidden = true; return; }
  gl.useProgram(program);
  gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
  gl.enableVertexAttribArray(0);
  gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
  const at = (name) => gl.getUniformLocation(program, name);
  const size = at("size"), time = at("t"), look = at("look"), tap = at("tap");
  const still = matchMedia("(prefers-reduced-motion: reduce)");
  let frame = 0, x = 0, y = 0, towardX = 0, towardY = 0, tapped = [0, 0, -1e9];
  const draw = (ms) => {
    frame = 0;
    if ($("gate").hidden) return;
    // A million pixels or so is sharp enough for this, and easy on a phone.
    const scale = Math.min(devicePixelRatio, 1.25, Math.sqrt(1.6e6 / (canvas.clientWidth * canvas.clientHeight || 1)));
    const w = Math.ceil(canvas.clientWidth * scale), h = Math.ceil(canvas.clientHeight * scale);
    if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; gl.viewport(0, 0, w, h); }
    x += (towardX - x) * .04;
    y += (towardY - y) * .04;
    const age = (ms - tapped[2]) / 1000;
    gl.uniform2f(size, w, h);
    gl.uniform2f(look, x, y);
    gl.uniform3f(tap, tapped[0] * w, tapped[1] * h, still.matches || !(age < 6) ? 60 : Math.max(0, age));
    gl.uniform1f(time, still.matches ? 12 : 12 + ms / 1000);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
    if (!still.matches) frame = requestAnimationFrame(draw);
  };
  const wake = () => { if (!frame) frame = requestAnimationFrame(draw); };
  addEventListener("pointermove", (e) => {
    if (still.matches) return;
    towardX = e.clientX / innerWidth * 2 - 1;
    towardY = 1 - e.clientY / innerHeight * 2;
  }, { passive: true });
  addEventListener("pointerdown", (e) => { tapped = [e.clientX / innerWidth, 1 - e.clientY / innerHeight, performance.now()]; }, { passive: true });
  new MutationObserver(wake).observe($("gate"), { attributeFilter: ["hidden"] });
  addEventListener("resize", wake);
  still.addEventListener("change", wake);
  wake();
}
trip();

// ---- moving to a new address ----

// Three screens: start it (old address), make a passkey there (new address), and
// sign the move with the old passkey (old address again).
async function movePage() {
  const [, step, ticket] = location.hash.match(/^#(move|enrol)=?(.*)$/);
  $("app").hidden = true;
  $("gate").hidden = false;
  $("gate-help").hidden = !!window.PublicKeyCredential;
  $("sign-in").hidden = !window.PublicKeyCredential;
  const first = ticket.startsWith("first-"); // `lark draft enrol`: the page has no passkey yet
  if (step === "enrol") return door("Add a passkey", first ? `It is for ${location.host}.` : `Step 1 of 2. It is for ${location.host}. Your old one stays until step 2.`, "Add passkey", "Waiting for passkey…", async () => {
    const { options } = await call("/api/enrol/begin", { ticket });
    const made = await navigator.credentials.create({ publicKey: { ...options, challenge: bytes(options.challenge), user: { ...options.user, id: bytes(options.user.id) } } });
    const answer = await call("/api/enrol/finish", { ticket, id: made.id, client_data: text64(made.response.clientDataJSON), auth_data: text64(made.response.getAuthenticatorData()), public_key: text64(made.response.getPublicKey()) });
    location.assign(answer.url);
  });
  const answer = await call("/api/move").catch(() => null); // signed out: the gate is up, and comes back here
  if (!answer) return;
  const { to } = answer;
  if (!to) return location.replace("/"); // it has moved already: an old link to these steps
  if (ticket) return door("Confirm the move", `Step 2 of 2. This moves the page to ${new URL(to).host}, and only the passkey you added there will work. Continue only if you added it just now.`, "Confirm with passkey", "Waiting for passkey…", async () => {
    const asking = await call("/api/move/sign", { ticket });
    const answer = await call("/api/move/finish", { ticket: asking.ticket, credential: await passkey(asking.options) });
    location.assign(answer.url);
  });
  door("Move this page", "You add a passkey at the new address, then confirm with your current one. Old links keep working.", "Start the move", "Starting…", async () => {
    const answer = await call("/api/move/begin", {});
    location.assign(answer.url);
  });
}

// ---- words ----

const clock = (iso) => {
  const d = new Date(iso), today = new Date().toDateString() === d.toDateString();
  return d.toLocaleString([], today ? { hour: "numeric", minute: "2-digit" } : { ...(Math.abs(Date.now() - d) < 6 * DAY ? { weekday: "short" } : { day: "numeric", month: "short" }), hour: "numeric", minute: "2-digit" });
};
// When a message goes out: always Singapore time, whatever this device is set to.
const SGT = 8 * 3600e3, DAY = 86400e3;
const there = (at) => new Date(new Date(at).getTime() + SGT); // its UTC parts read as Singapore's
const midnight = (days) => Math.floor((Date.now() + SGT) / DAY + days) * DAY - SGT;
function when(at) {
  const d = there(at), days = Math.round((new Date(at) - midnight(0)) / DAY - 0.5), time = `${d.getUTCHours()}:${String(d.getUTCMinutes()).padStart(2, "0")}`;
  const day = days === 0 ? "" : days === 1 ? "tomorrow " : d.toLocaleDateString("en-GB", { timeZone: "UTC", weekday: "short", ...(days > 6 || days < 0 ? { day: "numeric", month: "short" } : {}) }) + " ";
  return day + time + (new Date().getTimezoneOffset() === -480 ? "" : " Singapore time");
}
const coming = (d) => !!d.send_at && new Date(d.send_at) > Date.now() + 30000;
function age(iso) {
  const m = Math.max(0, Math.round((Date.now() - new Date(iso)) / 60000));
  return m < 1 ? "now" : m < 60 ? `${m} min` : m < 1440 ? `${Math.round(m / 60)} h` : `${Math.round(m / 1440)} d`;
}
// A T3 thread's own kind of address opens nothing in a browser, so it goes to T3's web page
// for that thread. Any other address stays as it is; a T3 one that cannot be read is none.
const T3_THREAD = /^t3-thread:\/\/v[12]\/([\w.%:-]+)\/([\w.%:-]+)$/;
const web = (address) => {
  if (!address.startsWith("t3-thread:")) return address;
  const found = T3_THREAD.exec(address);
  // T3 writes its ids as they are, and its web page decodes them once.
  return found ? `https://app.t3.codes/threads/${encodeURIComponent(found[1])}/${encodeURIComponent(found[2])}` : "";
};
const plain = (text) => text.replace(/@\{([^}]*)\}/g, "@$1").replace(/\*\*(.+?)\*\*/g, "$1").replace(/\[([^\]]+)\]\(t3-thread:[^)\s]+\)/g, "$1").replace(/\[([^\]]+)\]\((https?:[^)\s]+)\)/g, "$1 ($2)");
const title = (t) => t.title || "Untitled thread";
const ended = { sent: "Sent", rejected: "Rejected", withdrawn: "Withdrawn", expired: "Expired", sending: "Being sent, not confirmed yet", failed: "Lark refused it", unsure: "Unclear. Check the chat", answered: "Answered" };
// How it ended, or who works on it now: a mark, words and a colour, and the message itself fades.
function outcome(d) {
  const say = (mark, text, kind) => ({ mark, text, kind });
  if (d.vault) return null; // listed only while it waits
  if (d.group === "scheduled" && stay?.id === d.id) return say("✓", `Approved. Goes out ${when(d.send_at).replace(/^(?=\d)/, "at ")}`, "good");
  if (d.group === "sent" && d.also_to_group && d.note) return say("!", "Sent in the thread. Check the group copy", "bad");
  if (d.group === "sent") return say("✓", `Sent ${clock(d.decided)}`, "good");
  if (d.group === "changing" && d.bot) return say("↻", `Feedback sent, ${d.sender} is rewriting it`, "work");
  if (d.group === "changing") return say("↻", "Feedback sent, being reworked", "work");
  if (d.group !== "closed") return null;
  if (d.state === "sending") return say("…", ended.sending, "wait");
  if (d.state === "answered") return say("✓", d.question?.link ? d.answer?.label || "Answered" : "Answered" + (d.answer?.label ? ": " + d.answer.label : ""), "good");
  if (d.state === "failed") return say("!", `Not sent. ${d.app} refused it`, "bad");
  if (d.state === "unsure") return say("!", "Unclear if it was sent. Check the chat", "bad");
  return say("×", `${ended[d.state] || d.state}, not sent`, "gone");
}
const stamp = (d) => { const o = outcome(d); return make("span", { className: "stamp " + o.kind }, make("b", { textContent: o.mark, ariaHidden: "true" }), o.text); };
const faded = (d) => (["good", "work", "gone"].includes(outcome(d)?.kind) ? " done" + (stay?.id === d.id && Date.now() - stay.just < 3000 ? " just" : "") : "");
const fresh = (d) => d.group === "needs" && !!d.before;

// ---- pieces ----

// A chat's own picture helps to know it at a glance. A letter in a square would say nothing its name does not.
function face(d) {
  if (d.question || d.vault || !d.to.avatar) return "";
  const picture = make("img", { src: "/api/images/" + d.to.avatar, alt: "" });
  const box = make("span", { className: "face", ariaHidden: "true" }, picture);
  picture.onerror = () => box.remove();
  return box;
}

function segment(s) {
  if (s.file) return make("a", { className: "file", href: `/api/images/${s.file}?file`, download: s.text }, make("strong", { textContent: s.text }), make("small", { textContent: s.size < 1e6 ? `${Math.max(1, Math.round(s.size / 1e3))} KB` : `${(s.size / 1e6).toFixed(1)} MB` }));
  if (s.cover) {
    const film = make("video", { src: "/api/images/" + s.image, poster: "/api/images/" + s.cover, controls: true, playsInline: true, preload: "metadata", ariaLabel: s.name });
    const node = make("span", { className: "picture film" }, film, make("small", { textContent: s.name }));
    film.onerror = () => node.replaceWith(make("span", { className: "warn", textContent: `${s.name} could not be played.${find(chosen)?.decided ? "" : " Reload the page before you approve this."}` }));
    return node;
  }
  if (s.image) {
    const picture = make("img", { src: "/api/images/" + s.image, alt: s.name });
    const node = make("button", { type: "button", className: "picture" }, picture, make("small", { textContent: `${s.name} · Enlarge` }));
    node.dataset.image = s.image;
    node.onclick = () => enlarge(picture, s);
    picture.onerror = () => node.replaceWith(make("span", { className: "warn", textContent: `${s.name} could not be shown.${find(chosen)?.decided ? "" : " Reload the page before you approve this."}` }));
    return node;
  }
  if (s.at) {
    const t = find(chosen)?.tags?.find((t) => t.id === s.who);
    return make("span", { className: "at" + (t?.away ? " away" : t?.you ? " you" : ""), textContent: "@" + s.at, title: t?.away ? "Not in this chat" : "" });
  }
  if (s.href) {
    const href = web(s.href), safe = /^https?:\/\//i.test(href);
    const link = make("a", { textContent: s.text, rel: "noreferrer", target: "_blank" });
    if (safe) link.href = href;
    return s.text === s.href || s.href.startsWith("t3-thread:") ? link : make("span", {}, link, make("span", { className: "url", textContent: ` (${s.href})` }));
  }
  const parts = inline(s.text);
  let node = parts.length === 1 && typeof parts[0] === "string" ? document.createTextNode(s.text) : make("span", {}, ...parts);
  if (s.italic) node = make("em", {}, node);
  if (s.bold) node = make("strong", {}, node);
  return node;
}

// A picture over the whole screen: high enough to read, moved by scrolling. A tap on it shows all of it.
function enlarge(picture, s) {
  const big = make("img", { src: picture.src, alt: picture.alt });
  const close = make("button", { type: "button", className: "primary", textContent: "Close" });
  const sheet = make("div", { className: "sheet" }, big), d = find(chosen);
  const box = make("dialog", { className: "viewer" }, make("div", { className: "scroll" }, sheet), close);
  big.onclick = () => { if (!box.classList.contains("mark")) box.classList.toggle("whole"); };
  if (notable(d)) {
    const mark = make("button", { type: "button", className: "primary area", textContent: "Comment on an area" });
    mark.onclick = () => { box.classList.toggle("mark"); mark.textContent = box.classList.contains("mark") ? "Drag over the area" : "Comment on an area"; };
    box.append(mark);
    const drawn = () => { sheet.querySelectorAll("i").forEach((i) => i.remove()); for (const n of of(d)) if (n.image === s.image) sheet.append(frame(n.area, big)); };
    big.decode().then(drawn, () => {});
    areas(sheet, big, (area) => comment(d, { image: s.image, name: s.name, area }, () => { mark.click(); drawn(); }));
  }
  dialog(box, close);
}

function dialog(box, close) {
  close.onclick = () => box.close();
  box.onclose = () => box.remove();
  document.body.append(box);
  box.showModal();
}

// ---- files he attaches ----

const MAX_FILE = 20 * 2 ** 20, MAX_FILES = 10, MAX_SIDE = 4096;
const files = new Map(); // draft id -> what he attached beside the box, saved with what he wrote
const uploading = new Map(); // box -> what is on its way to it
const fileSize = (n) => (n < 1e6 ? `${Math.max(1, Math.round(n / 1e3))} KB` : `${(n / 1e6).toFixed(1)} MB`);
const fileAt = (f) => `/api/files/${f.sha256}`;
const download = (f) => `${fileAt(f)}?name=${encodeURIComponent(f.name)}`;

// A photo is drawn again before it leaves his device, so where it was taken does not go with it.
async function clean(file) {
  if (!/^image\/(jpeg|png|webp|heic|heif|avif|tiff)$/.test(file.type) && !/\.(heic|heif)$/i.test(file.name)) return file;
  let picture;
  try { picture = await createImageBitmap(file, { imageOrientation: "from-image" }); } catch {
    throw new Error(`${file.name} can’t be read here, so its location can’t be removed. Attach it as a JPEG or PNG.`);
  }
  const scale = Math.min(1, MAX_SIDE / Math.max(picture.width, picture.height));
  const canvas = make("canvas", { width: Math.round(picture.width * scale) || 1, height: Math.round(picture.height * scale) || 1 });
  canvas.getContext("2d").drawImage(picture, 0, 0, canvas.width, canvas.height);
  picture.close();
  const type = /png|webp/.test(file.type) ? "image/png" : "image/jpeg";
  const blob = await new Promise((done) => canvas.toBlob(done, type, 0.92));
  if (!blob) throw new Error(`${file.name} can’t be prepared here. Try a smaller picture.`);
  return new File([blob], file.name.replace(/\.[^.]*$/, "") + (type === "image/png" ? ".png" : ".jpg"), { type });
}

async function upload(file) {
  const ready = await clean(file);
  if (!ready.size) throw new Error(`${file.name} is empty.`);
  if (ready.size > MAX_FILE) throw new Error(`${file.name} is over 20 MB.`);
  const response = await fetch("/api/files?name=" + encodeURIComponent(ready.name || "file"), { method: "POST", headers: { "Content-Type": "application/octet-stream", "X-Page": VERSION }, body: ready });
  const answer = await response.json().catch(() => ({}));
  if (response.status === 401) gate();
  if (!response.ok) throw new Error(answer.error || `${file.name} didn’t upload. Try again.`);
  return answer;
}

// What is on its way to a box is there before what the box holds is sent.
const arrived = (key) => Promise.all([...(uploading.get(key) || [])].map((u) => u.done));
const redraw = (key) => { for (const list of document.querySelectorAll(".chips")) if (list.dataset.box === key) list.draw(); };

// One file chooser, outside what is drawn again: the list may change while he chooses.
let picking = null;
const chooser = make("input", { type: "file", multiple: true, hidden: true, id: "chooser" });
chooser.onchange = () => { picking?.([...chooser.files]); chooser.value = ""; };

// The files of one box: the button that picks them and the list of what is there. Paste
// and drop reach it too. `list` gives what is attached, `keep` saves it.
function attacher(key, list, keep, changed = () => {}) {
  const chips = make("ul", { className: "chips", ariaLabel: "Attached files" });
  chips.dataset.box = key;
  chips.draw = () => {
    chips.replaceChildren(...list().map((f) => {
      const drop = make("button", { type: "button", textContent: "×", ariaLabel: `Remove ${f.name}` });
      drop.onclick = () => { keep(list().filter((o) => o !== f)); redraw(key); };
      return make("li", {}, f.image ? make("img", { src: fileAt(f), alt: "" }) : "", make("span", { textContent: `${f.name} · ${fileSize(f.size)}` }), drop);
    }), ...[...(uploading.get(key) || [])].map((u) => make("li", { className: "coming" }, make("span", { textContent: `Uploading ${u.name}…` }))));
    changed();
  };
  const add = (picked) => {
    for (const file of picked) {
      const on = uploading.get(key) || new Set();
      if (list().length + on.size >= MAX_FILES) { say(`Attach ${MAX_FILES} files at most.`); break; }
      const one = { name: file.name || "file" };
      uploading.set(key, on.add(one));
      const over = () => { on.delete(one); if (!on.size) uploading.delete(key); };
      one.done = upload(file).then((f) => { over(); keep([...list(), f]); redraw(key); }, (error) => { over(); redraw(key); say(error.message); throw error; });
      one.done.catch(() => {});
    }
    redraw(key);
  };
  const pick = make("button", { type: "button", className: "text attach", textContent: "Attach" });
  pick.onclick = () => { picking = add; chooser.click(); };
  const reach = (area, over) => {
    area.addEventListener("paste", (e) => {
      const pasted = [...e.clipboardData.files];
      if (!pasted.length || e.clipboardData.getData("text/plain")) return; // words are pasted as words
      e.preventDefault();
      add(pasted);
    });
    over.addEventListener("drop", (e) => { if (!e.dataTransfer.files.length) return; e.preventDefault(); add([...e.dataTransfer.files]); });
  };
  chips.draw();
  return { pick, chips, reach };
}
// A file dropped beside a box must not open in place of the page.
for (const kind of ["dragover", "drop"]) addEventListener(kind, (e) => { if (e.dataTransfer?.types.includes("Files")) e.preventDefault(); });

// Files he has sent: pictures as they look, the rest by name, to download.
function handed(list) {
  if (!list?.length) return "";
  return make("div", { className: "files" }, ...list.map((f) => (f.image
    ? make("a", { href: fileAt(f), target: "_blank", rel: "noreferrer", title: f.name }, make("img", { src: fileAt(f), alt: f.name, loading: "lazy" }))
    : make("a", { className: "doc", href: download(f), download: f.name, textContent: `${f.name} · ${fileSize(f.size)}` }))));
}
const sentWith = (x) => [...(x?.files || []), ...(x?.notes || []).flatMap((n) => n.files || [])];

// ---- comments on a passage or an area ----

const SAVED = "feedback";
function save() {
  const all = {}, at = Date.now();
  for (const id of new Set([...typed.keys(), ...notes.keys(), ...files.keys()])) {
    if (find(id)?.parts) parts.set(id, find(id).parts);
    all[id] = { text: typed.get(id), notes: notes.get(id), files: files.get(id), at: ages.get(id) || at, parts: parts.get(id) };
  }
  try { localStorage.setItem(SAVED, JSON.stringify(all)); } catch { say("This browser can’t keep your comments. Share them before you close the page.", false, true); }
}
const ages = new Map(); // draft id -> when what he wrote there was first saved
const parts = new Map(); // id of a combined draft -> the drafts in it
function load() {
  let all = {};
  try { all = JSON.parse(localStorage.getItem(SAVED)) || {}; } catch { /* nothing readable is kept */ }
  typed.clear(); notes.clear(); files.clear(); ages.clear(); parts.clear();
  for (const [id, kept] of Object.entries(all)) {
    if (Date.now() - kept.at > 30 * 864e5) continue; // the draft is long gone
    ages.set(id, kept.at);
    if (kept.text) typed.set(id, kept.text);
    if (kept.parts) parts.set(id, kept.parts);
    if (kept.files?.length) files.set(id, kept.files);
    const list = kept.notes?.filter((n) => n?.id && (n.comment || n.files?.length || n.reply?.trim() || n.more?.length));
    if (list?.length) notes.set(id, list);
  }
}
addEventListener("storage", (e) => { if (e.key !== SAVED) return; load(); if (!typing()) render(true); }); // another tab
function write(id, text) { if (text?.trim()) typed.set(id, text); else typed.delete(id); save(); }
function hold(id, list) { if (list?.length) files.set(id, list); else files.delete(id); save(); }
function pin(id, list) { if (list?.length) notes.set(id, list); else notes.delete(id); save(); if (items.size) goAlong(); }
// Takes out what a request carried. What he wrote while it was on its way stays.
const carry = (d) => ({ text: typed.get(d.id) || "", list: [...of(d)], files: [...(files.get(d.id) || [])] });
// What he wrote under one comment: its first words, what he appended, and what he is writing.
const wrote = (n) => [n.comment, ...(n.more || []), n.reply?.trim()].filter(Boolean);
const unchanged = (a, b) => a.id === b.id && String(wrote(a)) === String(wrote(b)) && (a.files || []).length === (b.files || []).length;
function sent(id, { text, list, files: gone }) {
  hold(id, files.get(id)?.filter((f) => !gone.some((g) => g.sha256 === f.sha256)));
  if ((typed.get(id) || "") === text) typed.delete(id);
  for (const o of find(id)?.parts || parts.get(id) || []) if (notes.has(o)) pin(o, notes.get(o).filter((n) => !list.some((x) => unchanged(x, n))));
  pin(id, (notes.get(id) || []).filter((n) => !list.some((o) => unchanged(o, n))));
}

const notable = (d) => !!d && !d.vault && (d.group === "needs" || d.group === "changing");
const of = (d) => notes.get(d.id) || [];
const said = (d) => typed.has(d.id) || of(d).length > 0 || files.has(d.id) || uploading.has(d.id);
const outgoing = (d) => of(d).map((n) => ({ id: n.id, on: n.on, quote: n.quote, before: n.before, after: n.after, start: n.start, end: n.end, draft: n.draft, rev: n.rev, image: n.image, area: n.area, comment: wrote(n)[0] || "", more: wrote(n).slice(1), files: n.files, earlier: earlier(d, n) }));
// The names of files stand in the words for the thread; here the files themselves are shown.
const wished = (d) => { const f = d.feedback?.at(-1); return (f?.own || f?.text || "").replace(/\s*\[attached: [^\]\n]*\]/g, "").trim(); };
const count = (n) => `${n} ${n === 1 ? "comment" : "comments"}`;
// The comments he shared stay on the item. Resolved ones are shown only when he asks.
const showing = new Set(); // ids of items whose resolved comments he opened
const shared = (d) => (d.comments || []).filter((c) => showing.has(d.id) || !c.resolved).map((c) => ({ ...c, shared: true }));
const all = (d) => [...shared(d), ...of(d).filter((n) => !n.on)];
// A comment stays with the text it is about. This says when a newer version does not have that text.
const bare = (text) => text.replace(/\]\([^)\s]*\)|[\s*_~`[\]]+/g, "");
function earlier(d, n) {
  if (!n.rev || n.rev === d.rev) return false;
  const q = d.question, text = q ? [q.question, q.action, q.exact, q.context, q.risks, q.effects, q.trade_offs, q.because, ...q.choices.flatMap((c) => [c.label, c.detail])].join(" ") : d.lines.flat().map((s) => s.at ? "@" + s.at : s.text || "").join(" ");
  return n.image ? !d.images?.some((i) => i.sha256 === n.image) : !!n.quote && !bare(text).includes(bare(n.quote));
}
// When drafts are combined or separated, here or by a thread, what he wrote goes along: to
// the combined one, or to every part of it, as shared feedback does.
function goAlong() {
  let moved = false;
  for (const id of new Set([...typed.keys(), ...notes.keys(), ...files.keys()])) {
    if (find(id)) continue;
    const open = OPEN.flatMap((k) => items.get(k)), whole = open.find((d) => d.parts?.includes(id));
    const to = whole ? [whole] : open.filter((d) => parts.get(id)?.includes(d.id));
    if (!to.length) continue;
    for (const d of to) {
      notes.set(d.id, [...of(d), ...(notes.get(id) || []).filter((n) => !of(d).some((o) => o.id === n.id))]);
      if (typed.has(id)) typed.set(d.id, [typed.get(d.id), typed.get(id)].filter(Boolean).join("\n\n"));
      if (!of(d).length) notes.delete(d.id);
      if (files.has(id)) files.set(d.id, [...(files.get(d.id) || []).filter((f) => !files.get(id).some((o) => o.sha256 === f.sha256)), ...files.get(id)]);
    }
    typed.delete(id); notes.delete(id); files.delete(id); moved = true;
  }
  if (moved) save();
}

// Enter saves a comment, and Shift+Enter begins a new line. A phone's keyboard has no
// Shift+Enter, so there it begins a line and the button saves.
const enters = (e) => e.key === "Enter" && !e.shiftKey && !e.altKey && !e.metaKey && !e.ctrlKey && !e.isComposing && e.keyCode !== 229 && !e.repeat && !finger.matches; // 229: Safari, while a word is composed

// Asks for the comment. One with an id is changed.
function comment(d, about, done) {
  const area = make("textarea", { rows: 3, value: about.comment || "", placeholder: "Your comment", ariaLabel: "Your comment" });
  const add = make("button", { type: "button", className: "primary" }, "Save comment", cap("↵")), close = make("button", { type: "button", className: "quiet", textContent: "Cancel" });
  const box = make("dialog", { className: "note" }, about.quote || about.image ? make("blockquote", {}, ...(about.quote ? cited(about) : [`${about.name}, the area you marked`])) : "", area, make("div", { className: "does" }, close, add));
  const key = "note:" + crypto.randomUUID();
  let mine = [...(about.files || [])];
  const with_ = attacher(key, () => mine, (list) => { mine = list; });
  box.insertBefore(with_.chips, box.lastChild);
  box.lastChild.prepend(with_.pick);
  with_.reach(area, box);
  add.onclick = async () => {
    if (uploading.has(key)) { add.disabled = true; try { await arrived(key); } catch { return; } finally { add.disabled = false; } }
    if (!box.open) return; // he gave it up while a file was on its way
    if (!area.value.trim() && !mine.length) return area.focus();
    const note = { id: crypto.randomUUID(), draft: d.id, rev: d.rev, ...about, comment: area.value.trim(), files: mine }, list = of(d);
    pin(d.id, list.some((n) => n.id === note.id) ? list.map((n) => (n.id === note.id ? note : n)) : [...list, note]);
    box.close();
    render(true);
    done?.();
  };
  area.onkeydown = (e) => { if (enters(e) || e.key === "Enter" && held(e) && !e.repeat) { e.preventDefault(); e.stopPropagation(); add.click(); } }; // the page must not take it for "send"
  dialog(box, close);
  area.focus();
}

// Comments stand in the right margin, level with their passage, where the screen is
// wide enough, and behind one row that counts them where it is not. Neither takes any
// height from the message.
const roomy = matchMedia("(min-width: 1280px)");
let marks = []; // where each comment on the page belongs: {id, range} or {id, node}
let noteOn = ""; // the comment he picked

// One comment and what was said under it, with a box to add to it. `open` is what a
// tap on the comment does: pick its passage, or change one that he has not shared.
let relight = () => {}; // the buttons under the message, when what he wrote changes
function card(d, n, open, removed) {
  const li = make("li");
  li.dataset.note = n.id;
  // His own that is not shared: the note itself, or what waits to go under a shared one.
  const mine = () => of(d).find((o) => (n.shared ? o.on === n.id : o.id === n.id));
  const change = (next) => {
    const rest = of(d).filter((o) => o !== mine());
    const list = mine() ? of(d).map((o) => (o === mine() ? next : o)) : [...of(d), next];
    pin(d.id, next && (!next.on || wrote(next).length || next.files?.length) ? list : rest);
    relight();
  };
  const holder = () => mine() || { id: crypto.randomUUID(), on: n.id, draft: d.id, rev: d.rev, comment: "" };
  const redraw = () => { draw(); render(true); level(); };
  const remove = (label, run) => { const b = make("button", { type: "button", className: "take", textContent: "×", ariaLabel: label }); b.onclick = run; return b; };
  // Every comment and reply says who wrote it: his own, or the thread's. `by` is empty for his.
  const who = (by, note, at) => [make("i", { className: by ? "face" : "face me", textContent: [...(by || "You")][0].toUpperCase(), ariaHidden: "true" }), make("strong", { textContent: by || "You" }), note ? make("small", { textContent: note }) : "", at ? make("time", { textContent: clock(at) }) : ""];
  const said_ = (by, text, at, files_, x, note) => make("div", { className: "reply-said" }, make("p", { className: "who" }, ...who(by, note, at), x || ""), make("span", {}, ...inline(text, true)), handed(files_));
  const draw = () => {
    const note = n.shared ? n : mine() || n, waiting = n.shared ? mine() : null;
    const gone = (note.quote || note.image) && earlier(d, note);
    const passage = note.quote ? `“${note.quote}”` : note.image ? note.name || "A picture" : "";
    const body = make("button", { type: "button", className: "body" }, passage ? make("em", {}, gone ? make("b", { textContent: "From an earlier version: " }) : "", passage) : "", make("span", { className: "who" }, ...who("", n.shared ? "" : "not shared yet", n.shared ? n.at : "")), note.comment ? make("span", { className: "text-said", textContent: note.comment }) : "");
    body.onclick = () => open(note);
    const links = inline(note.comment || "").filter((p) => typeof p !== "string");
    const under = [
      ...(n.shared ? (n.replies || []).map((r) => said_(r.by, r.text, r.at, r.files)) : (note.more || []).map((text, i) => said_("", text, "", null, remove("Remove this reply", () => { change({ ...mine(), more: mine().more.filter((_, j) => j !== i) }); redraw(); })))),
      ...(waiting ? [waiting.comment, ...(waiting.more || [])].map((text, i) => (text ? said_("", text, "", i ? null : waiting.files, remove("Remove this reply", () => {
        const left = [waiting.comment, ...(waiting.more || [])].filter((_, j) => j !== i);
        change({ ...waiting, comment: left[0] || "", more: left.slice(1) });
        redraw();
      }), "not shared yet") : "")) : []),
    ];
    let reply = "";
    if (notable(d)) {
      const area = make("textarea", { rows: 1, value: mine()?.reply || "", placeholder: "Reply", ariaLabel: "Reply to this comment" });
      const add = make("button", { type: "button", className: "text", textContent: "Add reply", hidden: !area.value.trim() });
      area.oninput = () => { change({ ...holder(), reply: area.value }); add.hidden = !area.value.trim(); level(); };
      area.onblur = () => setTimeout(() => { if (!typing() && !busy) render(false); }, 1000);
      add.onpointerdown = (e) => e.preventDefault(); // the phone's keyboard stays open
      add.onclick = () => {
        const now = mine(), text = area.value.trim();
        if (!text) return;
        change(now.on && !now.comment ? { ...now, comment: text, reply: "" } : { ...now, more: [...(now.more || []), text], reply: "" });
        redraw();
        document.querySelector(`dialog[open] [data-note="${CSS.escape(n.id)}"] textarea, #main [data-note="${CSS.escape(n.id)}"] textarea`)?.focus({ preventScroll: true });
      };
      area.onkeydown = (e) => { if (enters(e) || e.key === "Enter" && held(e) && !e.repeat) { e.preventDefault(); e.stopPropagation(); add.click(); } };
      reply = make("div", { className: "reply" }, area, add);
    }
    let tool;
    if (n.shared) {
      tool = action(n.resolved ? "Reopen" : "Resolve", (b) => during(b, n.resolved ? "Reopening…" : "Resolving…", async () => {
        await call("/api/resolve", { id: d.id, comment: n.id, resolved: !n.resolved });
        await refresh(true);
        n.resolved = n.resolved ? undefined : new Date().toISOString();
        if (li.closest("dialog")) { if (n.resolved && !showing.has(d.id)) { li.remove(); removed?.(li); } else draw(); }
      }), "text resolve");
    } else {
      tool = make("button", { type: "button", className: "drop", textContent: "×", ariaLabel: "Remove this comment" });
      tool.onclick = () => { pin(d.id, of(d).filter((o) => o.id !== n.id)); render(true); removed?.(li); };
    }
    li.classList.toggle("closed", !!n.resolved);
    // Beside the message, a card that is not picked folds: long texts are cut and the middle replies counted.
    const replies = under.filter(Boolean), folded = replies.length - 2;
    if (folded > 0) {
      for (const r of replies.slice(0, -1).slice(1)) r.classList.add("mid");
      replies.splice(1, 0, make("button", { type: "button", className: "text fold", textContent: `${folded} more ${folded === 1 ? "reply" : "replies"}` }));
    }
    const more = make("button", { type: "button", className: "text more", textContent: "Show more" });
    li.replaceChildren(body, tool, links.length ? make("p", { className: "pinned-links" }, ...links) : "", handed(note.files), replies.length ? make("div", { className: "under" }, ...replies) : "", more, reply);
  };
  draw();
  return li;
}

// The row above the box on a narrow screen. It opens the list.
function pinned(d) {
  if (!of(d).length || roomy.matches) return "";
  const gone = of(d).filter((n) => (n.quote || n.image) && earlier(d, n)).length;
  return action(count(of(d).length) + (gone ? ` · ${gone} on the earlier version` : ""), () => listing(d), "quiet pinned");
}

// In the order their passages stand on the page; one with no passage comes first.
function inOrder(d, ids) {
  const at = (n) => marks.find((m) => m.id === n.id), some = all(d).filter((n) => !ids || ids.includes(n.id));
  const start = (m) => m?.range || (m && (() => { const r = document.createRange(); r.selectNode(m.node); return r; })());
  return some.sort((a, b) => { const x = start(at(a)), y = start(at(b)); return x && y ? x.compareBoundaryPoints(Range.START_TO_START, y) : !!x - !!y; });
}

// The comments over the page: all of them, or the ones on what he tapped.
function listing(d, ids) {
  const close = make("button", { type: "button", className: "quiet", textContent: "Close", autofocus: true }), title = make("h2");
  const list = make("ul", { className: "pins" });
  const box = make("dialog", { className: "note every" }, title, list, make("div", { className: "does" }, ids && all(d).length > ids.length ? action(`All ${count(all(d).length)}`, () => { box.close(); listing(d); }, "text") : "", close));
  const open = (n) => { if (n.shared) return; box.close(); comment(d, n); };
  const name = () => { title.textContent = count(list.children.length); };
  list.append(...inOrder(d, ids).map((n) => card(d, n, open, (li) => { li.remove(); name(); if (!list.children.length) box.close(); })));
  for (const body of list.querySelectorAll("li:has(.drop) .body")) body.title = "Change this comment";
  name();
  dialog(box, close);
}

// The margin beside the message.
function margin(d) {
  const log = $("log"), message = $("message");
  if (!roomy.matches || !message || !all(d).length) return;
  const list = make("ul", { className: "pins beside", ariaLabel: "Comments" });
  list.append(...inOrder(d).map((n) => {
    const li = card(d, n, () => { pick(n.id); reveal(n.id); });
    // A press anywhere on a folded card opens it.
    li.addEventListener("click", (e) => { if (noteOn !== n.id && !e.target.closest("a, textarea, input, label, .body, .resolve, .drop, .take, .edit, .add")) { pick(n.id); reveal(n.id); } });
    li.querySelector(".drop")?.before(action("Edit", () => comment(d, of(d).find((o) => o.id === n.id)), "text edit"));
    return li;
  }));
  const above = make("li", { className: "above", hidden: true }, make("button", { type: "button", className: "text" }));
  list.append(above);
  log.append(list);
  pick(all(d).some((n) => n.id === noteOn) ? noteOn : "");
  // A picture that arrives, or a narrower window, moves the passages.
  const moved = new ResizeObserver(() => (list.isConnected ? level() : moved.disconnect()));
  for (const part of [...message.children, ...list.children]) moved.observe(part);
  requestAnimationFrame(() => requestAnimationFrame(() => list.classList.add("glide"))); // cards glide only once placed
}

// Each card level with its passage, pushed down where two would overlap. The picked
// one stands level with its own, and those before it make room above. With more of
// them than fit there, the ones that leave the top are counted in a button that
// walks back through them, so any number of comments stays within reach.
const cardsBeside = (list) => [...list.querySelectorAll(":scope > li[data-note]")];
function level() {
  const list = document.querySelector(".pins.beside"), message = $("message");
  if (!list) return;
  const from = list.getBoundingClientRect().top, GAP = 8, ABOVE = 30;
  for (const li of cardsBeside(list)) li.classList.toggle("cut", [...li.querySelectorAll(".text-said, .reply-said > span")].some((t) => t.scrollHeight > t.clientHeight + 1) || !!li.querySelector(".mid"));
  const cards = cardsBeside(list).map((li) => {
    const m = marks.find((m) => m.id === li.dataset.note), r = m?.range ? m.range.getClientRects()[0] : m?.node.getBoundingClientRect();
    return { li, at: r ? Math.max(0, r.top - from) : 0, height: li.offsetHeight };
  });
  let end = 0;
  for (const c of cards) { c.top = Math.max(c.at, end); end = c.top + c.height + GAP; }
  const on = cards.findIndex((c) => c.li.dataset.note === noteOn);
  if (on >= 0) {
    cards[on].top = cards[on].at;
    for (let i = on + 1; i < cards.length; i++) cards[i].top = Math.max(cards[i].at, cards[i - 1].top + cards[i - 1].height + GAP);
    for (let i = on - 1; i >= 0; i--) cards[i].top = Math.min(cards[i].at, cards[i + 1].top - GAP - cards[i].height);
  }
  const over = cards.filter((c) => c.top < 0);
  const gone = over.length ? cards.filter((c, i) => c.top < ABOVE && i !== on) : [];
  for (const c of cards) { c.li.classList.toggle("gone", gone.includes(c)); c.li.style.translate = `0 ${c.top}px`; }
  const above = list.querySelector(":scope > .above");
  above.hidden = !gone.length;
  above.firstChild.textContent = `↑ ${count(gone.length)} above`;
  above.firstChild.onclick = () => { const id = gone.at(-1).li.dataset.note; pick(id); reveal(id); };
  // The page scrolls as far as the lowest card, whichever is picked.
  const low = Math.max(end, ...cards.map((c) => c.top + c.height + GAP));
  message.style.minHeight = low + 20 + "px"; // clear of the fade at the bottom
}

// A comment and its passage, marked together: the picked one, or the one pointed at.
function pair(ids) {
  const on = ids?.length ? ids : noteOn ? [noteOn] : [];
  for (const li of document.querySelectorAll(".pins.beside li[data-note]")) li.classList.toggle("lit", on.includes(li.dataset.note));
  for (const m of marks) m.node?.classList.toggle("lit", on.includes(m.id));
  if (!globalThis.Highlight) return;
  const lit = new Highlight(...marks.filter((m) => m.range && on.includes(m.id)).map((m) => m.range));
  lit.priority = 1;
  CSS.highlights.set("lit", lit);
}
function pick(id) {
  noteOn = id;
  for (const li of document.querySelectorAll(".pins.beside li[data-note]")) li.classList.toggle("on", li.dataset.note === id);
  pair();
  level();
}
function reveal(id) {
  const m = marks.find((m) => m.id === id);
  (m?.node || m?.range.startContainer.parentElement)?.scrollIntoView({ block: "nearest" }); // its card stands beside it
}
// The comments on what is under the pointer, the shortest passage first.
function under(e) {
  if (!e.target.closest?.("#message")) return [];
  const over = (r) => e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom;
  return marks.filter((m) => (m.node ? m.node.contains(e.target) : [...m.range.getClientRects()].some(over)))
    .sort((a, b) => (a.range?.toString().length || 0) - (b.range?.toString().length || 0)).map((m) => m.id);
}
const pointed = (e) => { const li = e.target.closest?.(".pins.beside li[data-note]"); return li ? [li.dataset.note] : under(e); };
let lit = "";
const follow_pointer = (ids) => { if (String(ids) !== lit) { lit = String(ids); pair(ids); } };
$("main").addEventListener("mousemove", (e) => { if (marks.length) follow_pointer(pointed(e)); });
$("main").addEventListener("mouseleave", () => follow_pointer([]));
$("main").addEventListener("focusin", (e) => follow_pointer(pointed(e)));
$("main").addEventListener("focusout", () => follow_pointer([]));
// A tap on a marked passage shows its comment.
$("main").addEventListener("click", (e) => {
  const d = find(chosen);
  if (!d || !marks.length || e.target.closest("a, button, input, label, video, dialog, .pins") || !getSelection().isCollapsed) return;
  const ids = under(e);
  if (!roomy.matches) { if (ids.length) listing(d, ids); return; }
  // Pressed again on the same words, the next comment there.
  const next = ids.length ? ids[(ids.indexOf(noteOn) + 1) % ids.length] : "";
  if (next === noteOn) return;
  pick(next);
});
roomy.onchange = () => { if (!$("app").hidden) render(true); };

// The passage with a little of the text around it. A comment saved before the page
// kept that text shows the passage alone.
function cited(n) {
  if (!n.before && !n.after) return [`“${n.quote}”`];
  return [n.before ? "…" + n.before.trimStart() : "", make("mark", { textContent: n.quote }), n.after ? n.after.trimEnd() + "…" : ""];
}

// The text as it is shown, and where each of its characters stands. A new block begins a line.
const BLOCK = "p, li, h1, h2, legend, label, small, blockquote";
function reading(base) {
  const at = [], walk = document.createTreeWalker(base, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT, (n) => (n.nodeType === 1 && n.matches(".picture") ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT));
  let text = "";
  while (walk.nextNode()) {
    const n = walk.currentNode;
    if (n.nodeType === 1) { if (text && n.matches(BLOCK)) { text += "\n"; at.push(null); } continue; }
    for (let i = 0; i < n.data.length; i++) at.push([n, i]);
    text += n.data;
  }
  return { text, at };
}
// Whole words, also in languages that put no spaces between them.
function words(text) {
  if (globalThis.Intl?.Segmenter) return [...new Intl.Segmenter(undefined, { granularity: "word" }).segment(text)].map((s) => [s.index, s.index + s.segment.length]);
  return [...text.matchAll(/[\p{L}\p{M}\p{N}_’']+|[^]/gu)].map((m) => [m.index, m.index + m[0].length]);
}
const AROUND = 32; // characters, as T3 Code gives
function passage(range) {
  const bubble = $("message").querySelector(".bubble"), own = bubble?.contains(range.commonAncestorContainer);
  const { text, at } = reading(own ? bubble : $("message"));
  const inside = (p) => p && range.comparePoint(p[0], p[1]) === 0 && range.comparePoint(p[0], p[1] + 1) === 0;
  let start = at.findIndex((p, i) => inside(p) && text[i].trim()), end = at.findLastIndex((p, i) => inside(p) && text[i].trim()) + 1;
  if (start < 0) return null;
  const all = words(text), whole = (i) => all.find(([a, b]) => a <= i && i < b);
  start = whole(start)[0]; end = whole(end - 1)[1];
  const from = start > AROUND ? whole(start - AROUND)[0] : 0, to = end + AROUND < text.length ? whole(end + AROUND - 1)[1] : text.length;
  const chars = (n) => [...text.slice(0, n)].length;
  // Beside the message stands what others wrote; a position there would say nothing.
  return { quote: text.slice(start, end), before: text.slice(from, start), after: text.slice(end, to), ...(own || !bubble ? { start: chars(start), end: chars(end) } : {}) };
}

// A button follows the selection, as in T3 Code.
const cite = make("button", { type: "button", id: "cite", className: "primary", hidden: true }, "Comment");
document.body.append(cite);
function selected() {
  const s = getSelection(), d = find(chosen);
  if (!s.rangeCount || s.isCollapsed || !notable(d) || document.querySelector("dialog[open]")) return null;
  const range = s.getRangeAt(0), inside = $("message");
  const quote = s.toString().trim();
  return quote && inside?.contains(range.commonAncestorContainer) ? { d, quote, range } : null;
}
const coarse = matchMedia("(pointer: coarse)");
function follows() {
  const now = selected();
  cite.hidden = !now;
  if (!now) return;
  // A touch screen puts its own menu beside the selection: there the button is a bar at the foot.
  if (cite.classList.toggle("bar", coarse.matches)) { cite.style.left = cite.style.top = ""; return; }
  const r = now.range.getBoundingClientRect(), high = cite.offsetHeight;
  cite.style.left = Math.min(innerWidth - cite.offsetWidth - 8, Math.max(8, r.left + r.width / 2 - cite.offsetWidth / 2)) + "px";
  cite.style.top = Math.max(8, Math.min(innerHeight - high - 8, r.bottom + 10)) + "px";
}
document.addEventListener("selectionchange", follows);
document.addEventListener("scroll", follows, true);
cite.onpointerdown = (e) => e.preventDefault(); // the selection stays
cite.onclick = () => { const now = selected(); if (now) { const about = passage(now.range) || { quote: now.quote }; cite.hidden = true; getSelection().removeAllRanges(); comment(now.d, about); } };

// What has a comment stays marked in the text.
function highlight(d) {
  const message = $("message");
  marks = [];
  lit = "";
  globalThis.CSS?.highlights?.delete("noted");
  globalThis.CSS?.highlights?.delete("lit");
  if (!message || !all(d).length) return;
  for (const n of all(d)) if (n.image) { const node = message.querySelector(`[data-image="${CSS.escape(n.image)}"]`); if (node) marks.push({ id: n.id, node }); }
  const { text, at } = reading(message), tight = (t = "") => t.replace(/\s+/g, "");
  const seen = at.filter((p, i) => text[i].trim()), flat = tight(text);
  for (const n of all(d).filter((n) => n.quote)) { // the text around it tells two equal passages apart
    const q = tight(n.quote), before = tight(n.before), found = flat.indexOf(before + q + tight(n.after));
    const i = found < 0 ? flat.indexOf(q) : found + before.length;
    if (i < 0 || !q.length) continue;
    const range = document.createRange();
    range.setStart(...seen[i]);
    range.setEnd(seen[i + q.length - 1][0], seen[i + q.length - 1][1] + 1);
    marks.push({ id: n.id, range });
  }
  if (globalThis.Highlight) CSS.highlights.set("noted", new Highlight(...marks.filter((m) => m.range).map((m) => m.range)));
}

function frame(a, picture) {
  const node = make("i"), w = picture.naturalWidth || 1, h = picture.naturalHeight || 1;
  Object.assign(node.style, { left: a.X / w * 100 + "%", top: a.Y / h * 100 + "%", width: a.W / w * 100 + "%", height: a.H / h * 100 + "%" });
  return node;
}
// Dragging over the picture gives the area in the picture's own pixels.
function areas(sheet, picture, done) {
  let from = null, node = null;
  const point = (e) => {
    const r = picture.getBoundingClientRect(), part = (v, size) => Math.min(1, Math.max(0, v / size));
    return [Math.round(part(e.clientX - r.left, r.width) * picture.naturalWidth), Math.round(part(e.clientY - r.top, r.height) * picture.naturalHeight)];
  };
  const span = (e) => { const [x, y] = point(e); return { X: Math.min(x, from[0]), Y: Math.min(y, from[1]), W: Math.abs(x - from[0]), H: Math.abs(y - from[1]) }; };
  sheet.onpointerdown = (e) => {
    if (!sheet.closest(".mark") || !e.isPrimary) return;
    e.preventDefault();
    sheet.setPointerCapture(e.pointerId);
    from = point(e);
  };
  sheet.onpointermove = (e) => { if (!from) return; node?.remove(); node = frame(span(e), picture); sheet.append(node); };
  sheet.onpointercancel = () => { from = null; node?.remove(); };
  sheet.onpointerup = (e) => {
    if (!from) return;
    const area = span(e);
    from = null;
    node?.remove();
    if (area.W > picture.naturalWidth / 100 && area.H > picture.naturalHeight / 100) done(area);
  };
}

function threadLink(t) {
  const href = web(t.url || "");
  if (!/^https:\/\//.test(href)) return make("span", { textContent: title(t) });
  return make("a", { textContent: title(t), href, target: "_blank", rel: "noreferrer" });
}

// Whether he has written there before, said under where it goes. A look-alike of
// somebody he does write to is shown beside them, and takes a second tap.
const CHECKING = 90e3, sure = new Map(); // look-alikes he tapped once for, and when
const lookalike = (d) => (d.recipient?.near?.length ? d.id + JSON.stringify(d.recipient.near) : "");
function unsure(d, button) {
  const key = lookalike(d), at = sure.get(key);
  if (!key || (at && Date.now() - at > 600)) return false; // a double tap is one tap
  if (!at) sure.set(key, Date.now());
  if (button.classList.contains("primary") && button.textContent) button.textContent = "Send anyway";
  say("This is not the one you usually write to. Tap again to send.");
  return true;
}
// The letters of one that the other does not have, marked.
function differing(one, other) {
  const a = [...one], b = [...other], most = Array.from({ length: a.length + 1 }, () => new Array(b.length + 1).fill(0));
  for (let i = a.length - 1; i >= 0; i--) for (let j = b.length - 1; j >= 0; j--) most[i][j] = a[i].toLowerCase() === b[j].toLowerCase() ? most[i + 1][j + 1] + 1 : Math.max(most[i + 1][j], most[i][j + 1]);
  const out = [];
  let run = "", odd = false;
  const end = () => { if (run) out.push(odd ? make("mark", { textContent: run }) : run); run = ""; };
  for (let i = 0, j = 0; i < a.length; ) {
    const same = j < b.length && a[i].toLowerCase() === b[j].toLowerCase() && most[i][j] === most[i + 1][j + 1] + 1;
    if (!same && j < b.length && most[i][j + 1] >= most[i + 1][j]) { j++; continue; }
    if (odd === same) { end(); odd = !same; }
    run += a[i++];
    if (same) j++;
  }
  end();
  return out;
}
function firstTime(d) {
  const r = d.recipient;
  if (!r) return "";
  if (r.state === "unchecked") {
    const left = r.since ? new Date(r.since).getTime() + CHECKING - Date.now() : 0, couldnt = "Couldn’t check this address";
    const line = make("p", { className: "first", textContent: left > 0 ? "Checking this address…" : couldnt });
    if (left > 0) setTimeout(() => (line.textContent = couldnt), left);
    return line;
  }
  const whole = r.group && r.new.length === 1 && r.new[0] === d.to.name;
  const many = !whole && (d.to.people?.length || 0) > 1;
  return make("div", { className: "first" }, make("p", { textContent: whole ? "First message to this group" : many ? `First message to ${r.new.join(", ")}` : "First message to this address" }),
    ...(r.near || []).map((n) => make("dl", {}, make("dt", { textContent: "This one" }), make("dd", {}, ...differing(n.to, n.usual)),
      make("dt", { textContent: "You usually write to" }), make("dd", {}, ...differing(n.usual, n.to)))));
}

// Who will read it. Every name is one tap away.
function recipients(d) {
  if (d.vault) return make("p", { textContent: `Vault request${d.why ? " by " + d.why : ""}, ${d.vault.machine}` });
  if (d.question) return make("p", {}, d.question.link ? "To read, from " : "Asked by ", threadLink(d.threads[0]));
  if (d.outside) return elsewhere(d);
  const t = { ...d.to, people: d.to.people || [] }, where = `${d.app} ${t.members <= 2 ? "private group" : "group"}`; // of a small one, everybody is named
  if (t.new) return make("p", { textContent: `New private group of ${t.people.length}, made when you approve: ${t.people.join(", ")}. ${d.sender} is in it too.` });
  if (t.direct) return make("p", { textContent: `Your own chat with ${d.sender}` });
  if (t.members <= 8) return make("p", { textContent: `${where} with ${t.people.join(", ")}` });
  return make("details", {}, make("summary", { textContent: `${where}, ${t.members} people` }), t.people.join(", "));
}

// Where in the chat it lands: a new post, or which thread. What Lark did not say is
// said to be missing, never guessed.
function landing(d) {
  if (d.question || d.vault || d.outside) return [];
  const line = (...parts) => make("p", { className: "lands" }, ...parts), out = [];
  const words = (m) => { const all = [...(m.text || "a picture").replace(/\s+/g, " ").trim()]; return `“${all.slice(0, 52).join("")}${all.length > 52 ? "…" : ""}”`; };
  const opens = (m) => (m.link ? make("a", { href: m.link, target: "_blank", rel: "noreferrer", title: `Open it in ${d.app}` }, words(m), outside()) : words(m));
  if (d.lost) out.push(make("p", { className: "lands wait", textContent: `Lark can’t confirm this chat just now. Its name and people are from ${clock(d.known)}.` }));
  if (d.also_to_group) out.push(line(make("strong", { textContent: "In the thread AND to the whole group" }), ": the reply goes in the thread, then a copy is forwarded to everyone in the group."));
  if (!d.parent && !d.reply) return out; // a new post: there is nothing it answers
  const root = d.said?.find((m) => m.began), shown = d.said?.find((m) => m.id === d.parent), answered = shown || d.reply;
  if (shown) return [...out, line("Reply to ", make("strong", { textContent: shown.from }), " in ", root && root.id !== d.parent ? `${root.from}’s thread` : "a thread")];
  const answers = answered ? ["answers ", make("strong", { textContent: answered.from }), ": ", opens(answered)] : ["Lark doesn’t show the message it answers"];
  if (root && root.id === d.parent) return [...out, line(make("strong", { textContent: "Thread" }), " under ", make("strong", { textContent: root.from }), "’s message: ", opens(root))];
  if (root) return [...out, line(make("strong", { textContent: "Thread" }), " started by ", make("strong", { textContent: root.from }), ": ", opens(root)), line("Here it ", ...answers)];
  const missing = !d.decided && d.looked ? "Lark can’t show how the thread began." : "";
  return [...out, line(make("strong", { textContent: "In a thread" }), ", ", ...answers), ...(missing ? [make("p", { className: "lands wait", textContent: missing })] : [])];
}

// ---- who it tags ----

const retag = (d, button, change) => during(button, "…", async () => {
  try { await call("/api/tags", { id: d.id, rev: d.rev, ...change }); } finally { await refresh(true); }
  say("Changed. Read the message again before you send it.", true);
});
// Offered among the links while nobody is tagged.
function tagger(d) {
  if (d.question || d.vault || d.outside || d.group !== "needs" || d.tags?.length || !d.people?.length) return null;
  return pickTags(d, "Tag people");
}
function pickTags(d, label) {
  const more = make("button", { type: "button", className: "text", textContent: label });
  more.onclick = () => choosePeople(d, more);
  more.disabled = !d.people?.length;
  more.title = more.disabled ? "Lark can’t say just now who is in this chat" : "";
  return more;
}
function tagged(d) {
  const mine = d.group === "needs", all = d.tags || [];
  if (d.question || d.vault || d.outside || !all.length) return "";
  const chips = all.map((t) => {
    const chip = make("span", { className: "tag" + (t.away ? " away" : t.you ? " you" : "") }, make("span", { textContent: "@" + t.name }), t.you ? " (you)" : t.more ? make("small", { textContent: " " + t.more }) : "");
    if (mine) {
      const drop = make("button", { type: "button", textContent: "×", ariaLabel: `Remove the tag of ${t.name}`, title: "Remove this tag" });
      drop.onclick = () => retag(d, drop, { remove: [t.id] });
      chip.append(drop);
    }
    return chip;
  });
  const more = mine && pickTags(d, "Change");
  const away = all.filter((t) => t.away && t.name !== t.id).map((t) => t.name);
  if (away.length) chips.push(make("p", { className: "wait", textContent: `${away.join(", ")} ${away.length > 1 ? "aren’t" : "isn’t"} in this chat, so Lark may not tell them.` }));
  return make("div", { className: "tags", role: "group", ariaLabel: "Tags" }, ...chips, more || "");
}

// Everybody in the chat. Several at once, or with `name` the one person a plain @Name means.
function choosePeople(d, button, name) {
  const had = new Set((d.tags || []).map((t) => t.id)), now = new Set(had);
  const find = make("input", { type: "search", placeholder: "Find somebody", ariaLabel: "Find somebody in this chat" });
  const save = make("button", { type: "button", className: "primary" }), close = make("button", { type: "button", className: "quiet", textContent: "Cancel" });
  const list = make("div", { className: "people" });
  const changed = () => ({ add: [...now].filter((id) => !had.has(id)), remove: [...had].filter((id) => !now.has(id)) });
  const light = () => { const { add, remove } = changed(); save.disabled = !add.length && !remove.length; save.textContent = [add.length && `Tag ${add.length} more`, remove.length && `${add.length ? "remove" : "Remove"} ${remove.length}`].filter(Boolean).join(", ") || "Nothing changed"; };
  const rows = d.people.map((t) => {
    const label = [make("span", {}, t.name, t.you ? " (you)" : "", t.more ? make("small", { textContent: t.more }) : "")];
    if (name) { const b = make("button", { type: "button" }, ...label); b.onclick = () => { box.close(); retag(d, button, { name: { [name]: t.id } }); }; return [t, b]; }
    const tick = make("input", { type: "checkbox", checked: had.has(t.id) });
    tick.onchange = () => { if (tick.checked) now.add(t.id); else now.delete(t.id); light(); };
    return [t, make("label", {}, tick, ...label)];
  });
  const none = make("p", { className: "none", textContent: "Nobody in this chat has that name.", hidden: true });
  const flat = (s) => s.normalize("NFD").replace(/\p{M}/gu, "").replace(/đ/gi, "d").toLowerCase();
  find.oninput = () => { for (const [t, row] of rows) row.hidden = !flat(t.name + " " + (t.more || "")).includes(flat(find.value.trim())); none.hidden = rows.some(([, row]) => !row.hidden); };
  find.onkeydown = (e) => { const first = rows.find(([, row]) => !row.hidden); if (e.key === "Enter" && !held(e) && !e.isComposing && first && find.value.trim()) { e.preventDefault(); first[1].click(); find.select(); } };
  list.append(...rows.map(([, row]) => row), none);
  save.onclick = () => { box.close(); retag(d, button, changed()); };
  const box = make("dialog", { className: "pick" }, make("h2", { textContent: name ? `Who is “@${name}”?` : `Tag people in ${d.to.name}` }), find, list, make("div", { className: "does" }, close, name ? "" : save));
  box.onkeydown = (e) => { if (!name && e.key === "Enter" && held(e) && !e.repeat && !save.disabled) { e.preventDefault(); save.click(); } };
  light();
  dialog(box, close);
  if (!finger.matches) find.focus();
}

// A name that reaches nobody, or could be several people: he says who is meant first.
function settle(d) {
  if (d.group !== "needs" || !d.loose?.length) return "";
  const more = d.loose.length > 1 ? make("p", { className: "left", textContent: `1 of ${d.loose.length} names to settle` }) : "";
  return make("div", { className: "settle", role: "group", ariaLabel: "Names to settle before sending" }, more, ...d.loose.slice(0, 1).map((l) => {
    const go = (label, change, more) => { const b = make("button", { type: "button" }, label, more ? make("small", { textContent: more }) : ""); b.onclick = () => retag(d, b, change); return b; };
    if (l.id) return make("section", {}, make("p", {}, make("strong", { textContent: "Lark can’t say who one of the tags is." }), " It may be a bot. The message shows it as its id."), make("div", {}, go("Remove this tag", { remove: [l.id] }), go("Keep this tag", { name: { [l.id]: "" } })));
    const fits = l.fits || [], other = make("button", { type: "button" }, fits.length ? "Somebody else" : "Choose who it is");
    other.onclick = () => choosePeople(d, other, l.name);
    const why = fits.length > 1 ? ` could be ${fits.length} people here.` : fits.length ? " is only text, so it tells nobody." : d.people?.length ? " matches nobody in this chat." : " is only text, so it tells nobody.";
    return make("section", {}, make("p", {}, make("strong", { textContent: `“@${l.name}”` }), why), make("div", {}, ...fits.slice(0, 4).map((t) => go(`Tag ${t.name}`, { name: { [l.name]: t.id } }, t.more)), d.people?.length ? other : "", go("Keep as text", { name: { [l.name]: "" } })));
  }));
}

// In another app he writes as himself, so the account is named as well as everybody who gets it.
function elsewhere(d) {
  const o = d.outside, from = `${d.app}, ${d.kind.toLowerCase()}, from your account ${o.account}`;
  if (o.subject) {
    const list = (name, all) => (all?.length ? make("p", {}, make("strong", { textContent: name + " " }), all.join(", ")) : "");
    return make("div", { className: "mail" }, make("p", { textContent: `${d.app}, from ${o.account}` }), list("To", o.to), list("Cc", o.cc), list("Bcc", o.bcc));
  }
  if (o.to.length === 1) return make("p", { textContent: `${from}. ${o.to[0] === "Only you" ? "Only you read it." : "To " + o.to[0]}` });
  if (o.to.length <= 8) return make("p", { textContent: `${from}, to ${o.to.join(", ")}` });
  return make("details", {}, make("summary", { textContent: `${from}, to ${o.to.length} people` }), o.to.join(", "));
}

// ---- what changed, by whole sentence ----

const sentences = (text) => plain(text).split(/(\n+|(?<=[.!?:])\s+)/).filter((s) => s);
const same = (s) => s.trim().toLowerCase();
function changes(d) {
  const before = sentences(d.before), after = sentences(d.text);
  const had = new Set(before.map(same)), has = new Set(after.map(same));
  const gone = before.filter((s) => same(s) && !has.has(same(s))).length, added = after.filter((s) => same(s) && !had.has(same(s))).length;
  const all = Math.max(before.filter(same).length, after.filter(same).length);
  const n = (count, word) => `${count} ${count === 1 ? "sentence" : "sentences"} ${word}`;
  let line = "Same words as before";
  if (gone + added) {
    const both = Math.min(gone, added);
    line = Math.max(gone, added) > all / 2 ? "Rewritten" : [both && n(both, "changed"), added > both && n(added - both, "added"), gone > both && n(gone - both, "removed")].filter(Boolean).join(", ");
  }
  const side = (name, list, other) => make("section", {}, make("h3", { textContent: name }),
    make("p", {}, ...list.map((s) => (same(s) && !other.has(same(s)) ? make("mark", { textContent: s }) : s))));
  return { line, sides: () => make("div", { className: "sides" }, side("Before", before, has), side("Now", after, had)) };
}

// ---- actions ----

function action(label, run, className = "quiet") {
  const button = make("button", { type: "button", className }, label);
  button.onclick = () => run(button);
  return button;
}

const held = (e) => (MAC ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey) && !e.altKey;
const finger = matchMedia("(pointer: coarse)");
// The box is ready to type in, except where that would push a keyboard over the message.
// Not where the card can be dropped by a key: that key, as on the vault's page, does nothing while text is typed.
const ready = () => { if (!finger.matches && !document.querySelector(".dock .refuse")) $("box")?.focus({ preventScroll: true }); };
const TEXTUAL = 'textarea, select, [contenteditable], input:not([type="checkbox"], [type="radio"], [type="file"], [type="button"])';

// The keys for what the card in front of him can do, under its buttons, as the vault's page shows its own.
function hints() {
  const dock = $("main").querySelector(".dock");
  if (!dock) return;
  dock.querySelector(".keys-hint")?.remove();
  const mod = MAC ? "⌘" : "Ctrl", main = dock.querySelector(".primary:not(:disabled)"), drop = dock.querySelector(".refuse:not(:disabled)");
  const does = main && [...main.childNodes].filter((n) => n.nodeName !== "KBD").map((n) => n.textContent).join("").trim();
  const parts = [does && `${mod} + Enter: ${does}`, drop && (does ? `add Shift: ${drop.textContent}` : `${mod} + Shift + Enter: ${drop.textContent}`),
    $("main").querySelectorAll(".pager button:not(:disabled)").length ? `${mod} + Shift + . or , : next or previous` : ""].filter(Boolean);
  if (parts.length) dock.append(make("p", { className: "keys-hint", textContent: parts.join(" · ") }));
}

// One box, always open, and two buttons. Only the lit one can be pressed, and ⌘↵ presses it.
// `now` says which that is.
function box(d, { value, label, hint, first, second, now }) {
  const area = make("textarea", { id: "box", rows: 1, value, placeholder: hint });
  const fit = () => { area.style.height = "auto"; area.style.height = area.scrollHeight + area.offsetHeight - area.clientHeight + "px"; };
  const light = () => {
    const main = now();
    for (const b of [first, second]) {
      if (!b) continue;
      b.className = b === main ? "primary" : "quiet";
    }
    hints(); // which button the key presses may have changed
  };
  const worth = () => !!area.value.trim() || files.has(d.id);
  const keep = action("Save comment", () => {
    if (busy || !worth() || uploading.has(d.id)) return; // what is on its way is not saved again
    typed.delete(d.id);
    const mine = files.get(d.id);
    files.delete(d.id);
    pin(d.id, [...of(d), { id: crypto.randomUUID(), rev: d.rev, comment: area.value.trim(), files: mine }]);
    render(true);
    $("box")?.focus({ preventScroll: true });
  }, "text keep");
  if (!finger.matches) keep.append(cap("↵"));
  keep.onpointerdown = (e) => e.preventDefault(); // the phone's keyboard stays open
  area.value = value; // worth() reads it
  const with_ = attacher(d.id, () => files.get(d.id) || [], (list) => hold(d.id, list), () => { keep.hidden = !worth(); light(); });
  area.oninput = () => { write(d.id, area.value); keep.hidden = !worth(); fit(); light(); };
  area.onkeydown = (e) => { if (enters(e)) { e.preventDefault(); keep.click(); } };
  area.onblur = () => setTimeout(() => { if (!typing() && !busy) render(false); }, 1000); // what came in meanwhile
  requestAnimationFrame(fit);
  light();
  relight = () => { if (area.isConnected) light(); };
  const node = make("div", { className: "box" }, pinned(d), make("label", { htmlFor: "box", className: "aside" }, label), area, with_.chips, make("div", { className: "tools" }, with_.pick, keep), make("div", { className: "does" }, first, second || ""));
  with_.reach(area, node);
  return { area, light, node };
}
const typing = () => (document.activeElement?.id === "box" && typed.has(chosen)) || !!document.activeElement?.closest?.(".reply") || !!document.querySelector("dialog[open]") || !!selected();

function ownership(d) {
  const choose = (own) => { d.replies = own; call("/api/replies", { id: d.id, rev: d.rev, own }).catch((e) => say(e.message)); };
  if (d.threads.length === 1) {
    const tick = make("input", { type: "checkbox", checked: d.replies !== "" });
    tick.onchange = () => choose(tick.checked ? d.threads[0].id : "");
    return make("label", { className: "own", title: `As ${d.sender}, on this topic only, without asking you each time. Otherwise ${d.sender} answers.` }, tick, "Let this thread answer the replies");
  }
  const pick = make("select", { id: "own" }, make("option", { value: "", textContent: d.sender }),
    ...d.threads.map((t) => make("option", { value: t.id, textContent: title(t) })));
  pick.value = d.replies;
  pick.onchange = () => choose(pick.value);
  return make("label", { className: "own" }, "Replies are answered by", pick);
}

async function approve(d, button, at) {
  if (Date.now() < shielded) return; // meant for what stood here a moment ago
  if (unsure(d, button)) return;
  await during(button, "Waiting for passkey…", async () => {
    const asking = await call("/api/approve/begin", { id: d.id, rev: d.rev, hash: d.hash, own: d.replies || "", seen: d.said?.at(-1)?.id || "", ...(at ? { send_at: at } : {}) });
    const credential = await passkey(asking.options);
    if (said(d)) throw new Error("You wrote a comment meanwhile, so nothing was sent. Share or remove it first.");
    button.textContent = at ? "Scheduling…" : "Sending…";
    let sent;
    try { sent = await call("/api/approve/finish", { ticket: asking.ticket, credential }); } finally { stays(d); await refresh(true); }
    if (sent.warning) say(sent.warning); else if (!at && sent.state !== "sent") say(`Approved. ${d.app} has not confirmed it yet; it stays under Working.`, true); else if (at) say(`Goes to ${d.to.name} ${when(at).replace(/^(?=\d)/, "at ")}.`, true); // else the message itself says so
    if (!sent.warning) moveOn(d.id);
  });
}
// The passkey is asked for as soon as he picks a time, for this text at that time.
function later(d, button) {
  if (unsure(d, button)) return;
  const go = (at) => { box.close(); approve(d, button, at && new Date(at).toISOString()); };
  const at = (days, hour) => midnight(days) + hour * 3600e3, day = there(Date.now()).getUTCDay();
  const working = day === 5 ? 3 : day === 6 ? 2 : 1, hour = Math.ceil((Date.now() + 3600e3) / 60e3) * 60e3;
  const times = [["In 1 hour", hour], Date.now() < at(0, 17.75) && ["This evening", at(0, 18)], ["Tomorrow", at(1, 9)], working > 1 && ["Next working day", at(working, 9)]].filter(Boolean);
  if (coming(d) && !d.scheduled) {
    const same = times.findIndex(([, t]) => t === new Date(d.send_at).getTime());
    if (same >= 0) times.splice(same, 1);
    times.unshift(["As the thread proposes", d.send_at]);
  }
  const rows = times.map(([label, t]) => { const b = make("button", { type: "button" }, label, make("time", { textContent: label === "Tomorrow" ? when(t).replace("tomorrow ", "") : when(t) })); b.onclick = () => go(t); return b; });
  if (!d.scheduled && coming(d)) { const b = make("button", { type: "button" }, "Now"); b.onclick = () => go(); rows.unshift(b); }
  const local = (t) => there(t).toISOString().slice(0, 16);
  const own = make("input", { type: "datetime-local", value: local(coming(d) ? d.send_at : at(1, 9)), min: local(Date.now()), max: local(Date.now() + 30 * DAY), ariaLabel: "Another time, Singapore time" });
  const set = make("button", { type: "submit", className: "quiet", textContent: "Send then" }), close = make("button", { type: "button", className: "quiet", textContent: "Close" });
  const form = make("form", {}, own, set);
  form.onsubmit = (e) => { e.preventDefault(); if (own.value) go(own.value + "+08:00"); };
  const box = make("dialog", { className: "later" }, make("h2", { textContent: d.scheduled ? "Change time" : "Send later" }), ...rows, form,
    make("p", { textContent: "Singapore time. If anyone writes in the conversation before then, it stops and asks you again." }), close);
  dialog(box, close);
}

// ---- a question: everything it takes to decide, then the choices ----

// Addresses become links, and nothing else does: http, https and T3 threads, and every word stays text.
// With marks, what a thread wrote is read too: **bold**, *italic* and [words](address), one inside
// another. Without them, as for a message, no character is added or taken away.
const ADDRESS = /((?:https?|t3-thread):\/\/[^\s<>"“”「」（）。，、]+)/.source;
const MARKS = [/\[((?:[^[\]]|\[[^[\]]*\])+)\]\(((?:https?|t3-thread):\/\/(?:[^\s()]|\([^\s()]*\))+)\)/.source, ADDRESS, /\*\*(?!\s)(.+?)\*\*/.source,
  /(?<![\w*])\*(?![\s*])([^*\n]+?)(?<!\s)\*(?![\w*])/.source, /(?<!\w)_(?![\s_])([^\n]+?)(?<![\s_])_(?!\w)/.source].join("|");
// `code`: Lark shows the backticks as they are, so a message keeps them, set faint.
const CODE = /`([^`\n]+)`/.source;
// An address without the punctuation and brackets of the sentence around it.
function ending_of(url, before) {
  for (;;) {
    const last = url.at(-1), open = { ")": "(", "]": "[", "}": "{" }[last];
    if (".,;:!?'’".includes(last) || (open && url.split(open).length < url.split(last).length) || ((last === "*" || last === "_") && before === last)) url = url.slice(0, -1);
    else return url;
  }
}
// A name that reads as a web address: not every dotted word, so "README.md" is left alone.
const DOMAIN = /(?:https?:\/\/)?(?<![\p{L}\p{N}.-])((?:[\p{L}\p{N}-]+\.)+(?:com|org|net|io|co|sg|id|vn|cn|uk|au|my|ph|hk|tw|jp|de|dev|app|ai|me|xyz|info|biz|gov|edu|ly|gg|ru))(?![\p{L}\p{N}-])/giu;
const host = (address) => { try { return new URL(address).host.replace(/^www\./, ""); } catch { return ""; } };
function anchor(address, inside, words) {
  const href = web(address), real = host(href);
  if (!real) return null;
  const a = make("a", { href, target: "_blank", rel: "noreferrer", title: href }, ...inside);
  for (const inner of a.querySelectorAll("a")) inner.replaceWith(...inner.childNodes); // a link cannot hold another
  // Words that read as another address, or an address that begins with a name before an @, hide where it goes.
  const claimed = [...words.matchAll(DOMAIN)].map((m) => host("https://" + m[1]));
  const hides = words === address ? !!new URL(href).username : claimed.some((h) => h && h !== real);
  return hides ? make("span", {}, a, make("span", { className: "url", textContent: ` (goes to ${real})` })) : a;
}
function inline(text, marks) {
  const found = new RegExp((marks ? MARKS : ADDRESS) + "|" + CODE, "g"), out = [];
  let from = 0, m;
  const plainly = (to) => { if (to > from) out.push(text.slice(from, to)); from = to; };
  while ((m = found.exec(text))) {
    const [all, label, target] = marks ? m : [m[0]], url = marks ? m[3] : m[1], code = marks ? m[7] : m[2];
    let node = null, length = all.length;
    const tick = () => make("span", { className: "tick", textContent: "`" });
    if (code !== undefined) node = make("code", {}, ...(marks ? inline(code) : [tick(), ...inline(code), tick()]));
    else if (label !== undefined) node = anchor(target, inline(label, true), label);
    else if (url) {
      const trimmed = ending_of(url, text[m.index - 1]);
      node = anchor(trimmed, [trimmed], trimmed);
      length = trimmed.length;
    } else node = make(m[4] ? "strong" : "em", {}, ...inline(m[4] || m[5] || m[6], true));
    if (!node) continue;
    plainly(m.index);
    out.push(node);
    from = found.lastIndex = m.index + length;
  }
  plainly(text.length);
  return out;
}
// Text as its thread wrote it: paragraphs and "- " lists, with the marks above.
function rich(text) {
  const out = [];
  for (const line of text.split("\n")) {
    const item = line.match(/^\s*[-*] (.+)/);
    if (item) {
      if (out.at(-1)?.tagName !== "UL") out.push(make("ul"));
      out.at(-1).append(make("li", {}, ...inline(item[1], true)));
    } else if (line.trim()) out.push(make("p", {}, ...inline(line, true)));
  }
  return out;
}

// Text that is approved as it is. What a reader cannot see in it, or what would make it read in
// another order, is shown by its number.
const UNSEEN = /((?![\t\n])[\p{Cc}\p{Cf}\p{Co}\p{Cn}\p{Zl}\p{Zp}\p{DI}\u115f\u1160\u2800\u3164\uffa0]|[^\S \t\n]|[ \t](?=[ \t]*(?:\n|$)))/u;
const verbatim = (text) => text.split(UNSEEN).map((s, i) =>
  i % 2 ? make("mark", { textContent: "U+" + s.codePointAt(0).toString(16).toUpperCase().padStart(4, "0"), title: "A character you can’t see" }) : s);

const verdict = (a, read) => make("section", { className: "answer" }, make("h2", { textContent: a.choice ? `${read ? "" : "Answered: "}${a.label}` : "Your answer" }), a.words ? make("blockquote", {}, ...inline(a.words)) : "", handed(sentWith(a)),
  make("p", { className: "soft" }, ...(a.how === "page" ? [`On this page, ${clock(a.at)}.`] : ["You said this in ", /^https:/.test(a.said.url || "") ? make("a", { href: a.said.url, target: "_blank", rel: "noreferrer", textContent: "a thread" }) : "a thread", `, ${clock(a.at)}. Recorded by ${title(a.said.recorded_by)}.`])));
// A choice he marked is for the version he read.
const asRead = (d) => `${d.id} ${d.rev}`;
const picked = (d) => picks.get(asRead(d)) ?? d.question.recommend;
function decision(d) {
  const q = d.question, node = make("article", { id: "message", className: "question " + d.group + faded(d) });
  const part = (name, text) => make("section", {}, make("h2", { textContent: name }), ...rich(text));
  if (fresh(d)) node.append(make("p", { className: "wait" }, ...inline(`New version. ${d.changed || ""}`, true)));
  if (d.group === "needs" && d.due) node.append(make("p", { className: "wait", textContent: `${q.link ? "To read" : "Needs an answer"} by ${clock(d.due)}.` }));
  if (d.answer && stay?.id !== d.id) node.append(verdict(d.answer, !!q.link)); // else it stands below, where he answered
  if (q.link) {
    const at = new URL(q.link), opens = make("a", { className: "opens", href: q.link, target: "_blank", rel: "noreferrer", title: q.link }, make("strong", { textContent: "Open it" }), make("small", { textContent: at.host.replace(/^www\./, "") + at.pathname.replace(/\/$/, "") }));
    node.append(...rich(q.context), opens, q.about ? make("p", { className: "soft" }, ...inline(`It is about ${q.about}.`, true)) : "");
    return ending(d, node);
  }
  if (q.action) node.append(part("What I propose, exactly:", q.action));
  if (q.exact) node.append(make("pre", { className: "exact", tabIndex: 0 }, ...verbatim(q.exact)));
  node.append(...rich(q.context), ...[["Risks, and how they are handled", q.risks], ["What else it changes", q.effects], ["Trade-offs", q.trade_offs]].filter(([, text]) => text).map(([name, text]) => part(name, text)), q.about ? make("p", { className: "soft" }, ...inline(`The answer applies to ${q.about}.`, true)) : "");

  const box = make("fieldset", { className: "choices", disabled: d.group !== "needs" }, make("legend", { className: "aside", textContent: "Your choices" }));
  [...q.choices, { label: "Something else" }].forEach((c, i, all) => {
    const n = i === all.length - 1 ? 0 : i + 1, tick = make("input", { type: "radio", name: "choice", value: n, checked: (d.answer ? d.answer.choice || 0 : picked(d)) === n });
    tick.onchange = () => { picks.set(asRead(d), n); swap(d); if (!n) $("box")?.focus(); };
    box.append(make("label", {}, tick, make("span", {}, make("strong", {}, ...inline(c.label, true)), n === q.recommend && q.because ? make("em", { textContent: "Recommended" }) : "", c.detail ? make("small", {}, ...inline(c.detail, true)) : "", n === q.recommend && q.because ? make("small", { className: "because" }, ...rich(q.because)) : "")));
  });
  node.append(box);
  return ending(d, node);
}
function ending(d, node) {
  if (d.group === "changing") {
    const last = d.feedback.at(-1);
    node.append(make("p", { className: "soft" }, ...(wished(d) ? ["You asked: “", ...inline(wished(d)), "”"] : ["You sent files."]), last?.taken ? "" : " That has not reached the thread yet."), handed(sentWith(last)));
  } else if (d.note && !d.answer) node.append(make("p", { className: "soft" }, `${ended[d.state]}: `, ...inline(d.note)));
  return node;
}
// The button always says which answer it gives.
let swap = () => {};
function answering(d) {
  const words = () => typed.get(d.id) || "";
  const answer = action("", (b) => {
    if (!picked(d) && !said(d)) return $("box").focus();
    return during(b, d.question.link ? "Saving…" : d.question.exact && picked(d) ? "Waiting for passkey…" : "Answering…", async () => {
      await arrived(d.id);
      const all = carry(d);
      const given = { id: d.id, rev: d.rev, choice: picked(d), words: all.text, notes: outgoing(d), files: all.files };
      if (d.question.exact && given.choice) { // what runs on it takes the passkey, over that very text
        const asking = await call("/api/answer/begin", given);
        const credential = await passkey(asking.options);
        await call("/api/answer/finish", { ticket: asking.ticket, credential });
      } else await call("/api/answer", given);
      sent(d.id, all);
      stays(d);
      await refresh(true);
      moveOn(d.id);
    });
  });
  const ask = action(d.question.link ? "Share feedback" : "Ask the thread", (b) => during(b, d.question.link ? "Sharing…" : "Asking…", () => back(d)));
  const yes = make("span");
  answer.replaceChildren(yes);
  const b = box(d, { value: words(), label: "Note", hint: "", first: ask, second: answer, now: () => {
    const n = picked(d);
    yes.textContent = d.question.link ? d.question.choices[0].label : n ? d.question.choices[n - 1].label : "Send my answer";
    ask.disabled = ask.hidden = !said(d);
    // What reads as a question is not sent off as part of an answer by the key.
    return said(d) && /[?？]/.test([words(), ...of(d).map((o) => o.comment)].join(" ")) ? ask : answer;
  } });
  swap = (q) => { b.area.placeholder = q.question.link ? "What should change, or what you think" : picked(q) ? "Add a note or a question" : "Write your answer"; b.light(); };
  swap(d);
  b.node.classList.add("answers");
  return b.node;
}

// ---- a vault request: decided on the vault's own page, shown here in a frame ----

// The desk holds no vault authority: the buttons are the vault's, served by the
// vault. Its messages say only how far it got, and are never taken as consent.
const LOADS = 8000, SHOWN = 1200; // how long it may take to load, and how long its answer stays up
const gone = new Set(); // answered in the frame, before the vault's next report says so
const framable = (d) => Boolean(d.vault && d.group === "needs" && /^https:/.test(d.vault.link || ""));
const embedded = (link) => link.replace(/\/?#/, "/embed#");
const opener = (d) => make("a", { className: "primary wide", href: d.vault.link, target: "_blank", rel: "noreferrer" }, "Open in agent-vault");

function frame(d) {
  const page = make("iframe", { src: embedded(d.vault.link), title: "agent-vault approval", allow: "publickey-credentials-get" });
  const box = make("article", { id: "message", className: "vaulted" }, page, make("p", { className: "loading", textContent: "Loading agent-vault…" }));
  box.dataset.key = d.id + " " + d.vault.link;
  const other = make("div", { className: "dock fallback", hidden: true }, opener(d));
  setTimeout(() => {
    if (box.classList.contains("up")) return;
    box.classList.add("stuck");
    box.lastChild.textContent = "agent-vault’s page didn’t load here.";
    other.hidden = false;
    hints();
  }, LOADS);
  return [box, other];
}

// A frame that is moved or put back loads again, and an approval in progress is
// lost, so a redraw of the same request changes only what stands above it.
function framed(d) {
  const box = $("message"), thread = d.threads?.[0];
  if (box?.dataset.key === d.id + " " + d.vault.link) return $("main").firstElementChild.replaceWith(header(d));
  const from = thread?.title || thread?.url ? make("p", { className: "reason from" }, "Thread: ", threadLink(thread)) : null;
  $("main").replaceChildren(...[header(d), from, ...frame(d)].filter(Boolean));
}

addEventListener("message", (e) => {
  const box = $("message"), page = box?.querySelector("iframe");
  if (!page || e.source !== page.contentWindow || e.origin !== new URL(page.src).origin || e.data?.source !== "agent-vault") return;
  const other = box.nextElementSibling, id = chosen, { state } = e.data;
  if (state === "ready") {
    box.classList.remove("stuck");
    box.classList.add("up");
    other.hidden = true;
    // The frame has its own ⌘↵, which only hears keys typed in it.
    if (!finger.matches && !document.querySelector("dialog[open]") && !document.activeElement?.matches(TEXTUAL)) page.focus({ preventScroll: true });
  } else if (state === "next" || state === "previous") {
    step(state === "next" ? 1 : -1);
  } else if (state === "passkey-failed") other.hidden = false;
  else if (state === "approved" || state === "denied") setTimeout(async () => {
    const d = find(id);
    gone.add(id);
    if (d && chosen === id) await move(following(d)?.id);
    say(state === "approved" ? "Approved." : "Denied.", true); // the frame that showed it is gone
    refresh(true).catch(() => {});
  }, SHOWN);
});

function vault(d) {
  const v = d.vault, node = make("article", { id: "message", className: "question " + d.group });
  if (v.reason) node.append(make("p", { textContent: v.reason }));
  const some = v.operations ? `${v.operations} ${v.operations === 1 ? "operation" : "operations"}.` : "";
  node.append(make("p", { textContent: [some, v.expires_at ? `Expires ${clock(d.expires)}.` : ""].filter(Boolean).join(" ") }));
  if (v.requested_at) node.append(make("p", { textContent: `Asked ${clock(new Date(v.requested_at * 1000).toISOString())}${v.requester ? " by " + v.requester : ""}, ${v.machine}.` }));
  const thread = d.threads?.[0];
  if (thread?.title || thread?.url) node.append(make("p", {}, "Thread: ", threadLink(thread)));
  if (!v.link && !v.id.startsWith("unlock-")) node.append(make("p", { className: "soft", textContent: "Its public address has closed. The thread that asked must send a new link." })); // an unlock is approved in the Bitwarden app
  return node;
}

// ---- the main pane: one message, in the conversation it joins ----

// In the order he reads: why now, what was said, what goes out. Then the dock.
function message(d) {
  const node = make("article", { id: "message", className: d.group + faded(d) });
  const change = fresh(d) ? changes(d) : null;
  if (d.said?.length) node.append(conversation(d));
  else if (d.reply) node.append(make("section", { className: "said" }, make("div", {}, make("p", { className: "by" }, make("strong", { textContent: d.reply.from })), make("p", {}, ...inline(d.reply.text)))));
  if (d.unread) node.append(make("p", { className: "unread", textContent: d.offline ? "" : `${d.app} can’t be read just now, so newer messages may be missing here.` }));

  const fresh_one = d.outside && !d.parent && !d.reply && d.group === "needs" ? (d.outside.subject ? ", new email, not a reply" : ", new message, not a reply") : "";
  node.append(make("p", { className: "by" }, make("strong", { textContent: d.sender }), fresh_one), tagged(d));
  node.append(make("div", { className: "bubble" }, d.outside?.subject ? make("p", { className: "subject" }, make("strong", {}, ...inline(d.outside.subject))) : "", ...d.lines.map((line) => make("p", {}, ...line.map((s) => segment(s.image ? { ...s, name: d.images?.find((i) => i.sha256 === s.image)?.name || "Picture" } : s))))));

  const seen = (d.linked || []).filter((m) => !m.id || !d.said?.some((s) => s.id === m.id));
  if (seen.length) node.append(make("section", { className: "said linked" }, make("h2", { textContent: seen.length > 1 ? "Messages it links to" : "Message it links to" }),
    ...seen.map((m) => (m.id ? once(d, m) : make("p", { className: "by" }, "This one can’t be shown here. ", make("a", { href: m.link, target: "_blank", rel: "noreferrer", textContent: "Open in Lark" }))))));

  const about = make("div", { className: "about" }), note = (text, className = "") => about.append(make("p", { className }, ...[text].flat()));
  if (d.stale && !d.stopped && !(d.newer && d.said?.length)) note(d.stale + ". Check that the message still fits.", "wait");
  for (const w of d.warnings || []) note(inline(w), "bad");
  if (d.group === "changing") {
    const last = d.feedback.at(-1);
    note(wished(d) ? ["You wrote: “", ...inline(wished(d)), "”"] : "You sent files.", "why");
    about.append(handed(sentWith(last)));
    if (!last?.taken) note(d.bot ? `${d.sender} is picking up your feedback.` : `Your feedback has not reached the thread yet. ${d.threads[0].machine} may be asleep or offline.`, "wait");
  } else if ((d.group === "closed" || d.also_to_group) && d.note) note([d.state === "rejected" ? "Your reason: " : "", ...inline(d.note)], "why");
  if (about.childNodes.length) node.append(about);
  if (change && compare) node.append(change.sides());

  const links = make("div", { className: "links" });
  if (change) links.append(action(compare ? "Hide the earlier version" : "Compare with the earlier version", () => { compare = !compare; render(true); }, "text"));
  if (d.group === "needs") {
    const alike = items.get("pending").filter((o) => o.to.id === d.to.id && !o.merged && !o.outside && !o.bot);
    if (alike.length > 1 && !d.merged && !d.bot) links.append(action(`Make these ${alike.length} drafts one message`, (b) => during(b, "Joining…", async () => {
      const made = await call("/api/merge", { drafts: alike.map((o) => ({ id: o.id, rev: o.rev })) });
      choose(made.id);
      await refresh(true);
    }), "text"));
    if (d.merged) links.append(action("Separate them again", (b) => during(b, "Separating…", async () => { await call("/api/split", { id: d.id, rev: d.rev }); await refresh(true); }), "text"));
  }
  const tag = tagger(d);
  if (tag) links.prepend(tag);
  const also = [d.edited && "Edited by you", d.group === "needs" && new Date(d.expires) - Date.now() < DAY && `Expires ${clock(d.expires)}`].filter(Boolean).join(". ");
  if (also) links.append(make("small", { textContent: also }));
  node.append(links);
  return node;
}

// Under the message: the comments where the margin does not hold them, and what it
// said before. Outside the message, so none of it is read as part of it.
const unfolded = new Set(); // ids of items whose history he opened
function below(d) {
  const out = [], resolved = (d.comments || []).filter((c) => c.resolved).length;
  if (!roomy.matches && shared(d).length) {
    const list = make("ul", { className: "pins" });
    list.append(...shared(d).map((c) => card(d, c, () => {
      const m = marks.find((m) => m.id === c.id);
      (m?.node || m?.range.startContainer.parentElement)?.scrollIntoView({ block: "center" });
    })));
    out.push(make("section", { className: "threads", ariaLabel: "Comments" }, make("h2", { textContent: "Comments" }), list));
  }
  if (resolved) out.push(action(showing.has(d.id) ? "Hide resolved comments" : `Show ${resolved} resolved ${resolved === 1 ? "comment" : "comments"}`, () => {
    if (showing.has(d.id)) showing.delete(d.id); else showing.add(d.id);
    render(true);
  }, "text resolved-toggle"));
  const past = [
    ...(d.versions || []).map((v) => ({ at: v.at, what: `Version ${v.rev}, replaced`, text: plain(v.text) })),
    ...(d.feedback || []).map((f) => ({ at: f.at, what: "You sent", text: (f.own || f.text || "").replace(/\s*\[attached: [^\]\n]*\]/g, "").split("\n\nThese comments stay on the item.")[0], files: sentWith(f) })),
  ].sort((a, b) => new Date(a.at) - new Date(b.at));
  if (past.length) {
    const fold = make("details", { className: "history", open: unfolded.has(d.id) }, make("summary", { textContent: `History (${past.length})` }),
      ...past.map((p) => make("section", {}, make("h3", { textContent: `${p.what}, ${clock(p.at)}` }), p.text ? make("p", { textContent: p.text }) : "", handed(p.files))));
    fold.ontoggle = () => { if (fold.open) unfolded.add(d.id); else unfolded.delete(d.id); };
    out.push(fold);
  }
  return out.length ? make("div", { className: "below" }, ...out) : null;
}

// Why this, why now: the one line between where it goes and what was said there.
function reason(d) {
  if (d.question || d.vault) return "";
  const change = fresh(d) ? changes(d) : null, node = make("p", { className: "reason" });
  if (d.offline) node.append(make("strong", { className: "wait", textContent: `The ${d.offline} is offline, and only it can send this. It waits here until then. ` }));
  if (d.stopped) node.append(make("strong", { className: "wait" }, ...inline(d.stopped + " ")));
  if (d.group === "needs" && d.due) node.append(make("strong", { className: "wait", textContent: `Needed by ${clock(d.due)}. ` }));
  if (change) node.append(make("strong", { textContent: "New version: " }), ...inline((d.changed || change.line).replace(/(?<![.!?])$/, "."), true));
  else node.append(...inline(d.why, true));
  if (d.bot) node.append(" ", make("span", { className: "from", textContent: `${d.sender} proposes this reply. Its card is in your Lark chat too; answering one closes both.` }));
  else node.append(" ", make("span", { className: "from" }, ...d.threads.flatMap((t, i) => [i ? ", " : "", threadLink(t)])));
  return node;
}

// Approved for later: nothing to do, unless he changes his mind.
function scheduled(d) {
  return make("div", { className: "dock" }, make("p", { className: "until" }, make("strong", { textContent: `Sends ${when(d.send_at)}. ` }), "If anyone writes there first, it stops and asks you again."),
    make("div", { className: "box does set" }, action("Cancel", (b) => during(b, "Cancelling…", async () => { await call("/api/cancel", { id: d.id, rev: d.rev }); await refresh(true); say("Cancelled. It is back in Pending.", true); })),
      action("Change time", (b) => later(d, b)), action("Send now", (b) => approve(d, b))));
}

// Where the buttons were: what became of it, and the way to the next one.
function settled(d) {
  const to = following(d), now = stay?.id === d.id;
  const next = to ? action("Next", () => move(following(d)?.id), now ? "quiet next" : "quiet") : now ? make("span", { className: "soft", textContent: "Nothing else is waiting." }) : "";
  return make("div", { className: "settled" }, outcome(d) ? stamp(d) : make("span"), next);
}

// When somebody else has to act on it: who, and when it is looked at again.
function checked(d) {
  if (!d.check_at) return "";
  return make("p", { className: "until" }, "Next check ", make("strong", { textContent: when(d.check_at) }), ", by ", threadLink(d.threads[0]), d.progress ? `. Moved since: ${d.progress}` : "");
}
// It stayed stuck, so he decides: send it as it is (the button below), drop it, or wait until a date.
function stuck(d) {
  if (!d.stuck || d.group !== "needs") return "";
  const drop = action("Drop it", (b) => during(b, "Dropping…", () => decide(d, "/api/reject", { note: "Dropped: it stayed stuck." }, "Dropped.")), "quiet refuse");
  return make("div", { className: "stuck", role: "group", ariaLabel: "Stuck: your choice" },
    make("p", {}, make("strong", { textContent: "Stuck, so it is your choice. " }), "It was waiting for ", ...inline(d.stuck.was), `. Checks missed: ${d.missed || 0}, moved: ${d.moved || 0}.`, d.progress ? ` Last news: ${d.progress}` : ""),
    make("p", {}, make("strong", { textContent: "Recommendation: " }), ...(d.recommend ? inline(d.recommend) : ["none yet, asked of "]), d.recommend ? "" : threadLink(d.threads[0])),
    make("div", { className: "choices" }, drop, action("Wait until…", () => waitUntil(d))));
}
function waitUntil(d) {
  const go = (at) => { box.close(); decide(d, "/api/wait", { until: new Date(at).toISOString() }, `Waiting until ${when(at)}.`).catch((error) => say(error.message)); };
  const at = (days, hour) => midnight(days) + hour * 3600e3;
  const rows = [["Tomorrow", at(1, 9)], ["In 3 days", at(3, 9)], ["In a week", at(7, 9)]].map(([label, t]) => { const b = make("button", { type: "button" }, label, make("time", { textContent: when(t) })); b.onclick = () => go(t); return b; });
  const local = (t) => there(t).toISOString().slice(0, 16);
  const own = make("input", { type: "datetime-local", value: local(at(1, 9)), min: local(Date.now()), max: local(Date.now() + 30 * DAY), ariaLabel: "Another date, Singapore time" });
  const set = make("button", { type: "submit", className: "quiet", textContent: "Wait" }), close = make("button", { type: "button", className: "quiet", textContent: "Close" });
  const form = make("form", {}, own, set);
  form.onsubmit = (e) => { e.preventDefault(); if (own.value) go(own.value + "+08:00"); };
  const box = make("dialog", { className: "later" }, make("h2", { textContent: "Wait until" }), ...rows, form,
    make("p", { textContent: "Singapore time. Nothing is sent or dropped; the thread is told to act then." }), close);
  dialog(box, close);
}

// What he can do about it: send the message, or say what is wrong with it. While
// there is feedback, the message cannot be sent, so what he typed is never lost
// and never sends anything.
function dock(d) {
  if (d.vault) {
    if (d.group !== "needs") return make("div", { className: "dock" }, settled(d));
    if (!/^https:/.test(d.vault.link || "")) return "";
    return make("div", { className: "dock" }, opener(d));
  }
  if (d.decided || d.state === "sending") return make("div", { className: "dock" }, settled(d), said(d) ? make("div", { className: "box" }, make("label", {}, "Never shared", make("em", { textContent: "This was settled before you shared what you wrote." })), pinned(d), typed.has(d.id) ? make("p", { className: "left", textContent: typed.get(d.id) }) : "", handed(files.get(d.id))) : "");
  if (d.question && d.group === "needs") return make("div", { className: "dock" }, stuck(d), answering(d));
  if (d.group === "scheduled") {
    const node = scheduled(d);
    if (stay?.id === d.id) node.prepend(settled(d));
    return node;
  }
  const share = action("Share feedback", (b) => during(b, "Sharing…", () => back(d)));
  const go = d.group === "needs" ? action(sure.has(lookalike(d)) ? "Send anyway" : coming(d) ? `Send ${when(d.send_at)}` : "Send message", (b) => approve(d, b, coming(d) ? d.send_at : "")) : d.group === "held" ? action("Take off hold", (b) => release(d, b)) : null;
  const more = d.group === "needs" && !d.bot ? action(arrow("m5 7 4 4 4-4"), () => later(d, go)) : null;
  if (more) more.title = more.ariaLabel = "Send later";
  const none = d.group === "needs" && d.bot ? action("Don’t reply", (b) => during(b, "Closing…", () => decide(d, "/api/reject", { note: "" }, `${d.sender} won’t reply to this one.`)), "text none-of-it refuse") : null;
  const stop = d.group === "needs" && d.loose?.length > 0;
  const b = box(d, { value: typed.get(d.id) || "", label: "Feedback", hint: d.group === "changing" ? "Add to your feedback" : "What should change?", first: share, second: go, now: () => {
    const has = said(d);
    if (more) { more.disabled = has || stop; more.className = has ? "quiet more" : "primary more"; }
    share.disabled = !has;
    share.hidden = !has; // it comes with something to share
    if (none) none.disabled = has;
    if (go) { go.disabled = has || stop; go.title = has ? "Share or clear your feedback first" : stop ? "Settle the names above first" : ""; }
    return has || !go ? share : go;
  } });
  if (d.group === "needs") { if (!d.outside) b.node.querySelector(".does").prepend(none || ownership(d)); if (more) go.after(more); }
  const why = d.group === "held" && make("p", { className: "until" }, d.until ? make("strong", { textContent: d.question ? "On hold until " : "Can’t be sent until " }) : "", ...inline(d.until ? d.until + "." : "You put this aside."));
  return make("div", { className: "dock" }, why || "", d.group === "changing" ? settled(d) : "", d.group === "held" || d.group === "changing" ? checked(d) : "", stuck(d), settle(d), b.node);
}
// Feedback with its comments. What he wrote is kept until it has arrived.
async function back(d) {
  await arrived(d.id);
  const all = carry(d);
  await call("/api/feedback", { id: d.id, rev: d.rev, text: all.text, notes: outgoing(d), files: all.files });
  sent(d.id, all);
  stays(d);
  await refresh(true);
  moveOn(d.id);
}
async function decide(d, path, more, done) {
  await call(path, { id: d.id, rev: d.rev, ...more });
  stays(d);
  await refresh(true);
  say(done, true);
  moveOn(d.id);
}

// What stands above the message in the chat, so the reader sees what it answers:
// how the thread began, and the last few. In a chat, only the last few, dimmed.
let whole = "";
const EMOJI = { THUMBSUP: "👍", ThumbsDown: "👎", OK: "👌", DONE: "✅", CheckMark: "✅", CrossMark: "❌", HEART: "❤️", LOVE: "😍", SMILE: "🙂", LAUGH: "😆", LOL: "😂", JOYFUL: "😂", CLAP: "👏", APPLAUSE: "👏", PRAISE: "👏", THANKS: "🙏", PRAY: "🙏", FISTBUMP: "🤜", MUSCLE: "💪", PARTY: "🎉", Fire: "🔥", EYES: "👀", GLANCE: "👀", WOW: "😮", SOB: "😭", CRY: "😢", FACEPALM: "🤦", THINKING: "🤔", SALUTE: "🫡", "+1": "👍", JIAYI: "➕", OnIt: "🏃", Get: "✔️", LGTM: "✅", Yes: "✅", No: "❌", ROSE: "🌹", FINGERHEART: "🫰", WAVE: "👋", BLUSH: "😊", WINK: "😉", SMART: "🧠" };
const emoji = (name) => EMOJI[name] || EMOJI[Object.keys(EMOJI).find((k) => k.toLowerCase() === name.toLowerCase())] || name.toLowerCase().replace(/_/g, " ");
const opened = new Set(); // long messages he opened
function once(d, m, first) {
  const long = m.text.length > (first ? 160 : 320) || m.text.split("\n").length > (first ? 2 : 6), open = opened.has(m.id), answers = m.id === d.parent;
  const time = m.link ? make("a", { href: m.link, target: "_blank", rel: "noreferrer", title: `Open this message in ${d.app}`, textContent: clock(m.at) }) : clock(m.at);
  const text = m.pictures?.length ? m.text.replace(/\s*\[image\]\s*/g, "\n").trim() : m.text || "(no text)";
  const node = make("div", { className: [answers && "answered", first && "began"].filter(Boolean).join(" ") }, make("p", { className: "by" }, make("strong", { textContent: m.from }), ", ", time, answers ? make("span", { className: "aside", textContent: ", the message this answers" }) : ""),
    text ? make("p", { className: long && !open ? (first ? "short first" : "short") : "" }, ...inline(text)) : "");
  if (long) node.append(action(open ? "Show less" : "Show all", () => { if (open) opened.delete(m.id); else opened.add(m.id); render(true); }, "text"));
  if (m.pictures?.length) node.append(make("div", { className: "thumbs" }, ...m.pictures.map((key) => {
    const picture = make("img", { src: `/api/images/${d.id}/${m.id}/${key}`, alt: "Picture in this message", loading: "lazy" });
    const b = make("button", { type: "button", title: "Enlarge" }, picture);
    b.onclick = () => enlarge(picture, { name: "Picture", image: "" });
    picture.onerror = () => b.replaceWith(make("small", { textContent: "A picture that can’t be shown here" }));
    return b;
  })));
  if (m.reactions?.length) node.append(make("p", { className: "reactions" }, ...m.reactions.map((r) => make("span", { textContent: `${emoji(r.name)} ${r.count}`, title: r.name }))));
  return node;
}
function conversation(d) {
  const all = d.said, from = all.length - (d.newer || 0), open = whole === d.id;
  const last = all.length - Math.max(3, (d.newer || 0) + 1);
  const list = make("section", { className: d.parent ? "said" : "said dim" });
  let hidden = 0, older = 0; // here but folded, and only in Lark
  const gap = () => {
    if (hidden + older) list.append(make("p", { className: "gap" }, `${hidden + older} left out`,
      hidden ? action(older ? `Show ${hidden}` : "Show", () => { whole = d.id; render(true); }, "text") : "",
      older && all[0].link ? make("a", { href: all[0].link, target: "_blank", rel: "noreferrer", textContent: `Open in ${d.app}` }) : ""));
    hidden = older = 0;
  };
  all.forEach((m, i) => {
    older += m.left || 0;
    if (!open && i < last && !(d.parent && (i === 0 || m.id === d.parent))) { hidden++; return; }
    gap();
    if (d.newer && i === from) list.append(make("p", { className: "since", textContent: "New since this was written" }));
    list.append(once(d, m, d.parent && i === 0));
  });
  return list;
}

const release = (d, button) => during(button, "Taking back…", async () => {
  await call("/api/hold", { id: d.id, rev: d.rev, hold: false });
  await refresh(true);
  say("Back in Pending.", true);
});

// ---- the list ----

// Every message that goes out is one kind, whatever app carries it.
const OWN = ["Decisions", "To read", "Approvals"];
const kind = (d) => (OWN.includes(d.app) ? d.app : "Outbound");
// A vault request is also a decision of his.
const filedUnder = (d, name) => kind(d) === name || (name === "Decisions" && Boolean(d.vault));
// Everything a search looks through: what was asked, by whom, and how it ended.
const haystack = (d) => [d.to.name, d.why, d.text, d.note, d.answer?.label, d.vault && [d.vault.reason, d.vault.machine], ...(d.threads || []).map((t) => t.title), ...(d.lines || []).flat().map((s) => s.text || s.at)].flat().filter(Boolean).join(" ").toLowerCase();
const found = (d) => !sought || sought.split(/\s+/).every((w) => haystack(d).includes(w));
const listed = (key) => items.get(key).filter((d) => (!app || filedUnder(d, app)) && found(d));
// Swiping and the shortcuts go through everything that is not decided, or through the settled ones.
function order() {
  const d = find(chosen), open = OPEN.flatMap(listed);
  if (d && stay?.id === d.id && d.group !== "needs") {
    const pending = listed("pending"), i = pending.findIndex((o) => stay.after.includes(o.id));
    return pending.toSpliced(i < 0 ? pending.length : i, 0, d);
  }
  return d?.decided ? (listed("settled").some((o) => o.id === d.id) ? listed("settled") : items.get("settled")) : open;
}
const find = (id) => LISTS.flatMap((l) => items.get(l.key)).find((d) => d.id === id);

function choose(id) {
  if (id !== chosen) compare = false;
  chosen = id;
  history.replaceState(null, "", id ? "#" + id : location.pathname);
  document.body.classList.remove("listing");
}
// After a decision: the message below in the same group, or the one above.
// What he just decided stays in front of him. Its neighbours are still the ones that
// stood around it, so "next" is the next one that waits.
let stay = null;
function stays(d) {
  const list = listed("pending").map((o) => o.id), i = list.indexOf(d.id);
  stay = { id: d.id, after: list.slice(i + 1), just: Date.now() };
}
// The next one that waits: what is due first, else what stood below the settled one.
function following(d) {
  const rest = listed("pending").filter((o) => o.id !== d.id);
  return rest.find((o) => o.due) || rest.find((o) => stay?.id === d.id && stay.after.includes(o.id)) || rest[0];
}

// ---- moving on ----

// After he has dealt with one, it says what became of it, rests a moment, and the next
// one comes. Anything he does meanwhile keeps him where he is. A page he has looked away
// from goes on at once: a browser stops the timers and animations it would wait for.
const PAUSE = 600, GUARD = 300, SLIDE = 90;
let going = null; // {id, due, timer} while it rests
let shielded = 0; // until then a tap or a key was meant for what stood there before
const busyHands = () => !!document.querySelector("dialog[open]") || !getSelection().isCollapsed;
// Only an end that is certain. One that failed, or that nobody has confirmed, stays.
const over = (d) => !!d && d.id === chosen && d.group !== "needs" && ["good", "work", "gone"].includes(outcome(d)?.kind) && !said(d);
function halt() { clearTimeout(going?.timer); going = null; }
function moveOn(id) {
  halt();
  const d = find(id);
  if (!over(d) || !following(d) || busyHands()) return;
  going = { id, due: Date.now() + PAUSE };
  if (document.hidden) advance();
  else going.timer = setTimeout(advance, PAUSE);
}
function advance() {
  if (!going || busy) return; // `during` comes back to it
  const { id } = going;
  halt();
  const d = find(id);
  if (over(d) && !busyHands() && !document.body.classList.contains("listing")) move(following(d)?.id);
}
// Looking away ends the rest, and so does coming back to one whose timer never ran.
addEventListener("visibilitychange", advance);
for (const type of ["pointerdown", "keydown", "wheel", "touchstart", "input"]) addEventListener(type, halt, { capture: true, passive: true });
document.addEventListener("selectionchange", () => { if (!getSelection().isCollapsed) halt(); });
// While the next one arrives, and a moment after, nothing on it can be pressed.
addEventListener("keydown", (e) => { if (Date.now() < shielded && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); e.stopImmediatePropagation(); } }, true);
// Done when the animation ends, or at once when the page is put away.
const unlessHidden = (animation) => new Promise((done) => {
  const end = () => { removeEventListener("visibilitychange", end); done(); };
  addEventListener("visibilitychange", end);
  animation.finished.then(end, end);
});
// Runs when he can see the page, which may be now.
function whenSeen(work) {
  const look = () => {
    if (document.hidden) return;
    removeEventListener("visibilitychange", look);
    work();
  };
  addEventListener("visibilitychange", look);
  look();
}
async function move(to) {
  halt();
  if (!find(to) || Date.now() < shielded) return;
  const main = $("main"), from = chosen;
  shielded = Infinity;
  main.inert = true;
  try {
    const card = $("message");
    if (card && !calm.matches && !document.hidden) await unlessHidden(card.animate([{ transform: "none", opacity: 1 }, { transform: "translateX(-40px)", opacity: 0 }], { duration: SLIDE, easing: "ease-in", fill: "forwards" }));
    if (chosen === from && find(to)) {
      choose(to);
      render(true);
      if (!document.hidden) arrive(1, SLIDE);
      $("side").querySelector("[aria-current]")?.scrollIntoView({ block: "nearest" });
    }
  } finally {
    // The moment in which nothing can be pressed is counted from when he sees it.
    whenSeen(() => {
      shielded = Date.now() + GUARD;
      setTimeout(() => {
        main.inert = false;
        const d = find(chosen), head = main.querySelector("h1");
        if (!d || !head) return;
        head.tabIndex = -1;
        head.focus({ preventScroll: true });
        $("announce").textContent = `Next: ${d.to.name}. ${d.question ? d.title || d.why : d.why}`;
      }, GUARD);
    });
  }
}

function step(by) {
  const all = order(), i = all.findIndex((d) => d.id === chosen);
  const to = all[i < 0 ? 0 : Math.min(all.length - 1, Math.max(0, i + by))];
  if (to && to.id !== chosen) { choose(to.id); render(true); arrive(by); $("side").querySelector("[aria-current]")?.scrollIntoView({ block: "nearest" }); }
}

const checkAt = (d) => d.check_at ? `. Check ${when(d.check_at)}` : "";
function row(d) {
  const asks = d.question && !d.question.link ? title(d.threads[0]) : d.why;
  const line = d.vault ? d.vault.reason || (d.why ? "Asked by " + d.why : "Vault access") : { needs: () => d.stopped || (d.stuck ? "Stuck. " : fresh(d) ? "New version. " : d.stale ? "Check again. " : "") + asks,
    scheduled: () => `Sends ${when(d.send_at)}`, changing: () => (d.feedback.at(-1)?.taken || d.bot ? "Writing a new version" : "Waiting for the thread") + checkAt(d), held: () => (d.until ? "On hold until " + d.until : "On hold") + checkAt(d),
    sent: () => d.why, closed: () => (d.answer?.label ? (d.question?.link ? "" : "Answered: ") + d.answer.label : ended[d.state] || d.state) }[d.group]();
  const due = d.group === "needs" && d.due;
  const node = make("button", { type: "button", className: `item ${d.group}${d.question ? " asks" : ""}` }, make("strong", { textContent: d.to.name }),
    make("time", { className: due ? "due" : "", textContent: (kind(d) === "Outbound" && d.app !== "Lark" ? d.app + " · " : "") + (due ? "by " + clock(d.due) : d.decided ? clock(d.decided) : age(d.updated)) }), make("span", { textContent: plain(line) }));
  if (!d.decided && of(d).length) node.append(make("span", { className: "mine", textContent: `${count(of(d).length)} unsent` }));
  if (d.id === chosen) node.setAttribute("aria-current", "true");
  node.onclick = () => { if (busy) return; choose(d.id); render(true); };
  return node;
}

// The search box stays where it is while the list around it is drawn again, or
// every letter typed would lose its place.
const seek = make("input", { type: "search", className: "seek", placeholder: "Search", ariaLabel: "Search the list", autocomplete: "off" });
const chips = make("div", { className: "apps" }), lists = make("div");
seek.oninput = () => {
  sought = seek.value.trim().toLowerCase();
  sidebar();
};
function sidebar() {
  const at = $("side").scrollTop;
  if (!seek.isConnected) {
    const help = make("button", { type: "button", className: "quiet help" }, "Keyboard shortcuts", cap(chord("help")));
    help.onclick = shortcuts;
    const keys = make("button", { type: "button", className: "quiet keyring", textContent: "Passkeys" });
    keys.onclick = () => passkeys().catch((error) => say(error.message));
    $("side").replaceChildren(seek, make("a", { className: "quiet boardlink", href: "/board", textContent: "Board: what waits on whom" }), chips, lists, help, keys, notifying);
    showNotifying();
  }
  const apps = new Set(OPEN.flatMap((k) => items.get(k)).map(kind));
  if (vaulted) apps.add("Approvals");
  if (OPEN.some((k) => items.get(k).some((d) => d.vault))) apps.add("Decisions");
  chips.replaceChildren(...(apps.size > 1 || vaulted ? ["", ...[...apps].sort()] : []).map((name) => {
    const chip = make("button", { type: "button", className: "quiet", textContent: name || "All" });
    chip.setAttribute("aria-pressed", String(app === name));
    chip.onclick = () => {
      app = name;
      const list = document.body.classList.contains("listing");
      if (!list && !order().some((d) => d.id === chosen)) choose(order()[0]?.id || "");
      document.body.classList.toggle("listing", list);
      render(true);
    };
    return chip;
  }));
  const only = app === "Approvals"; // nothing but what waits is known of the vault
  const none = (l) => (sought ? "Nothing matches." : only ? "No vault request waits for you." : l.empty);
  const move = make("button", { type: "button", className: "quiet", textContent: "Move now" });
  move.onclick = () => { location.hash = "move"; };
  lists.replaceChildren(moving ? make("p", { className: "moving" }, `This page can move to ${new URL(moving).host}. `, move) : "", ...LISTS.filter((l) => !only || l.key === "pending").map((l) => {
    const list = listed(l.key), name = only ? "Waiting" : l.name;
    const rows = list.length ? list.map(row) : [make("p", { className: "none", textContent: none(l) })];
    const forced = sought || only; // a search or a narrowed list shows what it found
    const count = l.key === "settled" ? "" : list.length || "";
    const fold = make("details", { open: Boolean(forced) || !folded[l.key], className: l.key },
      make("summary", {}, name, make("span", { className: "count", textContent: count })), ...rows);
    fold.ontoggle = () => {
      if (forced || folded[l.key] === !fold.open) return;
      folded[l.key] = !fold.open;
      try { localStorage.setItem(FOLDS, JSON.stringify(folded)); } catch { /* kept until the page closes */ }
    };
    return fold;
  }));
  $("side").scrollTop = at;
}

let looked = ""; // the message whose conversation was asked for last
let placed = ""; // the message on the page, so a redraw does not move it
let read = { of: "", at: 0 }; // the version on the page, and since when
function render(force) {
  const d = find(chosen);
  sidebar();
  const now = JSON.stringify([d, chosen, d && d.group !== "needs" && !!following(d)]); // a settled one says whether more wait
  if (!force && now === drawn) return; // never redrawn under his fingers
  drawn = now;
  const need = items.get("pending").length;
  document.title = need ? `(${need}) Waiting for you` : "Waiting for you";
  if (!d) {
    placed = "";
    $("main").replaceChildren(make("div", { className: "top" }, everything()), make("div", { className: "blank" }, make("h1", { textContent: need ? "Choose one from the list" : "Nothing waits for you" }), make("p", { textContent: need ? "" : "New messages and questions show up here by themselves." })));
    return;
  }
  if (framable(d)) {
    framed(d);
    if (placed !== d.id) ready();
    placed = d.id;
    return;
  }
  const at = placed === d.id && $("log")?.scrollTop, idle = [document.body, null].includes(document.activeElement) || document.activeElement.id === "box";
  if (read.of !== d.id + d.rev) read = { of: d.id + d.rev, at: Date.now() };
  const node = d.vault ? vault(d) : d.question ? decision(d) : message(d), log = make("div", { id: "log" }, node);
  const after = !d.vault && below(d);
  if (after) log.append(after);
  $("main").replaceChildren(...[header(d), reason(d), log, dock(d)].filter(Boolean));
  highlight(d);
  margin(d);
  hints();
  // A long one opens with all of our message in view, or its start, and what it answers above it.
  const ours = node.querySelector(".bubble"), tags = node.querySelector(".tags") || ours, top = ours && tags.offsetTop - log.offsetTop;
  const start = ours ? Math.min(top - 60, ours.offsetTop - log.offsetTop + ours.offsetHeight + 70 - log.clientHeight) : 0;
  log.scrollTop = at === false || at === undefined ? (d.question || d.vault ? 0 : start) : at;
  if (placed !== d.id || idle) ready();
  placed = d.id;
  if (!d.decided && !d.vault && looked !== d.id) { looked = d.id; call("/api/look", { id: d.id, rev: d.rev }).catch(() => {}); }
}

// ---- swiping ----

const calm = matchMedia("(prefers-reduced-motion: reduce)");
function arrive(by, duration = 170) {
  if (!calm.matches) $("message")?.animate([{ transform: `translateX(${by * 60}px) scale(.98)`, opacity: 0.3 }, { transform: "none", opacity: 1 }], { duration, easing: "cubic-bezier(.2,.8,.2,1)" });
}
let touch = null; // {x, y, by, card, dx}
$("main").addEventListener("touchstart", (e) => {
  touch = null;
  if (e.touches.length > 1 || busy || visualViewport?.scale > 1.05 || !getSelection().isCollapsed || e.target.closest("select, textarea, video")) return;
  const { clientX: x, clientY: y } = e.touches[0];
  if (x < 24 || x > innerWidth - 24) return; // the browser's own back and forward
  touch = { x, y, card: $("message"), dx: 0 };
}, { passive: true });
$("main").addEventListener("touchmove", (e) => {
  if (!touch?.card) return;
  const dx = e.touches[0].clientX - touch.x, dy = e.touches[0].clientY - touch.y;
  if (!touch.sure) {
    if (Math.abs(dx) < 12 && Math.abs(dy) < 12) return;
    if (Math.abs(dx) < Math.abs(dy) * 1.4) { touch.card = null; return; } // he is scrolling
    touch.sure = true;
  }
  e.preventDefault();
  const list = order(), i = list.findIndex((d) => d.id === chosen);
  touch.dx = dx;
  touch.card.style.transform = `translateX(${list[i + (dx < 0 ? 1 : -1)] ? dx : dx / 5}px)`; // the end gives way only a little
}, { passive: false });
for (const end of ["touchend", "touchcancel"]) $("main").addEventListener(end, () => {
  const { sure, card, dx } = touch || {}, before = chosen;
  touch = null;
  if (!sure) return;
  if (end === "touchend" && Math.abs(dx) > Math.min(90, innerWidth / 4)) step(dx < 0 ? 1 : -1);
  if (chosen === before) {
    if (!calm.matches) card.animate([{ transform: card.style.transform }, { transform: "none" }], { duration: 170, easing: "ease-out" });
    card.style.transform = "";
  }
});

const arrow = (path) => {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg"), line = document.createElementNS("http://www.w3.org/2000/svg", "path");
  for (const [k, v] of Object.entries({ viewBox: "0 0 18 18", fill: "none", stroke: "currentColor", "stroke-width": 1.6, "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true" })) svg.setAttribute(k, v);
  line.setAttribute("d", path);
  svg.append(line);
  return svg;
};
const outside = () => { const svg = arrow("M7 4.5H4.5v9h9V11M10 4.5h3.5V8M13 5 8.5 9.5"); svg.setAttribute("class", "outside"); return svg; };
// On a phone the list is a page of its own.
function everything() {
  const node = make("button", { type: "button", className: "quiet all" }, arrow("M11 4 6 9l5 5"), "Everything");
  node.querySelector("svg").setAttribute("width", 18);
  node.onclick = () => document.body.classList.add("listing");
  return node;
}
function header(d) {
  const list = order(), i = list.indexOf(d), own = LISTS.find((l) => items.get(l.key).includes(d)), among = listed(own.key).includes(d) ? listed(own.key) : items.get(own.key);
  const go = (label, path, by) => {
    const b = make("button", { type: "button", className: "quiet", ariaLabel: label, title: label, disabled: !list[i + by] }, arrow(path));
    b.onclick = () => step(by);
    return b;
  };
  const where = (d.parent && d.said?.[0]?.link) || d.chat, name = make("h1", {}, where ? make("a", { href: where, target: "_blank", rel: "noreferrer", title: `Open in ${d.app}` }, d.to.name, outside()) : make("span", {}, ...inline(d.to.name, !!d.question)));
  return make("header", { className: "top" }, everything(), face(d), make("div", { className: "name" }, name, recipients(d), firstTime(d), ...landing(d)),
    make("div", { className: "pager" }, make("span", { className: "place", textContent: stay?.id === d.id && d.group !== "needs" ? `${listed("pending").length} pending` : `${among.indexOf(d) + 1} of ${among.length}` }), go(`Previous (${chord("previous")})`, "M11 4 6 9l5 5", -1), go(`Next (${chord("next")})`, "m7 4 5 5-5 5", 1)));
}

// The passkeys that can sign in and approve. Adding or removing one is signed by
// one that works now; being signed in is not enough.
async function passkeys(done = "") {
  const { passkeys: keys } = await call("/api/passkeys");
  const note = make("p", { className: "said", textContent: done, role: "status" });
  const close = make("button", { type: "button", className: "quiet", textContent: "Close" });
  const box = make("dialog", { className: "passkeys" });
  const button = (textContent, className, work) => {
    const b = make("button", { type: "button", className, textContent });
    b.onclick = async () => {
      b.disabled = true;
      note.textContent = "";
      try { await work(b); } catch (error) {
        note.textContent = error.name === "NotAllowedError" ? "The passkey was not confirmed. Nothing changed."
          : error.name === "InvalidStateError" ? "That password manager already has a passkey for this page. Choose another one." : error.message;
      }
      b.disabled = false;
    };
    return b;
  };
  const sign = async (asking, done) => {
    await call("/api/passkeys/confirm", { ticket: asking.ticket, credential: await passkey(asking.options) });
    box.close();
    await passkeys(done);
  };
  // Asking the passkey needs a tap of its own, so each change has two steps.
  const then = (at, text, asking, done) => {
    const step = button(text, "primary", () => sign(asking, done));
    at.replaceWith(step);
    step.focus();
  };
  const rows = keys.map((k) => {
    const row = make("li", {}, make("span", {}, make("strong", { textContent: k.name }), make("small", { textContent: k.added ? "Added " + clock(k.added) : "" })));
    if (keys.length > 1) row.append(button("Remove", "quiet", async (b) => {
      const asking = await call("/api/passkeys/remove", { id: k.id });
      note.textContent = `Removing ${k.name}. Other devices will be signed out.`;
      then(b, "Confirm removal", asking, `${k.name} was removed.`);
    }));
    return row;
  });
  const name = make("input", { type: "text", maxLength: 40, placeholder: "Bitwarden", ariaLabel: "Name of the new passkey", autocomplete: "off" });
  const add = button("Add passkey", "primary", async (b) => {
    const called = name.value.trim() || name.placeholder;
    const { ticket, options } = await call("/api/passkeys/add", { name: called });
    const made = await navigator.credentials.create({ publicKey: { ...options, challenge: bytes(options.challenge), user: { ...options.user, id: bytes(options.user.id) }, excludeCredentials: options.excludeCredentials.map((c) => ({ ...c, id: bytes(c.id) })) } });
    const asking = await call("/api/passkeys/made", { ticket, id: made.id, client_data: text64(made.response.clientDataJSON), auth_data: text64(made.response.getAuthenticatorData()), public_key: text64(made.response.getPublicKey()) });
    note.textContent = "Now confirm it with a passkey that already works.";
    name.disabled = true;
    then(b, "Confirm with current passkey", asking, `${called} was added.`);
  });
  box.append(make("h2", { textContent: "Passkeys" }), make("p", { className: "hint", textContent: "Each one can sign in and approve." }),
    make("ul", {}, ...rows), make("h3", { textContent: "Add a passkey" }), name, note, make("div", { className: "row" }, close, add));
  dialog(box, close);
}

// ---- notifications on this device ----

const PHONE = matchMedia("(pointer: coarse)").matches ? "phone" : "computer";
const APPLE = /iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
const INSTALLED = navigator.standalone || matchMedia("(display-mode: standalone)").matches;
const NOTIFIES = "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;

const notifying = make("button", { type: "button", className: "quiet keyring", textContent: `Notify me on this ${PHONE}` });
notifying.onclick = () => notifications().catch((error) => say(error.message));
async function subscription() {
  const worker = NOTIFIES && await navigator.serviceWorker.getRegistration("/");
  return (worker && await worker.pushManager.getSubscription()) || null;
}
// on: this browser has a subscription, the server knows it, and showing is allowed.
async function notifyState() {
  const own = await subscription();
  const state = await call("/api/push", { endpoint: own?.endpoint || "" });
  return { ...state, own, on: state.on && !!own && Notification.permission === "granted" };
}
async function showNotifying() {
  if (!NOTIFIES) return;
  try { notifying.textContent = (await subscription()) && (await notifyState()).on ? `Notifications on this ${PHONE}: on` : `Notify me on this ${PHONE}`; } catch { /* asked again when he opens it */ }
}

async function notifications() {
  const box = make("dialog", { className: "passkeys" });
  const close = make("button", { type: "button", className: "quiet", textContent: "Close" });
  const note = make("p", { className: "said", role: "status" });
  const hint = make("p", { className: "hint" }), row = make("div", { className: "row" });
  const button = (textContent, className, work) => {
    const b = make("button", { type: "button", className, textContent });
    b.onclick = async () => {
      b.disabled = true;
      note.textContent = "";
      try { await work(); } catch (error) { note.textContent = error.message; }
      b.disabled = false;
    };
    return b;
  };
  let state = { on: false, others: 0 };
  const draw = async () => {
    state = await notifyState();
    showNotifying();
    const buttons = [close];
    if (state.others) buttons.push(button("Turn off elsewhere", "quiet", async () => {
      await call("/api/push/off", { endpoint: state.own?.endpoint || "", others: true });
      await draw();
      note.textContent = "Notifications are off on your other devices.";
    }));
    if (!NOTIFIES) {
      hint.textContent = APPLE && !INSTALLED ? "First add this page to your Home Screen: tap Share, then Add to Home Screen. Open it from there, sign in, and tap this button again."
        : "This browser can’t show notifications. Lark keeps telling you what waits.";
    } else if (Notification.permission === "denied") {
      hint.textContent = "Notifications are blocked for this page. Allow them in the settings of this " + PHONE + ", then come back.";
    } else if (state.on) {
      hint.textContent = state.proven ? `On. What waits for you shows up on this ${PHONE}.` : "On, but not confirmed yet. Lark keeps telling you too until a notification has arrived here.";
      buttons.push(button("Turn off", "quiet", turnOff), button("Send a test", "primary", test));
    } else {
      hint.textContent = `Get a notification on this ${PHONE} when something starts to wait for you.`;
      buttons.push(button("Turn on", "primary", turnOn));
    }
    row.replaceChildren(...buttons);
  };
  const test = async () => {
    await call("/api/push/test", { endpoint: state.own.endpoint });
    note.textContent = "Test sent. It should arrive in a few seconds.";
    for (let i = 0; i < 10 && !state.proven && box.open; i++) { await pause(1500); state = await notifyState(); }
    if (!box.open) return;
    if (!state.proven) { note.textContent = "No notification was confirmed yet. If one arrives, tap it."; return; }
    await draw();
    note.textContent = "The test arrived.";
  };
  const turnOn = async () => {
    // Asked first: a browser only allows it right after his tap.
    if (await Notification.requestPermission() !== "granted") { await draw(); return; }
    await navigator.serviceWorker.register("/sw.js", { scope: "/", updateViaCache: "none" });
    const worker = await navigator.serviceWorker.ready;
    await (await worker.pushManager.getSubscription())?.unsubscribe(); // one the server dropped does not work again
    const own = await worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: bytes(state.key) });
    await call("/api/push/on", { endpoint: own.endpoint, p256dh: text64(own.getKey("p256dh")), auth: text64(own.getKey("auth")) });
    await draw();
    await test();
  };
  const turnOff = async () => {
    await call("/api/push/off", { endpoint: state.own.endpoint });
    await state.own.unsubscribe();
    await draw();
    note.textContent = state.others ? "" : "Off. Lark tells you what waits again.";
  };
  await draw();
  box.append(make("h2", { textContent: "Notifications" }), hint, note, row);
  dialog(box, close);
}

// Takes away the notifications about what does not wait any more.
async function clearNotifications() {
  if (!NOTIFIES || Notification.permission !== "granted") return;
  try {
    const worker = await navigator.serviceWorker.getRegistration("/");
    const tags = (await worker?.getNotifications() || []).map((n) => n.tag);
    const waits = new Set(items.get("pending").map((d) => d.id));
    // One the page has never seen may be newer than its list, so it stays.
    for (const id of waits) waited.add(id);
    for (const d of [...items.get("settled"), ...items.get("working")]) waited.add(d.id);
    const settled = tags.filter((id) => waited.has(id) && !waits.has(id));
    if (settled.length) worker.active?.postMessage({ settled });
  } catch { /* they stay until he clears them */ }
}
const waited = new Set(); // every item this page has listed
if (NOTIFIES) navigator.serviceWorker.addEventListener("message", ({ data }) => {
  if (typeof data?.open !== "string" || typeof data.token !== "string") return;
  keepNotified(data.token);
  if (!MOVING.test(location.hash)) {
    if (data.open) { chosen = data.open; history.replaceState(null, "", "#" + chosen); document.body.classList.remove("listing"); } else document.body.classList.add("listing");
  }
  if (!$("app").hidden) refresh(true).catch(() => {});
});

function shortcuts() {
  const close = make("button", { type: "button", className: "primary", textContent: "Close" });
  dialog(make("dialog", { className: "keys" }, make("h2", { textContent: "Keyboard shortcuts" }),
    make("dl", {}, ...[["go", "The dark button: send the message, or share all your comments if you wrote some"], ["drop", "Drop it, or don’t reply, where the card offers that. Not while you are typing"], ["save", "Save a comment. Nothing is sent yet"], ["line", "New line in a comment"], ["next", "Next"], ["previous", "Previous"], ["help", "Show the shortcuts"]].flatMap(([k, label]) => [make("dt", {}, cap(chord(k))), make("dd", { textContent: label })])), close), close);
}

addEventListener("keydown", (e) => {
  if (!held(e) || e.isComposing || $("app").hidden || document.querySelector("dialog[open]")) return;
  const drop = e.key === "Enter" && e.shiftKey;
  if (drop && e.target.closest?.(TEXTUAL)) return;
  // A framed vault request is decided in its frame, which takes the keys. The desk can't press there.
  const page = e.key === "Enter" && document.querySelector("#message.up iframe");
  const run = page ? () => {
    page.focus();
    say(`Press ${chord(drop ? "deny" : "go")} again to ${drop ? "deny" : "approve"}.`, true);
  } : drop ? () => {
    if (Date.now() - read.at > 700) document.querySelector(".dock .refuse:not(:disabled)")?.click();
  } : e.key === "Enter" ? () => {
    // A second press, or one meant for what stood here a moment ago, does nothing.
    if (Date.now() - read.at > 700) document.querySelector(".dock button.primary:not(:disabled)")?.click();
  } : e.shiftKey && e.code === "Period" ? () => step(1) : e.shiftKey && e.code === "Comma" ? () => step(-1) : e.code === "Slash" && !e.shiftKey ? shortcuts : null;
  if (!run) return;
  e.preventDefault();
  if (!e.repeat && !busy && Date.now() >= shielded) run();
});

// ---- loading ----

// By app, then by chat. What is due first leads, and brings its chat and its app along.
const soonest = (d) => (d.due ? new Date(d.due).getTime() : 9e15 + new Date(d.updated).getTime());
function arrange(list) {
  const first = (key) => list.reduce((m, d) => m.set(key(d), Math.min(m.get(key(d)) ?? Infinity, soonest(d))), new Map());
  const chat = (d) => d.app + d.to.id, apps = first(kind), chats = first(chat);
  return list.sort((a, b) => apps.get(kind(a)) - apps.get(kind(b)) || (kind(a) < kind(b) ? -1 : kind(a) > kind(b) ? 1 : 0)
    || chats.get(chat(a)) - chats.get(chat(b)) || (a.to.id < b.to.id ? -1 : a.to.id > b.to.id ? 1 : soonest(a) - soonest(b)));
}
const item = () => "item=" + encodeURIComponent(chosen);
async function refresh(force) { take(await call("/api/drafts?" + item()), force); }
function take(answer, force) {
  version = answer.version;
  if (answer.instead) { // it became part of a combined message
    chosen = answer.instead;
    history.replaceState(null, "", "#" + chosen);
  }
  // Sent here by the board to sign in: back there.
  if (location.search === "?to=board") { location.replace("/board"); return; }
  $("gate").hidden = true;
  $("app").hidden = false;
  if (notified) { // opening it is the proof that notifications reach him
    const token = notified;
    keepNotified("");
    call("/api/push/seen", { token, opened: true }).catch(() => keepNotified(token));
  }
  const now = JSON.stringify(answer);
  if (!force && now === shown) return;
  shown = now;
  const before = find(chosen), was = before?.id;
  if (before?.parts) parts.set(was, before.parts);
  items = new Map(LISTS.map((l) => [l.key, []]));
  for (const d of answer.drafts.filter((x) => !gone.has(x.id))) { d.group = d.vault ? "needs" : d.scheduled ? "scheduled" : d.changes ? "changing" : d.held ? "held" : "needs"; items.get(d.group === "needs" ? "pending" : "working").push(d); }
  for (const d of answer.decided) { d.group = d.state === "sent" ? "sent" : "closed"; items.get("settled").push(d); }
  for (const k of OPEN) items.set(k, arrange(items.get(k)));
  vaulted = !!answer.vault;
  moving = answer.move || "";
  if (app && app !== "Approvals" && !answer.drafts.some((d) => filedUnder(d, app))) app = "";
  goAlong();
  if (chosen && !find(chosen)) { // a combined one was separated: he stays with its first part
    const part = OPEN.flatMap((k) => items.get(k)).find((d) => before?.parts?.includes(d.id));
    if (part) { if (stay?.id === chosen) stay.id = part.id; choose(part.id); }
  }
  if (chosen && !find(chosen)) {
    if (!before) say("That link is not here any more. Items are kept for a month after they are settled, and answers for a year.");
    choose("");
  }
  if (!chosen) choose(listed("pending")[0]?.id || "");
  clearNotifications();
  if (!force && typing() && was === chosen) sidebar(); else render(force);
}
addEventListener("hashchange", () => {
  if (MOVING.test(location.hash)) return movePage();
  chosen = linked();
  if (!$("app").hidden) refresh(true).catch(() => {});
});

// The server answers as soon as anything changes, so the page is never behind.
const pause = (ms) => new Promise((done) => setTimeout(done, ms));
let line; // the open question; a page nobody looks at asks nothing
async function follow() {
  for (;;) {
    if (document.hidden || $("app").hidden || busy) { await pause(400); continue; }
    line = new AbortController();
    try {
      const answer = await call(`/api/drafts?after=${version}&${item()}`, undefined, AbortSignal.any([line.signal, AbortSignal.timeout(40000)]));
      if (busy || touch) await pause(200); else take(answer, false); // never redrawn under his finger; asked again after
      $("app").classList.remove("offline");
    } catch (error) {
      if (line.signal.aborted) continue;
      if (error.name === "TypeError" || error.name === "TimeoutError") $("app").classList.add("offline");
      await pause(3000);
    }
  }
}
document.addEventListener("visibilitychange", () => { if (document.hidden) line?.abort(); });
setInterval(() => { if (!document.hidden && !$("app").hidden) sidebar(); }, 60000); // the ages
document.body.append(chooser);
load();
// At a new address that is not set up yet, the only way in starts from the old one.
function arriving(error) {
  if (!error.from) { if ($("gate").hidden) say(error.message); return; }
  $("app").hidden = true;
  $("gate").hidden = false;
  door("Not set up yet", "Start the move from the address you use now.", "Go there", "Opening…", async () => location.assign(error.from + "/#move"));
}
if (MOVING.test(location.hash)) movePage();
else refresh(true).catch(arriving).finally(follow);
