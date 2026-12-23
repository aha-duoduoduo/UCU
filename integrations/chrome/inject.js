// Running functions in a tab's documents, some of which never answer. Chrome runs nothing in
// a document while a script keeps it busy, and nothing at all, with injectImmediately either,
// in one whose loading was stopped right as it began: the wujie framework does that to the
// hidden documents it runs its scripts in, a dozen in a page (1.0.22 in Chrome 155,
// 2026-12-23). In one that never finishes loading it runs only what is injected immediately.
// So a document is asked for a sign first, and what it owes is remembered: the next command
// does not wait for it all over again.

import { probeFrame } from "./collect.js";

export class CommandError extends Error {
  constructor(code, message) {
    super(message);
    this.code = code;
  }
}

const EMBEDDED_WAIT = 4000; // ms an embedded document may take for a sign: less than the look at a page after a program (pageAfter)
export const PAGE_WAIT = 10000; // the same for the page itself, when it is only read
const LOAD_WAIT = 10000; // how long one may take to load, from when it began
const AGAIN = 1000; // how long a page that has used up its time is waited for from then on

/** Runs a function in a document (runInPage), without looking first whether it answers. */
export async function inject({ tabId, expectOrigin, documentId }, func, args = [], world = "ISOLATED", now = false) {
  let injection;
  try {
    const target = documentId ? { tabId, documentIds: [documentId] } : { tabId };
    [injection] = await chrome.scripting.executeScript({ target, func, args: [documentId ? null : (expectOrigin ?? null), ...args], world, injectImmediately: now });
  } catch (error) {
    if (documentId && /document/i.test(error.message)) throw new CommandError("stale_element", "the embedded page was replaced by another; read the page again");
    throw error;
  }
  const result = injection?.result;
  if (!result) throw new CommandError("no_result", "the page returned nothing");
  if (result.error) throw new CommandError(result.error, result.message);
  return { ...result, ran: injection.documentId };
}

// What was asked of a document and has no answer yet: key -> { answer, since }.
const owed = new Map();
const keyOf = ({ tabId, documentId }, what) => `${what} ${tabId} ${documentId ?? ""}`;

// The tab's page is asked without naming its document: the next one owes nothing.
chrome.webNavigation.onCommitted.addListener(({ tabId, frameId }) => {
  if (frameId === 0) for (const what of ["sign", "load"]) owed.delete(keyOf({ tabId }, what));
});

/** The answer to ask, or to the same asked before and still owed; no_answer after left(when it was asked) ms. */
async function within(key, left, ask) {
  let one = owed.get(key);
  if (!one) {
    one = { answer: ask(), since: Date.now() };
    owed.set(key, one);
    const settled = () => owed.get(key) === one && owed.delete(key);
    one.answer.then(settled, settled);
  }
  const ms = left(one.since);
  if (ms === Infinity) return one.answer;
  let timer;
  const late = new Promise((_, reject) => {
    const given = () => reject(new CommandError("no_answer", `the page does not answer: a script keeps it busy, or it stopped while it loaded (asked ${Math.round((Date.now() - one.since) / 1000)} s ago). Read it again later`));
    timer = setTimeout(given, Math.max(0, ms));
  });
  return Promise.race([one.answer, late]).finally(() => clearTimeout(timer));
}

/** What a document that takes commands tells at once (probeFrame): its place in the page around it, and how far it has come. */
export function signOf(where) {
  const { tabId, documentId, wait = documentId ? EMBEDDED_WAIT : Infinity } = where;
  const left = (since) => Math.max(since + wait - Date.now(), documentId ? 0 : AGAIN);
  return within(keyOf(where, "sign"), left, () => inject({ tabId, documentId }, probeFrame, [], "ISOLATED", true));
}

/** Waits until a document takes commands and has loaded, or has had its time for that. */
export async function ready(where) {
  const { state, age } = await signOf(where);
  if (state === "complete") return;
  const { tabId, documentId } = where;
  await within(keyOf(where, "load"), () => LOAD_WAIT - age, () => inject({ tabId, documentId }, () => ({ done: true }))).catch((error) => {
    if (error.code !== "no_answer") throw error;
  });
}

/**
 * Runs an injected function in the tab's page (which must still be on the expected site) or,
 * with documentId, in that document. An embedded document that does not answer is given up
 * (no_answer) after `wait` ms, before anything is run in it. The page itself only is when
 * `wait` is given: else the daemon looks into what holds it up, as a dialog.
 */
export async function runInPage(where, func, args = [], world = "ISOLATED") {
  await ready(where);
  return inject(where, func, args, world, true);
}
