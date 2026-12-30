// Keeps the tabs agents use from being put to sleep. Chrome's Memory Saver and extensions that
// put tabs to sleep pass over a tab whose autoDiscardable is off. A tab that slept has lost its
// page and, depending on a setting of Chrome's (WebContentsDiscard), goes on under another id:
// the agent is told that its tab does not exist. It is turned back on when every
// session that used the tab has ended, or once none has used it for IDLE: one an agent left
// alone while its session goes on for days must not take up the user's memory.
//
// Only tabs whose autoDiscardable was on are turned off, and only those are turned back on:
// one that was off already is as the user, or another extension, wants it. Which they are is
// kept in the database, as this worker forgets.

import { kept } from "./numbers.js";

const IDLE = 3 * 60 * 60 * 1000;
const began = Date.now();

let tabs = null; // tab id -> { used: when, by: the sessions }, for the tabs turned off here

// One at a time: what a tab was is looked at and noted before anything else changes it.
let queue = Promise.resolve();
function inTurn(step) {
  queue = queue
    .then(async () => {
      tabs ??= new Map(await kept("readonly", (store) => store.get("awake")));
      await step();
    })
    .catch(() => {}); // the tab closed meanwhile
  return queue;
}

const save = () => kept("readwrite", (store) => store.put([...tabs], "awake"));

/** The session uses the tab. */
export function keepAwake(tabId, session) {
  const now = Date.now();
  return inTurn(async () => {
    const was = tabs.get(tabId);
    if (was?.by.includes(session) && now - was.used < 60000) return;
    if (!was && !(await chrome.tabs.get(tabId)).autoDiscardable) return;
    tabs.set(tabId, { used: now, by: [...new Set(was?.by).add(session)] });
    await save(); // before the tab is changed: one not noted would stay awake for good
    if (!was) await chrome.tabs.update(tabId, { autoDiscardable: false });
  });
}

async function letSleep(tabId) {
  await chrome.tabs.update(tabId, { autoDiscardable: true }).catch(() => {});
  tabs.delete(tabId);
  await save();
}

/** The session ended: its tabs may sleep, but for those another session uses. */
export function sessionLeft(session) {
  return inTurn(async () => {
    for (const [tabId, tab] of [...tabs]) {
      if (!tab.by.includes(session)) continue;
      tab.by = tab.by.filter((other) => other !== session);
      if (tab.by.length === 0) await letSleep(tabId);
      else await save();
    }
  });
}

/** Lets the tabs sleep that no agent has used for long. */
export function letIdleSleep() {
  return inTurn(async () => {
    for (const [tabId, { used }] of [...tabs]) if (Date.now() - used >= IDLE) await letSleep(tabId);
  });
}

const forget = (tabId) => inTurn(async () => {
  if (tabs.delete(tabId)) await save();
});

chrome.tabs.onRemoved.addListener(forget);
// Put to sleep all the same, as by the user, the tab goes on under another id.
chrome.tabs.onReplaced.addListener((tabId, before) => inTurn(async () => {
  if (!tabs.has(before)) return;
  tabs.set(tabId, tabs.get(before));
  tabs.delete(before);
  await save();
}));
// Turned on by someone else: off again later, it is their doing. The tab is looked at, as
// this also tells of letSleep, after which an agent may have come back to the tab.
chrome.tabs.onUpdated.addListener((tabId, change) => {
  if (change.autoDiscardable) inTurn(async () => {
    if (tabs.has(tabId) && (await chrome.tabs.get(tabId)).autoDiscardable && tabs.delete(tabId)) await save();
  });
});
// Tabs have other ids after a restart, and all may sleep again.
chrome.runtime.onStartup.addListener(() => inTurn(async () => {
  for (const [tabId, { used }] of [...tabs]) if (used < began) tabs.delete(tabId);
  await save();
}));
