package browser

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runChromeModule runs script in node, with the extension's module `name` imported as m.
func runChromeModule(t *testing.T, name, script string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	file, err := filepath.Abs(filepath.Join("..", "..", "integrations", "chrome", name))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--input-type=module", "-", file)
	cmd.Stdin = strings.NewReader(chromeStub + script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const chromeStub = `
import { pathToFileURL } from "node:url";
import assert from "node:assert/strict";
const event = { addListener() {}, removeListener() {} };
const answered = (result) => { const r = { result }; queueMicrotask(() => r.onsuccess?.()); return r; };
const store = { get: () => answered(), put: () => answered(), delete: () => answered(), getAllKeys: () => answered([]) };
globalThis.indexedDB = { open: () => answered({ transaction: () => ({ objectStore: () => store }) }) };
globalThis.chrome = { tabs: { onRemoved: event, onActivated: event }, windows: { onFocusChanged: event, getLastFocused: async () => ({}) }, runtime: { onStartup: event }, webNavigation: { onCommitted: event }, scripting: {} };
const m = await import(pathToFileURL(process.argv[2]).href);
`

// Reading a long page again after a step tells how much of it was left out, or the agent takes
// what the step did below the viewport for nothing done and does it twice; and a button fixed
// to the viewport, which comes last of all lines, does not hide that most of them were left
// out. 0.5.0 told nothing in both.
func TestLongPageTellsWhatIsLeftOut(t *testing.T) {
	runChromeModule(t, "listing.js", `
const lines = Array.from({ length: 400 }, (_, i) => ({ text: "row number " + i + " of the list", bottom: (i + 1) * 20, element: i % 2 === 0 }));
const how = { tabId: 1, document: "d", session: "s", maxChars: 12000, viewportHeight: 800 };
const first = m.listing(lines, how);
assert.equal(first.mode, "full");
assert.equal(first.above + first.below + first.text.split("\n").length, 400);
const again = m.listing([...lines, { text: "saved", bottom: 8020, element: false }], { ...how, changesOnly: true });
assert.deepEqual([again.mode, again.text, again.above, again.below], ["changes", "", 0, first.below + 1]);

const fixed = m.listing([...lines, { text: "[9] button \"Help\"", bottom: 780, element: true }], { ...how, session: "t" });
assert.deepEqual([fixed.above, fixed.below, fixed.belowElements], [0, first.below, first.belowElements]);
const scrolled = m.listing(lines.map((l) => ({ ...l, bottom: l.bottom - 4000 })), { ...how, session: "u" });
assert.ok(scrolled.above > 0 && scrolled.below > 0);
assert.equal(scrolled.above + scrolled.below + scrolled.text.split("\n").length, 400);
const long = Array.from({ length: 60 }, (_, i) => ({ text: ("passage " + i + " ").repeat(60), bottom: (i + 1) * 100, element: false }));
m.listing(long, { ...how, session: "w" });
assert.equal(m.listing(long, { ...how, session: "w", changesOnly: true }).gone, 0, "a passage cut short has not gone");
const gap = m.listing([lines[0], ...lines.slice(200)], { ...how, session: "v", viewportHeight: 5 });
assert.equal(gap.above + gap.below + gap.text.split("\n").length, 201);
`)
}

// Each embedded document is read in the one place it shows in: 0.5.0 gave the buttons of one
// that answered for those of another of the same size that did not. A site the user keeps
// agents out of is never named, and neither it nor a page the browser blocked counts as one
// that may be read in a moment, which a program waits for and then fails.
func TestEmbeddedPagesInTheirPlaces(t *testing.T) {
	runChromeModule(t, "frames.js", `
const pages = {};
chrome.webNavigation.getAllFrames = async ({ tabId }) => pages[tabId].frames;
chrome.webNavigation.getFrame = async () => ({ documentId: "top" });
chrome.scripting.executeScript = ({ target, func }) => {
  const id = target.documentIds?.[0] ?? "top";
  const doc = pages[target.tabId].docs[id];
  if (id !== "top" && !doc) return new Promise(() => {});
  const result = func.name === "probeFrame" ? { index: -1, slot: null, state: "complete", age: 0, ...doc.sign } : { items: doc.items, next: 1 };
  return Promise.resolve([{ result, documentId: id }]);
};
const button = (name) => ({ id: 1, role: "button", name, bottom: 1 });
const place = (frame, src, width = 300) => ({ frame, src, width, height: 200, left: 0, top: 0, bottom: 1 });
const frame = (documentId, url, more) => ({ frameId: documentId.charCodeAt(0), parentFrameId: 0, documentId, url, ...more });
const sized = { width: 300, height: 200 };
const read = async (tabId, places, frames, docs, kept = []) => {
  pages[tabId] = { frames: [{ frameId: 0, parentFrameId: -1, documentId: "top", url: "https://page.example/" }, ...frames], docs: { top: { items: places }, ...docs } };
  const got = await m.readDocuments({ tabId, expectOrigin: "https://page.example", frames: ["https://a.example", "https://b.example"], kept }, false);
  return { unread: got.unread, lines: m.linesOf(got.items).map((l) => l.text) };
};
const buttons = (got) => got.lines.filter((l) => l.includes("button")).length;
const a = "https://a.example/", b = "https://b.example/", no = "https://refused.example/";

const [silentMoved, bothMoved, refused, blocked, normal] = await Promise.all([
  read(1, [place(-1, a), place(-1, b)], [frame("a", a + "moved"), frame("b", b)], { b: { sign: sized, items: [button("B")] } }),
  read(2, [place(-1, a), place(-1, b)], [frame("a", a + "moved"), frame("b", b + "moved")], { b: { sign: sized, items: [button("B")] } }),
  read(3, [place(0, a), place(1, no), place(2, b)], [frame("a", a), frame("n", no + "moved"), frame("b", b + "moved")], { a: { sign: { index: 0 }, items: [button("A")] } }, ["https://refused.example"]),
  read(4, [place(0, a), place(1, no)], [frame("a", a), frame("n", "chrome-error://chromewebdata/", { errorOccurred: true })], { a: { sign: { index: 0 }, items: [button("A")] } }),
  read(5, [place(-1, a), place(-1, b, 400)], [frame("a", a + "moved"), frame("b", b + "moved")], { a: { sign: sized, items: [button("A")] }, b: { sign: { width: 400, height: 200 }, items: [button("B")] } }),
]);
assert.equal(silentMoved.unread, 1);
assert.equal(buttons(silentMoved), 1);
assert.match(silentMoved.lines[0], /not read, as it does not answer/);
assert.equal(bothMoved.unread, 2, "nothing tells which of the two answered");
assert.equal(buttons(bothMoved), 0);
assert.doesNotMatch(refused.lines.join("\n"), /refused\.example/);
assert.match(refused.lines.join("\n"), /the user does not let agents use its site/);
assert.equal(refused.unread, 1, "the one that does not answer");
assert.deepEqual([blocked.unread, buttons(blocked)], [0, 1]);
assert.deepEqual([normal.unread, normal.lines.findIndex((l) => l.includes('"A"')) < normal.lines.findIndex((l) => l.includes('"B"'))], [0, true]);
process.exit(0);
`)
}

// On Windows a window that was sent keys in the background goes on calling itself focused:
// the tab in it goes back all the same, unless UCU says that the user is in that window. It
// stayed open behind the others after the session, and nothing told of it.
func TestStagedTabGoesBackWhereTheBrowserClaimsFocus(t *testing.T) {
	runChromeModule(t, "stage.js", `
const mine = { id: 1, windowId: 10, index: 2, groupId: -1, title: "Mine", active: true }, theirs = { id: 2, windowId: 10, title: "Theirs", active: true };
const windows = () => [{ id: 10, tabs: [theirs] }, ...(mine.windowId === 10 ? [] : [{ id: 11, focused: true, tabs: [mine] }])];
Object.assign(chrome, {
  tabGroups: { TAB_GROUP_ID_NONE: -1 },
  windows: { WINDOW_ID_NONE: -1, onFocusChanged: event, get: async (id) => windows().find((w) => w.id === id), getAll: async () => windows(),
    getLastFocused: async () => windows().at(-1), create: async () => ((mine.windowId = 11), { id: 11, focused: false }) },
});
Object.assign(chrome.tabs, { get: async () => mine, move: async (_, to) => (mine.windowId = to.windowId) });
const used = await import(new URL("used.js", pathToFileURL(process.argv[2])).href);
for (const [front, back] of [["Theirs - Chrome", true], ["", true], ["Mine - Chrome", false]]) {
  mine.windowId = 10;
  await m.stage(mine, null, true);
  await used.front(front);
  await m.unstage(1);
  assert.equal(mine.windowId === 10, back, "the user in " + JSON.stringify(front));
}
`)
}

// A drag of the window lets go in whatever shows at its end: the user is asked about every site
// it goes through, however deep, also one that lies over the embedded page it began in, and it
// is not let go where the site cannot be told. Permissions rest on this.
func TestSitesUnderTheEndOfADrag(t *testing.T) {
	runChromeModule(t, "frames.js", `
let frames, docs;
chrome.webNavigation.getAllFrames = async () => structuredClone(frames);
chrome.scripting.executeScript = async ({ target, func }) => {
  const id = target.documentIds?.[0] ?? "top";
  if (!docs[id]) throw new Error("No document with id " + id);
  if (docs[id] === "silent") return new Promise(() => {});
  const result = func.name === "probeFrame" ? { slot: null, state: "complete", age: 0, width: 300, height: 200, ...docs[id].sign } : docs[id].at;
  return [{ result, documentId: id }];
};
const at = (frame, width = 300) => ({ place: { frame, width, height: 200, x: 5, y: 5 } });
const none = { place: null };
const frame = (frameId, parentFrameId, url) => ({ frameId, parentFrameId, documentId: "d" + frameId, url });
const sites = async (given, pages, documentId) => {
  frames = [{ frameId: 0, parentFrameId: -1, documentId: "top", url: "https://page.example/" }, ...given];
  docs = pages;
  return m.sitesAt({ tabId: 1, expectOrigin: "https://page.example", documentId }, { x: 9, y: 9 });
};
const a = "https://a.example/", b = "https://b.example/", c = "https://c.example/";
const index = (i) => ({ sign: { index: i }, at: none });

const wide = { sign: { index: -1, width: 400 }, at: none };
const [A, B, C] = [a, b, c].map((url) => new URL(url).origin);

assert.deepEqual(await sites([frame(1, 0, a)], { top: { at: none }, d1: index(0) }), [], "not in an embedded page");
assert.deepEqual(await sites([frame(1, 0, a), frame(2, 1, b), frame(3, 1, c)],
  { top: { at: at(0) }, d1: { sign: { index: 0 }, at: at(0) }, d2: index(0), d3: index(1) }), [A, B], "one in another");
assert.deepEqual(await sites([frame(1, 0, a), frame(2, 0, b)], { top: { at: at(1) }, d1: index(0), d2: index(1) }, "d1"), [B], "over the one it began in");
assert.deepEqual(await sites([frame(1, 0, a), frame(2, 0, b)], { top: { at: at(-1) }, d1: wide, d2: index(-1) }), [B], "in a shadow tree, told by its size");
assert.deepEqual(await sites([frame(1, 0, b), frame(2, 0, c)], { top: { at: at(-1) }, d1: index(-1), d2: index(-1) }), [B, C], "in a shadow tree, not told");
assert.deepEqual(await sites([frame(1, 0, a), frame(4, 1, b)], { top: { at: at(0) }, d1: "silent", d4: index(0) }), [A, B], "one that does not answer, with all in it");
await assert.rejects(sites([frame(5, 0, a)], { top: { at: at(0) } }), /cannot be told/, "moved on");
let asked = 0;
chrome.webNavigation.getAllFrames = async () => structuredClone(asked++ === 0 ? frames : [frames[0], frames[1], { ...frame(7, 0, c), documentId: "d8" }]);
await assert.rejects(sites([frame(6, 0, a), frame(7, 0, b)], { top: { at: at(-1) }, d6: index(-1), d7: index(-1) }), /cannot be told/, "one of two moved on meanwhile");
process.exit(0);
`)
}
