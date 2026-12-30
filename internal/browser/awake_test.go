package browser

import "testing"

// Tabs agents used were put to sleep in the background and came back under other ids. What
// goes wrong in keeping them awake shows nowhere: a tab left awake takes up the user's memory
// for good, and one the user keeps awake themselves must not be changed.
func TestTabsInUseStayAwake(t *testing.T) {
	runChromeModule(t, "numbers.js", `
const kept = new Map();
Object.assign(store, { get: (key) => answered(structuredClone(kept.get(key))), put: (value, key) => answered(void kept.set(key, structuredClone(value))) });
const heard = {};
const on = (name) => ({ addListener: (f) => (heard[name] = f) });
const open = new Map([1, 2, 3, 4].map((id) => [id, { id, autoDiscardable: id !== 2 }]));
Object.assign(chrome.tabs, {
  onRemoved: on("removed"), onReplaced: on("replaced"), onUpdated: on("updated"),
  get: async (id) => { if (!open.has(id)) throw new Error("No tab"); return { ...open.get(id) }; },
  update: async (id, change) => { Object.assign(open.get(id), change); await heard.updated(id, change); },
});
// Chrome tells of the change without waiting for who hears of it.
const update = chrome.tabs.update;
chrome.tabs.update = async (id, change) => { if (!open.has(id)) throw new Error("No tab"); void update(id, change); };
let now = Date.now();
Date.now = () => now;
const hours = (n) => (now += n * 3600e3);
let loads = 0;
const load = () => import(new URL("awake.js?" + ++loads, pathToFileURL(process.argv[2])).href);
const sleepy = () => [...open.values()].filter((tab) => tab.autoDiscardable).map((tab) => tab.id);

let a = await load();
a.keepAwake(1, "s"), a.keepAwake(2, "s"), a.keepAwake(3, "s"), a.keepAwake(3, "other"), await a.keepAwake(9, "s");
assert.deepEqual(sleepy(), [4]);
hours(2);
a = await load(); // the worker was ended and forgot
await a.letIdleSleep();
assert.deepEqual(sleepy(), [4], "in use two hours ago");
await a.sessionLeft("s");
assert.deepEqual(sleepy(), [1, 4], "2 was awake before, 3 is another session's too");
await a.keepAwake(3, "other");
hours(2);
await a.letIdleSleep();
assert.deepEqual(sleepy(), [1, 4], "used again since");
hours(1);
await a.letIdleSleep();
assert.deepEqual(sleepy(), [1, 3, 4], "not used for three hours");

await a.keepAwake(1, "s");
a.sessionLeft("s"), await a.keepAwake(1, "s"); // Chrome tells of the first after the second
await a.keepAwake(4, "s");
await chrome.tabs.update(4, { autoDiscardable: true });
await a.letIdleSleep();
await chrome.tabs.update(4, { autoDiscardable: false });
await a.sessionLeft("s");
assert.deepEqual(sleepy(), [1, 3], "4 was turned on and off again by the user");

await a.keepAwake(3, "s");
open.set(5, { ...open.get(3), id: 5 }), open.delete(3);
await heard.replaced(5, 3);
await a.sessionLeft("s");
assert.deepEqual(sleepy(), [1, 5], "put to sleep by the user meanwhile");
assert.deepEqual(kept.get("awake"), []);
process.exit(0);
`)
}
