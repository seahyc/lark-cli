"use strict";
const VERSION = "PAGE_VERSION";
const $ = (id) => document.getElementById(id);
function make(tag, props, ...children) {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children.filter(Boolean));
  return node;
}

// "stuck" and "scheduled" are extra groups: drop a line here to drop one.
const GROUPS = [
  { key: "you", name: "Waiting on you", open: true },
  { key: "agent", name: "Waiting on agents", open: true, byThread: true },
  { key: "others", name: "Waiting on others", open: true },
  { key: "stuck", name: "Stuck: no next step", open: true },
  { key: "scheduled", name: "Scheduled for a date", byThread: true },
  { key: "done", name: "Done, last 3 days" },
];
let board = { items: [], machines: [] }, drafts = [], sought = "";
const open = new Map(GROUPS.map((g) => [g.key, Boolean(g.open)]));

async function get(path) {
  const response = await fetch(path, { headers: { "X-Page": VERSION } });
  if (response.status === 401) { location.assign("/?to=board"); await new Promise(() => {}); }
  if (response.status === 412) { location.reload(); await new Promise(() => {}); }
  const answer = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(answer.error || "The server didn’t answer.");
  return answer;
}

// What waits on the approval page itself, which the page knows exactly.
function fromDrafts(answer) {
  const item = (d, g, who, extra) => {
    const t = (d.threads || [])[0];
    return { g, k: "d" + d.id, line: `${d.to.name}: ${d.question ? d.title || d.why : d.vault ? d.vault.reason || d.why : d.why}`.replace(/\[([^\]]+)\]\(t3-thread:[^)\s]+\)/g, "$1"), who, url: "/#" + d.id,
      thread: t ? { name: t.title, url: t.url } : null, since: d.updated, ...extra };
  };
  return [
    ...answer.drafts.map((d) => d.scheduled ? item(d, "scheduled", "Approved, sends by itself", { due: d.send_at })
      : d.changes ? item(d, "agent", "Writing a new version" + (d.check_at ? ", check " + date(d.check_at) : ""))
      : d.held ? item(d, "others", "On hold" + (d.until ? " until " + d.until : "") + (d.check_at ? ", check " + date(d.check_at) : ""), { channel: d.app })
      : item(d, "you", d.vault ? "Vault approval" : d.stuck ? "Stuck: your choice" : d.question ? "Question for you" : "Message to approve", { due: d.due })),
    ...answer.decided.slice(0, 20).map((d) => item(d, "done", d.state === "sent" ? "Sent" : "Settled", { at: d.decided })),
  ];
}

const span = (ms) => ms < 36e5 ? `${Math.max(1, Math.round(ms / 6e4))} min` : ms < 48 * 36e5 ? `${Math.round(ms / 36e5)} h` : `${Math.round(ms / 864e5)} days`;
const date = (t) => new Date(t).toLocaleString("en-SG", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", hour12: false });
function timing(i) {
  if (i.due) {
    const late = new Date(i.due) < Date.now() && i.g !== "done";
    return make("span", { className: late ? "late" : "", textContent: `${late ? "was due" : "due"} ${date(i.due)}` });
  }
  if (i.at) return make("span", { textContent: `${span(Date.now() - new Date(i.at))} ago` });
  return i.since ? make("span", { textContent: `for ${span(Date.now() - new Date(i.since))}` }) : null;
}
const external = (href, text) => make("a", { href, textContent: text, ...(href.startsWith("/") ? {} : { target: "_blank", rel: "noreferrer" }) });
function who(thread) {
  const tail = [thread.id, thread.machine].filter(Boolean).join(" · ");
  return [thread.url ? external(thread.url, thread.name || "Thread") : make("span", { textContent: thread.name || "Thread" }), tail ? make("span", { title: thread.full || "", textContent: ` (${tail})` }) : null];
}
function row(i, group) {
  const meta = make("p", { className: "meta" });
  const facts = [
    i.who && make("span", { textContent: i.who }),
    i.channel && make("span", { textContent: "via " + i.channel }),
    timing(i),
    i.every && make("span", { textContent: i.every }),
    i.thread && !group.byThread && make("span", {}, ...who(i.thread).filter(Boolean)),
    i.url && external(i.url, "Open"),
  ].filter(Boolean);
  facts.forEach((f, n) => meta.append(n ? " · " : "", f));
  return make("li", {}, make("p", { textContent: i.line }), meta);
}

function body(items, group) {
  if (!items.length) return [make("p", { className: "none", textContent: sought ? "Nothing matches." : "Nothing here." })];
  if (!group.byThread) return [make("ul", {}, ...items.map((i) => row(i, group)))];
  const threads = new Map();
  for (const i of items) {
    const key = i.thread?.full || i.thread?.url || i.thread?.name || "";
    if (!threads.has(key)) threads.set(key, []);
    threads.get(key).push(i);
  }
  return [...threads.values()].flatMap((list) => {
    const t = list[0].thread || { name: "No thread" };
    const [name, tail] = who(t);
    return [make("h3", {}, name, tail && make("small", {}, tail)), make("ul", {}, ...list.map((i) => row(i, group)))];
  });
}

function draw() {
  const all = [...drafts, ...board.items].filter((i) => !sought || JSON.stringify([i.line, i.who, i.thread, i.channel, i.machine]).toLowerCase().includes(sought));
  const of = (key) => all.filter((i) => i.g === key);
  $("counts").replaceChildren(...GROUPS.map((g) => {
    const a = make("a", { href: "#" + g.key }, g.name, make("b", { textContent: of(g.key).length }));
    a.onclick = () => { open.set(g.key, true); $(g.key).open = true; };
    return a;
  }));
  $("groups").replaceChildren(...GROUPS.map((g) => {
    const items = of(g.key);
    const node = make("details", { id: g.key, className: g.key, open: Boolean(sought && items.length) || open.get(g.key) },
      make("summary", {}, make("span", { textContent: g.name }), make("span", { textContent: items.length })), ...body(items, g));
    node.ontoggle = () => { if (!sought) open.set(g.key, node.open); };
    return node;
  }));
  freshness();
}

// Old news must never look current.
let failed = "";
function freshness() {
  const fresh = $("fresh"), age = board.at ? Date.now() - new Date(board.at) : Infinity, old = age > 15 * 6e4;
  const missing = board.machines.filter((m) => !m.ok).map((m) => m.name);
  fresh.className = old || missing.length || failed ? "bad" : "";
  const read = !board.at ? "No machine has sent the board yet."
    : old ? `OUT OF DATE: last read ${span(age)} ago.` : `Read ${span(age)} ago.`;
  fresh.textContent = [failed, read, missing.length ? "Could not read: " + missing.join(", ") + "." : ""].filter(Boolean).join(" ");
}

async function load() {
  // Each on its own: a board that can't be read doesn't hide what waits on the page.
  const [a, b] = await Promise.allSettled([get("/api/board"), get("/api/drafts")]);
  if (a.status === "fulfilled") board = a.value;
  if (b.status === "fulfilled") drafts = fromDrafts(b.value);
  failed = [a, b].filter((r) => r.status === "rejected").map((r) => "Couldn’t refresh: " + r.reason.message)[0] || "";
  draw();
}
$("seek").oninput = () => { sought = $("seek").value.trim().toLowerCase(); draw(); };
addEventListener("visibilitychange", () => { if (!document.hidden) load(); });
setInterval(() => { if (!document.hidden) load(); }, 60000);
setInterval(freshness, 30000);
load();
