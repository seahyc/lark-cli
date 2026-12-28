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
let drafts = [];
let open = null; // {id, mode: "edit" | "feedback" | "reject", text}: the card being worked on keeps what was typed
const own = new Map(); // draft id -> the thread that may handle the replies ("" for Chris)
let shown = "";
let wanted = location.hash.slice(1); // the draft this address is for

async function call(path, body) {
  const response = await fetch(path, body === undefined ? { headers: { "X-Page": VERSION } } : {
    method: "POST", headers: { "Content-Type": "application/json", "X-Page": VERSION }, body: JSON.stringify(body),
  });
  const answer = await response.json().catch(() => ({}));
  // An older page may not show everything a message has, so it is never left open.
  if (response.status === 412 && !open?.text && Date.now() - (sessionStorage.reloaded || 0) > 10000) {
    sessionStorage.reloaded = Date.now();
    location.reload();
    await new Promise(() => {});
  }
  if (response.status === 401) { gate(); throw new Error(answer.error || "Sign in again."); }
  if (!response.ok) throw new Error(answer.error || "The server did not answer. Try again.");
  return answer;
}

function say(message) {
  $("notice").textContent = message;
  $("notice").hidden = !message;
}

async function passkey(options) {
  if (!window.PublicKeyCredential) throw new Error("This browser cannot use your passkey. Open the page in Safari.");
  const got = await navigator.credentials.get({ publicKey: {
    ...options, challenge: bytes(options.challenge),
    allowCredentials: options.allowCredentials.map((c) => ({ ...c, id: bytes(c.id) })),
  } });
  return {
    id: got.id, client_data: text64(got.response.clientDataJSON),
    auth_data: text64(got.response.authenticatorData), signature: text64(got.response.signature),
  };
}

// Buttons say what they do while they do it, and nothing can be tapped twice.
async function during(button, label, work) {
  const before = button.textContent;
  button.disabled = true;
  button.textContent = label;
  say("");
  try { await work(); } catch (error) {
    say(error.name === "NotAllowedError" ? "The passkey was not confirmed. Nothing was sent." : error.message);
    scrollTo({ top: 0 });
  }
  button.disabled = false;
  button.textContent = before;
}

function gate() {
  drafts = [];
  shown = "";
  $("list").replaceChildren();
  $("done").hidden = true;
  $("count").textContent = "";
  $("gate").hidden = false;
  $("gate-help").hidden = !!window.PublicKeyCredential;
  $("sign-in").hidden = !window.PublicKeyCredential;
  $("safari").href = "x-safari-" + location.href;
}

const when = (iso) => new Date(iso).toLocaleString([], { weekday: "short", hour: "numeric", minute: "2-digit" });

function segment(s) {
  if (s.image) {
    const picture = make("img", { src: "/api/images/" + s.image, alt: s.name });
    const node = make("button", { type: "button", className: "picture" }, picture, make("small", { textContent: `${s.name} · tap to enlarge` }));
    node.onclick = () => enlarge(picture);
    picture.onerror = () => {
      node.replaceWith(make("span", { className: "warn", textContent: `${s.name} could not be shown. Reload the page before you approve this.` }));
    };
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

// A picture over the whole screen: high enough to read, moved by scrolling. A tap on it shows all of it, or its real size.
function enlarge(picture) {
  const big = make("img", { src: picture.src, alt: picture.alt });
  const close = make("button", { type: "button", className: "primary", textContent: "Close" });
  const box = make("dialog", { className: "viewer" }, make("div", { className: "scroll" }, big), close);
  big.onclick = () => box.classList.toggle("whole");
  close.onclick = () => box.close();
  box.onclose = () => box.remove();
  document.body.append(box);
  box.showModal();
}

function threadLink(t) {
  const name = t.title || "Untitled thread";
  if (!/^https:\/\//.test(t.url || "")) return make("span", { textContent: name });
  return make("a", { textContent: name, href: t.url, target: "_blank", rel: "noreferrer" });
}

function recipients(d) {
  const t = d.to;
  if (t.direct) return make("p", { className: "facts", textContent: "Your own chat with " + d.sender });
  if (t.new) return make("p", { className: "facts", textContent: `There is no private group with them yet. Approving creates this one and sends the message there. In it: ${t.people.join(", ")} and ${d.sender}.` });
  const people = t.people.slice(0, 8), rest = t.people.slice(8);
  const box = make("div", { className: "facts" }, `${t.members} ${t.members === 1 ? "person" : "people"} will see it: ${people.join(", ")}`);
  if (rest.length) box.append(make("details", {}, make("summary", { textContent: `Show the other ${t.members - people.length}` }), rest.join(", ")));
  return box;
}

// Words added and taken out since the text the feedback was about.
function difference(before, after) {
  const a = before.split(/(\s+)/), b = after.split(/(\s+)/);
  if (a.length * b.length > 4e6) return [{ text: after }];
  const common = Array.from({ length: a.length + 1 }, () => new Uint16Array(b.length + 1));
  for (let i = a.length - 1; i >= 0; i--) for (let j = b.length - 1; j >= 0; j--)
    common[i][j] = a[i] === b[j] ? common[i + 1][j + 1] + 1 : Math.max(common[i + 1][j], common[i][j + 1]);
  const out = [];
  const add = (kind, text) => { if (out.at(-1)?.kind === kind) out.at(-1).text += text; else out.push({ kind, text }); };
  let i = 0, j = 0;
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) { add("", a[i++]); j++; }
    else if (j === b.length || (i < a.length && common[i + 1][j] >= common[i][j + 1])) add("del", a[i++]);
    else add("ins", b[j++]);
  }
  return out;
}

function history(d) {
  const nodes = (d.feedback || []).map((f) => make("p", { className: "said" }, make("strong", { textContent: "You wrote: " }), f.text,
    d.changes ? make("small", { textContent: f.taken ? `Delivered ${when(f.taken)}. The thread is on it.`
      : `Not delivered yet. ${d.threads[0].machine} may be asleep or offline. It goes out when it is back.` }) : ""));
  if (!d.changes && d.before) nodes.push(make("details", { className: "changed", open: true }, make("summary", { textContent: "What changed" }),
    make("p", {}, ...difference(d.before, d.text).map((c) => (c.kind ? make(c.kind, { textContent: c.text }) : c.text)))));
  return nodes;
}

function ownership(d) {
  if (!own.has(d.id)) own.set(d.id, "");
  if (d.threads.length === 1) {
    const box = make("input", { type: "checkbox", checked: own.get(d.id) !== "" });
    box.onchange = () => own.set(d.id, box.checked ? d.threads[0].id : "");
    return make("label", { className: "own" }, box, make("span", {}, "Let this thread answer the replies",
      make("small", { textContent: `It answers as ${d.sender}, on this topic only, without asking you each time. If you leave this off, ${d.sender} answers.` })));
  }
  const pick = make("select", { id: "own-" + d.id }, make("option", { value: "", textContent: "Chris" }),
    ...d.threads.map((t) => make("option", { value: t.id, textContent: t.title || "Untitled thread" })));
  pick.value = own.get(d.id);
  pick.onchange = () => own.set(d.id, pick.value);
  return make("div", { className: "why" }, make("label", { className: "field", htmlFor: pick.id, textContent: "Who answers the replies" }), pick,
    make("p", { className: "hint", textContent: `A thread answers as ${d.sender}, on this topic only, without asking you each time.` }));
}

const modes = {
  edit: { path: "/api/edit", field: "text", label: "Message", go: "Save and preview", busy: "Saving…",
    hint: "You can use **bold**, [text](link) and @{Full Name}. Move [Picture 1] to move that picture, or delete it to leave it out. Nothing is sent until you approve." },
  feedback: { path: "/api/feedback", field: "text", label: "Feedback for the thread", go: "Send feedback", busy: "Sending…",
    hint: "The thread gets your words and writes a new version. This one can’t be sent." },
  reject: { path: "/api/reject", field: "note", label: "Why not? (optional)", go: "Reject", busy: "Rejecting…",
    hint: "The message won’t be sent. The thread is told, with your reason." },
};

function editor(d) {
  const mode = modes[open.mode];
  const box = make("textarea", { id: "box-" + d.id, value: open.text, className: open.mode === "edit" ? "tall" : "" });
  box.oninput = () => { open.text = box.value; };
  const save = make("button", { type: "button", className: "primary", textContent: mode.go });
  save.onclick = () => during(save, mode.busy, async () => {
    await call(mode.path, { id: d.id, rev: d.rev, [mode.field]: open.text });
    open = null;
    await refresh(true);
  });
  const cancel = make("button", { type: "button", textContent: "Cancel" });
  cancel.onclick = () => { open = null; render(); };
  return make("div", { className: "editor" }, make("label", { className: "field", htmlFor: box.id, textContent: mode.label }), box,
    make("p", { className: "hint", textContent: mode.hint }), make("div", { className: "actions" }, cancel, save));
}

function opener(d, mode, label) {
  const button = make("button", { type: "button", textContent: label });
  button.onclick = () => { open = { id: d.id, mode, text: mode === "edit" ? d.text : "" }; render(); $("box-" + d.id).focus(); };
  return button;
}

function card(d) {
  const busy = open && open.id === d.id;
  const node = make("article", { id: d.id });
  node.append(make("h3", { className: "to", textContent: d.to.name }), recipients(d));
  node.append(make("div", { className: "why" }, d.why));
  if (busy && open.mode === "edit") { node.append(editor(d)); return node; }
  node.append(...history(d));
  node.append(d.reply ? make("p", { className: "reply" }, make("strong", { textContent: `Reply in the thread under ${d.reply.from}’s message: ` }), d.reply.text)
    : make("p", { className: "reply", textContent: "New message in the chat, not a reply" }));
  node.append(make("div", { className: "bubble" }, ...d.lines.map((line) => make("p", {}, ...line.map((s) => segment(s.image ? { ...s, name: d.images.find((i) => i.sha256 === s.image)?.name || "Picture" } : s))))));
  const by = make("p", { className: "meta" }, `Goes out as ${d.sender}, your bot. Written by `);
  d.threads.forEach((t, i) => by.append(i ? ", " : "", threadLink(t)));
  by.append(` on ${d.threads[0].machine}. Expires ${when(d.expires)}.`, d.edited ? " You edited this." : "");
  node.append(by);
  for (const w of d.warnings || []) node.append(make("p", { className: "warn", textContent: w }));
  if (busy) { node.append(editor(d)); return node; }
  if (d.changes) {
    node.append(make("p", { className: "why", textContent: "You asked for changes. It comes back here when the thread has a new version." }),
      make("div", { className: "actions even" }, opener(d, "reject", "Reject"), opener(d, "feedback", "Add feedback")));
    return node;
  }
  node.append(ownership(d));
  const send = make("button", { type: "button", className: "primary", textContent: "Approve and send" });
  send.onclick = () => during(send, "Waiting for passkey…", async () => {
    const asked = await call("/api/approve/begin", { id: d.id, rev: d.rev, hash: d.hash, own: own.get(d.id) || "" });
    const credential = await passkey(asked.options);
    send.textContent = "Sending…";
    try {
      const sent = await call("/api/approve/finish", { ticket: asked.ticket, credential });
      if (sent.warning) say(sent.warning);
    } finally { await refresh(true); }
  });
  node.append(send, make("div", { className: "actions even" }, opener(d, "feedback", "Feedback"), opener(d, "edit", "Edit"), opener(d, "reject", "Reject")));
  if (d.merged) {
    const split = make("button", { type: "button", className: "plain", textContent: "Separate them again" });
    split.onclick = () => during(split, "Separating…", async () => { await call("/api/split", { id: d.id, rev: d.rev }); await refresh(true); });
    node.append(split);
  }
  return node;
}

function render() {
  const groups = new Map();
  for (const d of drafts.filter((d) => !d.changes)) groups.set(d.to.id, [...(groups.get(d.to.id) || []), d]);
  const nodes = [];
  for (const group of groups.values()) {
    if (group.length > 1) {
      const merge = make("button", { type: "button", className: "plain", textContent: "Combine into one message" });
      merge.onclick = () => during(merge, "Combining…", async () => {
        const made = await call("/api/merge", { drafts: group.map((d) => ({ id: d.id, rev: d.rev })) });
        await refresh(true);
        document.getElementById(made.id)?.scrollIntoView({ block: "start" });
      });
      nodes.push(make("div", { className: "merge" }, make("p", { textContent: `${group[0].to.name} has ${group.length} messages waiting.` }), merge));
    }
    nodes.push(...group.map(card));
  }
  const back = drafts.filter((d) => d.changes);
  if (back.length) nodes.push(make("h2", { textContent: "Being changed" }), ...back.map(card));
  $("list").replaceChildren(...nodes);
  const count = drafts.length - back.length;
  $("count").textContent = count ? `${count} waiting for you` : "Nothing is waiting for you.";
  if (!wanted) return;
  const target = document.getElementById(wanted);
  if (!/^d-/.test(wanted) || !target) say("The message you opened is not waiting any more.");
  else { target.classList.add("wanted"); if (nodes[0] !== target) target.scrollIntoView({ block: "start" }); }
  wanted = "";
}

async function refresh(force) {
  const answer = await call("/api/drafts");
  $("gate").hidden = true;
  const now = JSON.stringify(answer);
  if (!force && (now === shown || open)) return; // never redraw under his fingers
  shown = now;
  drafts = answer.drafts;
  if (open && !drafts.some((d) => d.id === open.id)) open = null;
  render();
  $("done").hidden = !answer.decided.length;
  $("done-list").replaceChildren(...answer.decided.map((d) => make("li", { textContent: `${d.state} · ${d.to} · ${when(d.at)}${d.detail ? " · " + d.detail : ""}` })));
}

$("sign-in").onclick = () => during($("sign-in"), "Waiting for passkey…", async () => {
  const asked = await call("/api/login/begin", {});
  await call("/api/login/finish", { ticket: asked.ticket, credential: await passkey(asked.options) });
  await refresh(true);
});
addEventListener("hashchange", () => { wanted = location.hash.slice(1); if ($("gate").hidden) refresh(true).catch(() => {}); });
const look = () => { if (!document.hidden && $("gate").hidden && !document.querySelector("button:disabled")) refresh(false).catch(() => {}); };
setInterval(look, 10000);
document.addEventListener("visibilitychange", look);
refresh(true).catch((error) => { if ($("gate").hidden) say(error.message); });
