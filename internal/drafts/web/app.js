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
let items = new Map(GROUPS.map((g) => [g.key, []]));
let chosen = location.hash.slice(1); // the message in the main pane
let group = "needs"; // the group a phone lists
let draft = null; // {id, mode: "edit" | "feedback" | "reject", text}: what is being typed is never redrawn
let compare = false; // the earlier version is open
const own = new Map(); // draft id -> the thread that may answer the replies ("" for the bot)
const unfolded = new Set(["needs", "changing", "held"]);
let shown = "", drawn = "";

async function call(path, body) {
  const response = await fetch(path, body === undefined ? { headers: { "X-Page": VERSION } } : {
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
  return make("span", { className: "who", ariaHidden: "true" }, box, make("span", { className: "app-mark", textContent: "Lark" }));
}

function segment(s) {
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
    hint: "**bold**, [text](link) and @{Full Name} work. Move [Picture 1] to move that picture, or delete it to leave it out. Nothing is sent until you approve." },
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
    const asking = await call("/api/approve/begin", { id: d.id, rev: d.rev, hash: d.hash, own: own.get(d.id) || "" });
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
  node.append(make("header", {}, ...[icon(d), make("div", { className: "name" }, make("h2", { textContent: d.to.name }), recipients(d)),
    d.group === "needs" && !fresh(d) ? null : make("span", { className: "pill " + d.group, textContent: status[d.group](d) })].filter(Boolean)));
  node.append(make("p", { className: "why", textContent: d.why }));
  if (d.group === "needs" && d.due) node.append(make("p", { className: "due", textContent: `Should be out by ${clock(d.due)}` }));

  if (d.group === "changing") {
    const last = d.feedback.at(-1);
    node.append(make("section", { className: "waiting" }, make("strong", { textContent: last?.taken ? "The thread is writing a new version" : "Your feedback has not reached the thread yet" }),
      make("p", {}, `You wrote: “${last?.text || ""}”`),
      make("small", { textContent: last?.taken ? `Delivered ${clock(last.taken)}. It comes back to “Needs you” by itself.` : `${d.threads[0].machine} may be asleep or offline. It goes out when it is back.` })));
  } else if (d.group === "held") {
    node.append(make("p", { className: "waiting", textContent: "You put this aside. It can’t be sent until you take it off hold." }));
  } else if (d.note) node.append(make("p", { className: "waiting", textContent: (d.state === "rejected" ? "Your reason: " : "") + d.note }));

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

  node.append(make("p", { className: "reply" }, ...(d.reply ? [make("strong", { textContent: `Reply in the thread under ${d.reply.from}: ` }), d.reply.text] : ["New message, not a reply"])));
  const lines = d.lines.map((line) => make("p", {}, ...line.map((s) => segment(s.image ? { ...s, name: d.images?.find((i) => i.sha256 === s.image)?.name || "Picture" } : s))));
  node.append(make("div", { className: "bubble" }, make("p", { className: "from" }, make("strong", { textContent: d.sender }), " Bot"), ...lines));
  for (const w of d.warnings || []) node.append(make("p", { className: "warn", textContent: w }));
  const by = make("p", { className: "meta" }, `Goes out as ${d.sender}. Written by `);
  d.threads.forEach((t, i) => by.append(i ? ", " : "", threadLink(t)));
  by.append(` on ${d.threads[0].machine}, ${age(d.updated) === "now" ? "just now" : age(d.updated) + " ago"}.`, d.edited ? " You edited this." : "", d.group === "needs" ? ` Expires ${clock(d.expires)}.` : "");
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

const hold = (d, button, on) => during(button, on ? "Putting aside…" : "Taking back…", async () => {
  await call("/api/hold", { id: d.id, rev: d.rev, hold: on });
  if (on) next(d);
  await refresh(true);
  say(on ? "On hold. The thread is told." : "Back in “Needs you”.", true);
});

// ---- the list ----

const order = () => GROUPS.filter((g) => unfolded.has(g.key) || items.get(g.key).some((d) => d.id === chosen)).flatMap((g) => items.get(g.key));
const find = (id) => GROUPS.flatMap((g) => items.get(g.key)).find((d) => d.id === id);

function choose(id) {
  if (id !== chosen) { draft = null; compare = false; }
  chosen = id;
  history.replaceState(null, "", id ? "#" + id : location.pathname);
  document.body.classList.remove("listing");
}
// After a decision: the message below in the same group, or the one above.
function next(d) {
  const rest = items.get("needs"), i = rest.findIndex((o) => o.id === d.id);
  choose((rest[i + 1] || rest[i - 1] || {}).id || "");
}
function step(by) {
  const all = order(), i = all.findIndex((d) => d.id === chosen);
  const to = all[i < 0 ? 0 : Math.min(all.length - 1, Math.max(0, i + by))];
  if (to && to.id !== chosen) { choose(to.id); render(true); scrollTo({ top: 0 }); $("side").querySelector("[aria-current]")?.scrollIntoView({ block: "nearest" }); }
}

function row(d) {
  const past = !!d.decided;
  const node = make("button", { type: "button", className: `item ${d.group}${fresh(d) ? " fresh" : ""}` }, icon(d), make("span", { className: "lines" },
    make("span", { className: "top" }, make("strong", { textContent: d.to.name }), make("time", { textContent: age(past ? d.decided : d.updated) })),
    make("span", { className: "purpose", textContent: d.why }),
    make("span", { className: "thread" }, make("i", { className: "dot", ariaHidden: "true" }),
      [fresh(d) && "New version", d.group === "needs" && d.due && "By " + clock(d.due), d.group === "closed" && ended[d.state], title(d.threads[0])].filter(Boolean).join(" · "))));
  if (d.id === chosen) node.setAttribute("aria-current", "true");
  node.onclick = () => { if (busy) return; choose(d.id); render(true); scrollTo({ top: 0 }); };
  return node;
}

function sidebar() {
  $("tabs").replaceChildren(...GROUPS.map((g) => {
    const tab = make("button", { type: "button", className: g.key }, make("i", { className: "dot", ariaHidden: "true" }), g.name, make("b", { textContent: items.get(g.key).length }));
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
  $("side").replaceChildren(...GROUPS.map((g) => {
    const list = items.get(g.key);
    const fold = make("details", { open: unfolded.has(g.key), className: `group ${g.key}${group === g.key ? " picked" : ""}` },
      make("summary", {}, make("i", { className: "dot", ariaHidden: "true" }), g.name, make("b", { textContent: list.length })),
      ...(list.length ? list.map(row) : [make("p", { className: "none", textContent: g.empty })]));
    fold.ontoggle = () => { if (fold.open) unfolded.add(g.key); else unfolded.delete(g.key); };
    return fold;
  }));
  const help = make("button", { type: "button", className: "plain help" }, "Keyboard shortcuts", cap("?"));
  help.onclick = shortcuts;
  $("side").append(help);
  $("side").scrollTop = top;
}

function render(force) {
  const d = find(chosen);
  if (d) group = d.group;
  sidebar();
  const now = JSON.stringify([d, chosen]);
  if (!force && now === drawn) return; // never redrawn under his fingers
  drawn = now;
  keys = new Map([["J", { label: "Next message", run: () => step(1) }], ["K", { label: "Previous message", run: () => step(-1) }], ["?", { label: "Show the shortcuts", run: shortcuts }]]);
  const need = items.get("needs").length;
  document.title = need ? `(${need}) Messages to approve` : "Messages to approve";
  if (d) { $("main").replaceChildren(pager(d), message(d)); return; }
  $("main").replaceChildren(make("div", { className: "blank" }, make("h2", { textContent: need ? "Choose a message" : "You’re done" }), make("p", { textContent: need ? "" : GROUPS[0].empty })));
}

function pager(d) {
  const list = items.get(d.group), i = list.indexOf(d);
  const go = (k, label, sign, by) => {
    const b = make("button", { type: "button", ariaLabel: label, disabled: !list[i + by] }, sign, cap(k));
    b.onclick = () => step(by);
    return b;
  };
  return make("div", { className: "pager" }, make("span", { textContent: `${GROUPS.find((g) => g.key === d.group).name} · ${i + 1} of ${list.length}` }), go("K", "Previous message", "↑", -1), go("J", "Next message", "↓", 1));
}

function shortcuts() {
  const close = make("button", { type: "button", className: "primary", textContent: "Close" });
  dialog(make("dialog", { className: "keys" }, make("h2", { textContent: "Keyboard shortcuts" }),
    make("dl", {}, ...[...keys].flatMap(([k, { label }]) => [make("dt", {}, cap(k)), make("dd", { textContent: label })])), close), close);
}

addEventListener("keydown", (e) => {
  if (e.metaKey || e.ctrlKey || e.altKey || e.repeat || busy || $("app").hidden || draft || document.querySelector("dialog[open]")) return;
  if (e.target.closest?.("textarea, select, input:not([type=checkbox])")) return;
  const k = { ArrowDown: "J", ArrowUp: "K" }[e.key] || e.key.toUpperCase();
  if (k !== e.key.toUpperCase() && document.activeElement?.closest("#main")) return; // arrows scroll the message
  const found = keys.get(k);
  if (found) { e.preventDefault(); found.run(); }
});

// ---- loading ----

const soonest = (d) => (d.due ? new Date(d.due).getTime() : Infinity);
async function refresh(force) {
  const answer = await call("/api/drafts");
  $("gate").hidden = true;
  $("app").hidden = false;
  const now = JSON.stringify(answer);
  if (!force && now === shown) { if (!draft) sidebar(); return; }
  shown = now;
  const before = find(chosen);
  items = new Map(GROUPS.map((g) => [g.key, []]));
  for (const d of answer.drafts) { d.group = d.changes ? "changing" : d.held ? "held" : "needs"; items.get(d.group).push(d); }
  for (const d of answer.decided) { d.group = d.state === "sent" ? "sent" : "closed"; items.get(d.group).push(d); }
  for (const k of ["needs", "changing", "held"]) items.get(k).sort((a, b) => soonest(a) - soonest(b) || (a.to.name < b.to.name ? -1 : a.to.name > b.to.name ? 1 : new Date(a.updated) - new Date(b.updated)));
  if (chosen && !find(chosen)) {
    if (!before) say("The message you opened is not here any more.");
    choose("");
  }
  if (!chosen) choose(items.get("needs")[0]?.id || "");
  if (draft && find(draft.id)) sidebar(); else { draft = null; render(force); }
}
addEventListener("hashchange", () => { chosen = location.hash.slice(1); draft = null; if (!$("app").hidden) refresh(true).catch(() => {}); });
const look = () => { if (!document.hidden && !$("app").hidden && !busy) refresh(false).catch(() => {}); };
setInterval(look, 10000);
document.addEventListener("visibilitychange", look);
refresh(true).catch((error) => { if ($("gate").hidden) say(error.message); });
