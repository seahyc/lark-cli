"use strict";
const $ = (id) => document.getElementById(id);
const make = (tag, props = {}, ...children) => {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children.filter((c) => c !== null && c !== undefined && c !== ""));
  return node;
};
const bytes = (s) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
const text64 = (b) => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");

const VERSION = "PAGE_VERSION";
const GROUPS = [
  { key: "needs", name: "Needs you", empty: "Nothing needs you. New messages show up here by themselves." },
  { key: "changing", name: "Being changed", empty: "No message is being changed." },
  { key: "held", name: "On hold", empty: "Nothing is on hold." },
  { key: "sent", name: "Sent", empty: "Nothing was sent in the last three days.", past: true },
  { key: "closed", name: "Not sent", empty: "Nothing was rejected, withdrawn or expired in the last three days.", past: true },
];
const OPEN = ["needs", "changing", "held"]; // what is not decided yet
let items = new Map(GROUPS.map((g) => [g.key, []]));
let chosen = location.hash.slice(1); // the message in the main pane
let group = "needs"; // the group a phone lists
let draft = null; // {id, mode: "edit" | "feedback" | "reject", text}: what is being typed is never redrawn
let compare = false; // the earlier version is open
const own = new Map(); // draft id -> the thread that may answer the replies ("" for the bot)
const unfolded = new Set(["needs", "changing", "held"]);
let shown = "", drawn = "";
let version = ""; // of the list on the page
let app = ""; // only this app's messages; empty for all

async function call(path, body, signal) {
  const response = await fetch(path, body === undefined ? { headers: { "X-Page": VERSION }, signal } : {
    method: "POST", headers: { "Content-Type": "application/json", "X-Page": VERSION }, body: JSON.stringify(body),
  });
  const answer = await response.json().catch(() => ({}));
  // An older page may not show everything a message has, so it is never left open.
  if (response.status === 412 && !draft?.text && Date.now() - (sessionStorage.reloaded || 0) > 10000) {
    sessionStorage.reloaded = Date.now();
    location.reload();
    await new Promise(() => {});
  }
  if (response.status === 401) { gate(); throw new Error(answer.error || "Sign in again."); }
  if (!response.ok) throw new Error(answer.error || "The server didn’t answer. Try again.");
  return answer;
}

// ---- telling the owner something ----

let quiet;
function say(message, good) {
  clearTimeout(quiet);
  $("notice").textContent = message;
  $("notice").hidden = !message;
  $("notice").className = good ? "good" : "";
  if (good) quiet = setTimeout(() => say(""), 5000);
}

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
}

// ---- passkey ----

async function passkey(options) {
  if (!window.PublicKeyCredential) throw new Error("This browser can’t use your passkey. Open the page in Safari.");
  const got = await navigator.credentials.get({ publicKey: {
    ...options, challenge: bytes(options.challenge),
    allowCredentials: options.allowCredentials.map((c) => ({ ...c, id: bytes(c.id) })),
  } });
  return {
    id: got.id, client_data: text64(got.response.clientDataJSON),
    auth_data: text64(got.response.authenticatorData), signature: text64(got.response.signature),
  };
}

let asked = false;
function gate() {
  shown = drawn = "";
  $("app").hidden = true;
  $("side").replaceChildren();
  $("main").replaceChildren();
  $("gate").hidden = false;
  const able = !!window.PublicKeyCredential;
  $("gate-help").hidden = able;
  $("sign-in").hidden = !able;
  $("safari").href = "x-safari-" + location.href;
  if (!able || asked) return;
  asked = true;
  // Ask at once. A browser that wants a tap first refuses, and the button is already there for it.
  enter().catch(() => {});
}

async function enter() {
  const asking = await call("/api/login/begin", {});
  await call("/api/login/finish", { ticket: asking.ticket, credential: await passkey(asking.options) });
  await refresh(true);
}
$("sign-in").onclick = () => during($("sign-in"), "Waiting for passkey…", enter);

// ---- words ----

const clock = (iso) => {
  const d = new Date(iso), today = new Date().toDateString() === d.toDateString();
  return d.toLocaleString([], today ? { hour: "numeric", minute: "2-digit" } : { weekday: "short", hour: "numeric", minute: "2-digit" });
};
function age(iso) {
  const m = Math.max(0, Math.round((Date.now() - new Date(iso)) / 60000));
  return m < 1 ? "now" : m < 60 ? `${m} min` : m < 1440 ? `${Math.round(m / 60)} h` : `${Math.round(m / 1440)} d`;
}
const plain = (text) => text.replace(/@\{([^}]*)\}/g, "@$1").replace(/\*\*(.+?)\*\*/g, "$1").replace(/\[([^\]]+)\]\((https?:[^)\s]+)\)/g, "$1 ($2)");
const title = (t) => t.title || "Untitled thread";
const ended = { sent: "Sent", rejected: "Rejected", withdrawn: "Withdrawn", expired: "Expired", failed: "Lark refused it", unsure: "Unclear. Check the chat" };
const fresh = (d) => d.group === "needs" && !!d.before;

// ---- pieces ----

function icon(d) {
  const box = make("span", { className: "face" });
  const letters = () => { box.textContent = [...d.to.name.replace(/^#/, "")][0] || "?"; };
  if (d.to.avatar) {
    const face = make("img", { src: "/api/images/" + d.to.avatar, alt: "" });
    face.onerror = letters;
    box.append(face);
  } else letters();
  return make("span", { className: "who", ariaHidden: "true" }, box, make("span", { className: "app-mark", textContent: d.app }));
}

function segment(s) {
  if (s.cover) {
    const film = make("video", { src: "/api/images/" + s.image, poster: "/api/images/" + s.cover, controls: true, playsInline: true, preload: "metadata", ariaLabel: s.name });
    const node = make("span", { className: "picture film" }, film, make("small", { textContent: s.name }));
    film.onerror = () => node.replaceWith(make("span", { className: "warn", textContent: `${s.name} could not be played.${find(chosen)?.decided ? "" : " Reload the page before you approve this."}` }));
    return node;
  }
  if (s.image) {
    const picture = make("img", { src: "/api/images/" + s.image, alt: s.name });
    const node = make("button", { type: "button", className: "picture" }, picture, make("small", { textContent: `${s.name} · Enlarge` }));
    node.onclick = () => enlarge(picture);
    picture.onerror = () => node.replaceWith(make("span", { className: "warn", textContent: `${s.name} could not be shown.${find(chosen)?.decided ? "" : " Reload the page before you approve this."}` }));
    return node;
  }
  if (s.at) return make("span", { className: "at", textContent: "@" + s.at });
  if (s.href) {
    const safe = /^https?:\/\//i.test(s.href);
    const link = make("a", { textContent: s.text, rel: "noreferrer", target: "_blank" });
    if (safe) link.href = s.href;
    return s.text === s.href ? link : make("span", {}, link, make("span", { className: "url", textContent: ` (${s.href})` }));
  }
  let node = document.createTextNode(s.text);
  if (s.italic) node = make("em", {}, node);
  if (s.bold) node = make("strong", {}, node);
  return node;
}

// A picture over the whole screen: high enough to read, moved by scrolling. A tap on it shows all of it.
function enlarge(picture) {
  const big = make("img", { src: picture.src, alt: picture.alt });
  const close = make("button", { type: "button", className: "primary", textContent: "Close" });
  const box = make("dialog", { className: "viewer" }, make("div", { className: "scroll" }, big), close);
  big.onclick = () => box.classList.toggle("whole");
  dialog(box, close);
}

function dialog(box, close) {
  close.onclick = () => box.close();
  box.onclose = () => box.remove();
  document.body.append(box);
  box.showModal();
}

function threadLink(t) {
  if (!/^https:\/\//.test(t.url || "")) return make("span", { textContent: title(t) });
  return make("a", { textContent: title(t), href: t.url, target: "_blank", rel: "noreferrer" });
}

function recipients(d) {
  const t = d.to;
  if (t.new) return make("p", { className: "facts", textContent: `New private group. Approving creates it with ${t.people.join(", ")} and ${d.sender}.` });
  if (t.direct) return make("p", { className: "facts", textContent: "Your own chat with " + d.sender });
  const people = t.people.slice(0, 6), rest = t.people.slice(6);
  const box = make("div", { className: "facts" }, `${t.members} ${t.members === 1 ? "person" : "people"}: ${people.join(", ")}`);
  if (rest.length) box.append(make("details", {}, make("summary", { textContent: `and ${t.members - people.length} more` }), rest.join(", ")));
  return box;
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

// ---- actions, each with a key ----

let keys = new Map(); // key -> {label, run}
function key(k, label, run) { keys.set(k, { label, run }); }
const cap = (k) => make("kbd", { textContent: k, ariaHidden: "true" });
function action(k, label, run, className = "") {
  const button = make("button", { type: "button", className }, label, cap(k));
  button.setAttribute("aria-keyshortcuts", k);
  button.onclick = () => run(button);
  key(k, label, () => { button.focus(); run(button); });
  return button;
}
function away(k, label, href) {
  const link = make("a", { className: "button", href, target: "_blank", rel: "noreferrer" }, label, cap(k));
  key(k, label, () => link.click());
  return link;
}

const modes = {
  edit: { path: "/api/edit", field: "text", label: "Message", go: "Save and preview", busy: "Saving…",
    hint: "**bold**, [text](link) and @{Full Name} work. Move [Picture 1] to move that picture or video, or delete it to leave it out. Nothing is sent until you approve." },
  feedback: { path: "/api/feedback", field: "text", label: "What should change?", go: "Send to the thread", busy: "Sending…",
    hint: "The thread gets your words and writes a new version. Until then this can’t be sent." },
  reject: { path: "/api/reject", field: "note", label: "Why not? (optional)", go: "Reject", busy: "Rejecting…",
    hint: "The message won’t be sent. The thread is told, with your reason." },
};
const begin = (d, mode) => () => { draft = { id: d.id, mode, text: mode === "edit" ? d.text : "" }; render(true); $("box").focus(); };

function editor(d) {
  const mode = modes[draft.mode];
  const box = make("textarea", { id: "box", value: draft.text, className: draft.mode === "edit" ? "tall" : "" });
  box.oninput = () => { draft.text = box.value; };
  const save = make("button", { type: "button", className: "primary" }, mode.go, cap("⌘↵"));
  save.onclick = () => during(save, mode.busy, async () => {
    await call(mode.path, { id: d.id, rev: d.rev, [mode.field]: draft.text });
    const stay = draft.mode === "edit";
    const done = { feedback: "Sent to the thread. The message comes back here with the new version.", reject: "Rejected. The thread is told." }[draft.mode];
    draft = null;
    if (!stay) next(d);
    await refresh(true);
    if (done) say(done, true);
  });
  const cancel = make("button", { type: "button" }, "Cancel", cap("Esc"));
  cancel.onclick = () => { draft = null; render(true); };
  box.onkeydown = (e) => {
    if (e.key === "Escape") cancel.click();
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); save.click(); }
  };
  return make("div", { className: "editor" }, make("label", { htmlFor: "box", textContent: mode.label }), box,
    make("p", { className: "hint", textContent: mode.hint }), make("div", { className: "row" }, save, cancel));
}

function ownership(d) {
  if (!own.has(d.id)) own.set(d.id, "");
  if (d.threads.length === 1) {
    const box = make("input", { type: "checkbox", checked: own.get(d.id) !== "" });
    box.onchange = () => own.set(d.id, box.checked ? d.threads[0].id : "");
    key("R", "Let this thread answer the replies", () => box.click());
    return make("label", { className: "own" }, box, make("span", {}, "Let this thread answer the replies", cap("R"),
      make("small", { textContent: `As ${d.sender}, on this topic only, without asking you each time. Otherwise ${d.sender} answers.` })));
  }
  const pick = make("select", { id: "own" }, make("option", { value: "", textContent: d.sender }),
    ...d.threads.map((t) => make("option", { value: t.id, textContent: title(t) })));
  pick.value = own.get(d.id);
  pick.onchange = () => own.set(d.id, pick.value);
  key("R", "Choose who answers the replies", () => pick.focus());
  return make("div", { className: "own-pick" }, make("label", { htmlFor: "own" }, "Who answers the replies", cap("R")), pick);
}

async function approve(d, button) {
  await during(button, "Waiting for passkey…", async () => {
    const asking = await call("/api/approve/begin", { id: d.id, rev: d.rev, hash: d.hash, own: own.get(d.id) || "", seen: d.said?.at(-1)?.id || "" });
    const credential = await passkey(asking.options);
    button.textContent = "Sending…";
    let sent;
    try { sent = await call("/api/approve/finish", { ticket: asking.ticket, credential }); } finally { next(d); await refresh(true); }
    if (sent.warning) say(sent.warning); else say(`Sent to ${d.to.name}.`, true);
  });
}

// ---- the main pane: one message ----

const status = {
  needs: (d) => (fresh(d) ? "New version" : "Needs you"),
  changing: () => "Being changed", held: () => "On hold",
  sent: (d) => "Sent " + clock(d.decided), closed: (d) => ended[d.state] || d.state,
};

function message(d) {
  const node = make("article", { id: "message", className: d.group });
  const open = make("div", { className: "row links" });
  if (d.chat) open.append(away("O", "Open chat", d.chat));
  if (/^https:\/\//.test(d.threads[0].url || "")) open.append(away("T", "Open thread", d.threads[0].url));
  node.append(make("header", {}, ...[icon(d), make("div", { className: "name" }, make("p", { className: "facts", textContent: `${d.app} · ${d.kind}` }), make("h2", { textContent: d.to.name }), recipients(d)),
    d.group === "needs" && !fresh(d) ? null : make("span", { className: "pill " + d.group, textContent: status[d.group](d) })].filter(Boolean)));
  node.append(make("p", { className: "why", textContent: d.why }));
  if (d.group === "needs" && d.due) node.append(make("p", { className: "due", textContent: `Should be out by ${clock(d.due)}` }));

  if (d.group === "changing") {
    const last = d.feedback.at(-1);
    node.append(make("section", { className: "waiting" }, make("strong", { textContent: last?.taken ? "The thread is writing a new version" : "Your feedback has not reached the thread yet" }),
      make("p", {}, `You wrote: “${last?.text || ""}”`),
      make("small", { textContent: last?.taken ? `Delivered ${clock(last.taken)}. It comes back to “Needs you” by itself.` : `${d.threads[0].machine} may be asleep or offline. It goes out when it is back.` })));
  } else if (d.group === "held") {
    node.append(d.until ? make("div", { className: "waiting" }, make("strong", { textContent: "Can’t be sent until: " }), d.until, make("small", { textContent: "Only you can take it off hold. A new version stays on hold too." }))
      : make("p", { className: "waiting", textContent: "You put this aside. It can’t be sent until you take it off hold." }));
  } else if (d.note) node.append(make("p", { className: "waiting", textContent: (d.state === "rejected" ? "Your reason: " : "") + d.note }));

  if (d.stale) node.append(make("p", { className: "stale", textContent: d.stale + ". Check that the message still fits." }));

  if (draft?.id === d.id && draft.mode === "edit") { node.append(editor(d)); return node; }

  if (fresh(d)) {
    const change = changes(d);
    const line = make("div", { className: "changed" }, make("p", {}, make("strong", { textContent: "What changed: " }), d.changed || change.line));
    line.firstChild.append(d.changed ? ` (${change.line.toLowerCase()})` : "");
    line.append(action("D", compare ? "Hide the earlier version" : "Compare with the earlier version", () => { compare = !compare; render(true); }, "plain"));
    if (d.feedback?.length) line.firstChild.after(make("small", { textContent: `You had asked: “${d.feedback.at(-1).text}”` }));
    node.append(line);
    if (compare) node.append(change.sides());
  }

  if (d.said?.length) node.append(conversation(d)); else node.append(make("p", { className: "reply" }, ...(d.reply ? [make("strong", { textContent: `Reply in the thread under ${d.reply.from}: ` }), d.reply.text] : ["New message, not a reply"])));
  const lines = d.lines.map((line) => make("p", {}, ...line.map((s) => segment(s.image ? { ...s, name: d.images?.find((i) => i.sha256 === s.image)?.name || "Picture" } : s))));
  node.append(make("div", { className: "bubble" }, make("p", { className: "from" }, make("strong", { textContent: d.sender }), " Bot"), ...lines));
  for (const w of d.warnings || []) node.append(make("p", { className: "warn", textContent: w }));
  const by = make("p", { className: "meta" }, `Goes out as ${d.sender}. From the T3 thread `);
  d.threads.forEach((t, i) => by.append(i ? ", " : "", threadLink(t)));
  by.append(d.threads[0].machine ? ` on ${d.threads[0].machine}, ` : ", ", `${age(d.updated) === "now" ? "just now" : age(d.updated) + " ago"}.`, d.edited ? " You edited this." : "", d.group === "needs" ? ` Expires ${clock(d.expires)}.` : "");
  node.append(by);

  const bar = make("div", { className: "bar" });
  if (draft?.id === d.id) { node.append(editor(d)); return node; }
  if (d.group === "needs") {
    node.append(ownership(d));
    bar.append(action("A", "Approve and send", (b) => approve(d, b), "primary"),
      make("div", { className: "row" }, action("C", "Ask for changes", begin(d, "feedback")), action("E", "Edit", begin(d, "edit")),
        action("X", "Reject", begin(d, "reject")), action("H", "Hold", (b) => hold(d, b, true))));
  } else if (d.group === "changing") {
    bar.append(make("div", { className: "row" }, action("C", "Add feedback", begin(d, "feedback")), action("X", "Reject", begin(d, "reject"))));
  } else if (d.group === "held") {
    bar.append(action("H", "Take off hold", (b) => hold(d, b, false), "primary"), make("div", { className: "row" }, action("X", "Reject", begin(d, "reject"))));
  }
  if (d.group === "needs") {
    const alike = items.get("needs").filter((o) => o.to.id === d.to.id && !o.merged);
    if (alike.length > 1 && !d.merged) open.append(action("M", `Combine the ${alike.length} for this chat`, (b) => during(b, "Combining…", async () => {
      const made = await call("/api/merge", { drafts: alike.map((o) => ({ id: o.id, rev: o.rev })) });
      choose(made.id);
      await refresh(true);
    })));
    if (d.merged) open.append(action("U", "Separate them again", (b) => during(b, "Separating…", async () => { await call("/api/split", { id: d.id, rev: d.rev }); await refresh(true); })));
  }
  if (open.childNodes.length) node.append(open);
  if (bar.childNodes.length) node.append(bar);
  return node;
}

// What stands above the message in the chat, so the reader sees what it answers.
let whole = "";
function conversation(d) {
  const all = d.said, few = whole === d.id ? all : all.slice(-Math.max(3, d.newer || 0));
  const box = make("section", { className: "said" });
  if (few.length < all.length) {
    const more = make("button", { type: "button", className: "plain", textContent: `Show ${all.length - few.length} earlier` });
    more.onclick = () => { whole = d.id; render(true); };
    box.append(more);
  }
  const from = all.length - (d.newer || 0);
  few.forEach((m) => {
    if (d.newer && m === all[from]) box.append(make("p", { className: "since", textContent: "Written after this draft" }));
    box.append(make("div", {}, make("p", { className: "from" }, make("strong", { textContent: m.from }), " " + clock(m.at)), make("p", { textContent: m.text || "(no text)" })));
  });
  return box;
}

const hold = (d, button, on) => during(button, on ? "Putting aside…" : "Taking back…", async () => {
  await call("/api/hold", { id: d.id, rev: d.rev, hold: on });
  if (on) next(d);
  await refresh(true);
  say(on ? "On hold. The thread is told." : "Back in “Needs you”.", true);
});

// ---- the list ----

const listed = (key) => items.get(key).filter((d) => !app || d.app === app);
// Swiping and the arrow keys go through everything that is not decided, or through the past group on the page.
function order() {
  const d = find(chosen);
  return d && !OPEN.includes(d.group) ? items.get(d.group) : OPEN.flatMap(listed);
}
const find = (id) => GROUPS.flatMap((g) => items.get(g.key)).find((d) => d.id === id);

function choose(id) {
  if (id !== chosen) { draft = null; compare = false; }
  chosen = id;
  history.replaceState(null, "", id ? "#" + id : location.pathname);
  document.body.classList.remove("listing");
}
// After a decision: the message below in the same group, or the one above.
function next(d) {
  const rest = listed("needs"), i = rest.findIndex((o) => o.id === d.id);
  choose((rest[i + 1] || rest[i - 1] || {}).id || "");
}
function step(by) {
  const all = order(), i = all.findIndex((d) => d.id === chosen);
  const to = all[i < 0 ? 0 : Math.min(all.length - 1, Math.max(0, i + by))];
  if (to && to.id !== chosen) { choose(to.id); render(true); scrollTo({ top: 0 }); arrive(by); $("side").querySelector("[aria-current]")?.scrollIntoView({ block: "nearest" }); }
}

function row(d, i, list) {
  const past = !!d.decided, more = !past && list[i - 1]?.to.id === d.to.id;
  const node = make("button", { type: "button", className: `item ${d.group}${fresh(d) ? " fresh" : ""}${more ? " more" : ""}` }, icon(d), make("span", { className: "lines" },
    make("span", { className: "top" }, make("strong", { textContent: d.to.name }), make("time", { textContent: age(past ? d.decided : d.updated) })),
    make("span", { className: "purpose", textContent: d.why }),
    make("span", { className: "thread" }, make("i", { className: "dot", ariaHidden: "true" }),
      [d.stale && "Check again", fresh(d) && "New version", d.group === "needs" && d.due && "By " + clock(d.due), d.group === "closed" && ended[d.state], title(d.threads[0])].filter(Boolean).join(" · "))));
  if (d.id === chosen) node.setAttribute("aria-current", "true");
  node.onclick = () => { if (busy) return; choose(d.id); render(true); scrollTo({ top: 0 }); };
  return node;
}

function sidebar() {
  $("tabs").replaceChildren(...GROUPS.map((g) => {
    const tab = make("button", { type: "button", className: g.key }, make("i", { className: "dot", ariaHidden: "true" }), g.name, make("b", { textContent: listed(g.key).length }));
    tab.setAttribute("aria-pressed", String(document.body.classList.contains("listing") && group === g.key));
    tab.onclick = () => {
      const close = document.body.classList.contains("listing") && group === g.key;
      group = g.key;
      unfolded.add(g.key);
      document.body.classList.toggle("listing", !close);
      sidebar();
    };
    return tab;
  }));
  const top = $("side").scrollTop;
  const apps = [...new Set(OPEN.flatMap((k) => items.get(k)).map((d) => d.app))].sort();
  const filter = apps.length > 1 ? [make("div", { className: "apps" }, ...["", ...apps].map((name) => {
    const chip = make("button", { type: "button", textContent: name || "All apps" });
    chip.setAttribute("aria-pressed", String(app === name));
    chip.onclick = () => { app = name; if (!order().some((d) => d.id === chosen)) choose(listed("needs")[0]?.id || order()[0]?.id || ""); const open = group; render(true); group = open; sidebar(); };
    return chip;
  }))] : [];
  $("side").replaceChildren(...filter, ...GROUPS.map((g) => {
    const list = listed(g.key), many = !g.past && new Set(list.map((d) => d.app)).size > 1;
    const fold = make("details", { open: unfolded.has(g.key), className: `group ${g.key}${group === g.key ? " picked" : ""}` },
      make("summary", {}, make("i", { className: "dot", ariaHidden: "true" }), g.name, make("b", { textContent: list.length })),
      ...(list.length ? list.flatMap((d, i) => [many && d.app !== list[i - 1]?.app ? make("h3", { textContent: d.app }) : "", row(d, i, list)]).filter(Boolean) : [make("p", { className: "none", textContent: g.empty })]));
    fold.ontoggle = () => { if (fold.open) unfolded.add(g.key); else unfolded.delete(g.key); };
    return fold;
  }));
  const help = make("button", { type: "button", className: "plain help" }, "Keyboard shortcuts", cap("?"));
  help.onclick = shortcuts;
  $("side").append(help);
  $("side").scrollTop = top;
}

let looked = ""; // the message whose conversation was asked for last
function render(force) {
  const d = find(chosen);
  if (d) group = d.group;
  sidebar();
  const now = JSON.stringify([d, chosen]);
  if (!force && now === drawn) return; // never redrawn under his fingers
  drawn = now;
  keys = new Map([["→", { label: "Next message (also J)", run: () => step(1) }], ["←", { label: "Previous message (also K)", run: () => step(-1) }], ["?", { label: "Show the shortcuts", run: shortcuts }]]);
  const need = items.get("needs").length;
  document.title = need ? `(${need}) Messages to approve` : "Messages to approve";
  if (d) {
    $("main").replaceChildren(pager(d), message(d));
    if (!d.decided && looked !== d.id) { looked = d.id; call("/api/look", { id: d.id, rev: d.rev }).catch(() => {}); }
    return; }
  $("main").replaceChildren(make("div", { className: "blank" }, make("h2", { textContent: need ? "Choose a message" : "You’re done" }), make("p", { textContent: need ? "" : GROUPS[0].empty })));
}

// ---- swiping ----

const calm = matchMedia("(prefers-reduced-motion: reduce)");
function arrive(by) {
  if (!calm.matches) $("message")?.animate([{ transform: `translateX(${by * 60}px)`, opacity: 0.3 }, { transform: "none", opacity: 1 }], { duration: 170, easing: "ease-out" });
}
let touch = null; // {x, y, by, card, dx}
$("main").addEventListener("touchstart", (e) => {
  touch = null;
  if (e.touches.length > 1 || draft || busy || visualViewport?.scale > 1.05 || e.target.closest("select, textarea, video")) return;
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

function pager(d) {
  const list = order(), i = list.indexOf(d);
  const go = (k, label, sign, by) => {
    const b = make("button", { type: "button", ariaLabel: label, disabled: !list[i + by] }, make("span", { className: "way", textContent: sign }), cap(k));
    b.onclick = () => step(by);
    return b;
  };
  return make("div", { className: "pager" }, make("span", { textContent: `${i + 1} of ${list.length}${app ? " in " + app : ""} · ${GROUPS.find((g) => g.key === d.group).name}` }), go("←", "Previous message", "‹", -1), go("→", "Next message", "›", 1));
}

function shortcuts() {
  const close = make("button", { type: "button", className: "primary", textContent: "Close" });
  dialog(make("dialog", { className: "keys" }, make("h2", { textContent: "Keyboard shortcuts" }),
    make("dl", {}, ...[...keys].flatMap(([k, { label }]) => [make("dt", {}, cap(k)), make("dd", { textContent: label })])), close), close);
}

addEventListener("keydown", (e) => {
  if (e.metaKey || e.ctrlKey || e.altKey || e.repeat || busy || $("app").hidden || draft || document.querySelector("dialog[open]")) return;
  if (e.target.closest?.("textarea, select, input:not([type=checkbox])")) return;
  const k = { ArrowRight: "→", ArrowLeft: "←", J: "→", K: "←" }[e.key.length > 1 ? e.key : e.key.toUpperCase()] || e.key.toUpperCase();
  const found = keys.get(k);
  if (found) { e.preventDefault(); found.run(); }
});

// ---- loading ----

// By app, then by chat. What is due first leads, and brings its chat and its app along.
const soonest = (d) => (d.due ? new Date(d.due).getTime() : 9e15 + new Date(d.updated).getTime());
function arrange(list) {
  const first = (key) => list.reduce((m, d) => m.set(key(d), Math.min(m.get(key(d)) ?? Infinity, soonest(d))), new Map());
  const chat = (d) => d.app + d.to.id, apps = first((d) => d.app), chats = first(chat);
  return list.sort((a, b) => apps.get(a.app) - apps.get(b.app) || (a.app < b.app ? -1 : a.app > b.app ? 1 : 0)
    || chats.get(chat(a)) - chats.get(chat(b)) || (a.to.id < b.to.id ? -1 : a.to.id > b.to.id ? 1 : soonest(a) - soonest(b)));
}
async function refresh(force) { take(await call("/api/drafts"), force); }
function take(answer, force) {
  version = answer.version;
  $("gate").hidden = true;
  $("app").hidden = false;
  const now = JSON.stringify(answer);
  if (!force && now === shown) return;
  shown = now;
  const before = find(chosen);
  items = new Map(GROUPS.map((g) => [g.key, []]));
  for (const d of answer.drafts) { d.group = d.changes ? "changing" : d.held ? "held" : "needs"; items.get(d.group).push(d); }
  for (const d of answer.decided) { d.group = d.state === "sent" ? "sent" : "closed"; items.get(d.group).push(d); }
  for (const k of OPEN) items.set(k, arrange(items.get(k)));
  if (app && !answer.drafts.some((d) => d.app === app)) app = "";
  if (chosen && !find(chosen)) {
    if (!before) say("The message you opened is not here any more.");
    choose("");
  }
  if (!chosen) choose(listed("needs")[0]?.id || "");
  if (draft && find(draft.id)) sidebar(); else { draft = null; render(force); }
}
addEventListener("hashchange", () => { chosen = location.hash.slice(1); draft = null; if (!$("app").hidden) refresh(true).catch(() => {}); });

// The server answers as soon as anything changes, so the page is never behind.
const pause = (ms) => new Promise((done) => setTimeout(done, ms));
let line; // the open question; a page nobody looks at asks nothing
async function follow() {
  for (;;) {
    if (document.hidden || $("app").hidden || busy) { await pause(400); continue; }
    line = new AbortController();
    try {
      const answer = await call("/api/drafts?after=" + version, undefined, AbortSignal.any([line.signal, AbortSignal.timeout(40000)]));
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
setInterval(() => { if (!document.hidden && !$("app").hidden && !draft) sidebar(); }, 60000); // the ages
refresh(true).catch((error) => { if ($("gate").hidden) say(error.message); }).finally(follow);
