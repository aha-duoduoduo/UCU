// The documents of a tab: the page and the pages embedded in it, which may be of other
// sites. Every command names the document it is for, by the id Chrome gives each document:
// an embedded page that has moved on meanwhile is a document that is gone, not another one
// that gets the click.

import { collectPage, collectRows } from "./collect.js";
import { CommandError, PAGE_WAIT, inject, runInPage, signOf } from "./inject.js";
import { lineOf } from "./listing.js";
import { SLOT, newSlot, numberPage } from "./numbers.js";

/** The unit of approval: scheme, host and port. null for pages that are not http(s). */
export function originOf(url) {
  try {
    const parsed = new URL(url);
    if (parsed.protocol === "blob:") return originOf(parsed.pathname);
    return parsed.protocol === "http:" || parsed.protocol === "https:" ? parsed.origin : null;
  } catch {
    return null;
  }
}

/**
 * The tab's frames by frame id, each with its site and the sites it is embedded in (chain,
 * from the tab's down to its own). A frame that has no address of its own, as about:blank
 * and srcdoc, is what the page around it wrote: it counts as that page's site.
 */
export async function frameTree(tabId) {
  const list = (await chrome.webNavigation.getAllFrames({ tabId })) ?? [];
  const tree = new Map(list.map((frame) => [frame.frameId, { ...frame }]));
  const place = (frame) => {
    if (frame.chain) return frame;
    const parent = tree.get(frame.parentFrameId);
    const parentFrame = parent && parent !== frame ? place(parent) : null;
    const around = parentFrame ? parentFrame.chain : [];
    const aroundURLs = parentFrame ? parentFrame.urls : [];
    frame.origin = originOf(frame.url) ?? (/^(about|data):/.test(frame.url) ? around.at(-1) : undefined) ?? null;
    frame.chain = [...around, frame.origin];
    frame.urls = [...aroundURLs, frame.url ?? ""];
    return frame;
  };
  for (const frame of tree.values()) place(frame);
  return tree;
}

/** The sites embedded in a tab besides its own. */
export function sitesIn(tree) {
  const sites = new Set([...tree.values()].flatMap((frame) => frame.chain).filter(Boolean));
  sites.delete(tree.get(0)?.origin);
  return [...sites];
}

/** Runs a function that numbers elements in the tab's page. */
async function numberTop({ tabId, expectOrigin }, func, args) {
  for (let tries = 0; tries < 5; tries++) {
    const top = await chrome.webNavigation.getFrame({ tabId, frameId: 0 });
    const read = await numberPage(tabId, top?.documentId, (first) => runInPage({ tabId, expectOrigin, wait: PAGE_WAIT }, func, [...args(first)]));
    if (read?.next > SLOT) throw new CommandError("failed", "this tab has no numbers left for its elements; open the page in a new one");
    if (read) return read;
  }
  throw new CommandError("failed", "the page kept loading anew; read it again in a moment");
}

/**
 * Asks embedded documents for their place, and gives each a slot for its numbers. The
 * document keeps its slot: one that has none, or has lost its numbers as this extension was
 * reloaded, gets one that was never used. frame.placing ends when the answer is there, or
 * is given up (frame.silent): nobody has to wait for those of documents that do not show.
 */
function place(tabId, frames) {
  for (const frame of frames) {
    frame.placing = signOf({ tabId, documentId: frame.documentId })
      .then(async ({ index, slot, width, height, state }) => {
        Object.assign(frame, { width, height, state, slot: slot ?? (await newSlot(tabId)), index });
      })
      .catch((error) => {
        frame.silent = error.code === "no_answer";
        frame.closed = /cannot|error page|extensions? gallery|missing host/i.test(error.message);
      });
  }
}

/** What pick finds among the frames, asked anew as each has its place; undefined once none is waited for. */
const oncePlaced = (frames, pick) =>
  new Promise((resolve) => {
    const placed = frames.map(async (frame) => {
      await frame.placing;
      frame.asked = true;
      const found = pick();
      if (found) resolve(found);
    });
    Promise.all(placed).then(() => resolve(undefined));
  });

const sameSize = (a, b) => Math.abs(a.width - b.width) <= 1 && Math.abs(a.height - b.height) <= 1;
const only = (list) => (list.length === 1 ? list[0] : undefined);

/**
 * The document that surely shows in an embedded page's place in the page around it (one of
 * places, as collectPage gives them), of those embedded there: the one with its index, or with
 * its address. Chrome has no index for one in a shadow tree, as window.frames leaves those out
 * (Chrome 154). An address two places of one size have in common tells nothing.
 */
async function surelyIn(place, places, under) {
  if (place.frame >= 0) {
    const there = await oncePlaced(under, () => under.find((frame) => frame.index === place.frame));
    if (there) return there;
  } else {
    if (places.some((other) => other !== place && other.frame < 0 && other.src === place.src && sameSize(other, place))) return undefined;
    const there = await oncePlaced(under, () => {
      const one = only(under.filter((frame) => frame.url === place.src && (!frame.asked || (frame.index === -1 && sameSize(frame, place)))));
      return one?.asked && one;
    });
    if (there) return there;
  }
  // One with this address that is not to be read, or does not answer, is not taken for another.
  return only(under.filter((frame) => frame.url === place.src && frame.index === undefined));
}

/**
 * Finds the documents that show in the places of the documents `under` one page: a promise for
 * each place, of { frame }, or of { among }, those it can be one of, when that cannot be told.
 * A document shows in one place only: what is left after the sure ones goes by its size.
 */
function shownIn(places, under) {
  const sure = places.map((place) => surelyIn(place, places, under));
  const rest = Promise.all(sure).then((frames) => {
    const free = new Set(under.filter((frame) => !frames.includes(frame)));
    const open = new Set(places.filter((_, i) => !frames[i]));
    const found = new Map();
    const settle = (place, frame) => {
      found.set(place, { frame });
      free.delete(frame);
      open.delete(place);
    };
    const inShadow = [...open].filter((place) => place.frame < 0);
    const fits = new Map(inShadow.map((place) => [place, [...free].filter((frame) => frame.index === -1 && sameSize(frame, place))]));
    for (const [place, frames] of fits) {
      if (frames.length === 1 && [...fits.values()].filter((other) => other.includes(frames[0])).length === 1) settle(place, frames[0]);
    }
    const [last] = open;
    // One that told the index of another place is not it.
    const among = (place) => [...free].filter((frame) => under.length === 1 || frame.index === undefined || (place.frame < 0 && frame.index === -1));
    if (open.size === 1 && among(last).length === 1) settle(last, among(last)[0]);
    for (const place of open) found.set(place, { among: among(place) });
    return found;
  });
  return places.map(async (place, i) => {
    const frame = await sure[i];
    return frame ? { frame } : (await rest).get(place);
  });
}

/** The embedded document an element's number belongs to; null for the page itself. */
export async function frameOfElement(tabId, element, tree) {
  const slot = Math.floor(element / SLOT);
  if (slot === 0) return null;
  const frames = [...tree.values()].filter((frame) => frame.frameId !== 0);
  for (const frame of frames) {
    frame.placing = signOf({ tabId, documentId: frame.documentId }).then((sign) => (frame.slot = sign.slot), () => {});
  }
  const frame = await oncePlaced(frames, () => frames.find((one) => one.slot === slot));
  if (!frame) throw new CommandError("stale_element", `element ${element} is gone with the embedded page it was in, or that page does not answer; read the page again`);
  return frame;
}

/**
 * Everything in a tab's documents in reading order, embedded pages where they show:
 * collectPage's answer for the page itself, with the items of all. Pages whose site, or one
 * they are embedded in, is not among args.frames are left out and said to be, without naming
 * the site; unread counts those that may be read in a moment, so what is in them is not known:
 * not the ones the user (args.kept) or the browser keeps agents out of. embedded are the
 * embedded documents that were read.
 */
export async function readDocuments(args, detail) {
  const { tabId, expectOrigin } = args;
  const tree = await frameTree(tabId);
  const open = new Set([expectOrigin, ...(args.frames ?? [])]);
  const embedded = [...tree.values()].filter((frame) => frame.frameId !== 0);
  const readable = embedded.filter((frame) => frame.chain.every((site) => open.has(site)));
  const kept = new Set(args.kept ?? []);
  place(tabId, readable);
  const page = await numberTop(args, collectPage, (first) => [0, first, detail]);

  const items = [];
  const done = [];
  let unread = 0;
  const isKept = (frame) => frame.chain.some((site) => kept.has(site));
  const isClosed = (frame) => Boolean(frame.closed || frame.errorOccurred || frame.chain.includes(null));
  const add = async (found, parentId, left, top) => {
    const places = found.filter((item) => item.frame !== undefined);
    const shown = shownIn(places, embedded.filter((frame) => frame.parentFrameId === parentId));
    const inside = await Promise.all(
      found.map(async (item) => {
        if (item.frame === undefined) return null;
        const { frame, among = [frame] } = await shown[places.indexOf(item)];
        const origin = frame ? frame.origin : originOf(item.src);
        // What holds for each document it can be holds for it.
        const all = (is) => among.length > 0 && among.every(is);
        if (!frame?.slot) {
          return { origin, silent: all((one) => one.silent), kept: all(isKept) || (!frame && kept.has(origin)), closed: all(isClosed), shut: all((one) => isKept(one) || isClosed(one)) };
        }
        const run = frame.state === "complete" ? inject : runInPage;
        const read = await run({ tabId, documentId: frame.documentId }, collectPage, [frame.slot, frame.slot * SLOT + 1, detail], "ISOLATED", true).catch(() => null);
        return { frame, read, origin };
      }),
    );
    for (const [i, item] of found.entries()) {
      const bottom = item.bottom + top;
      if (!inside[i]) {
        items.push({ ...item, bottom, ...(item.x === undefined ? {} : { x: item.x + left, y: item.y + top }) });
        continue;
      }
      const { frame, read, silent, origin, ...not } = inside[i];
      const from = (read || silent) && origin !== expectOrigin && open.has(origin) ? ` from ${origin.replace("https://", "")}` : "";
      const what = `embedded page${item.name ? ` ${JSON.stringify(item.name)}` : ""}${from}`;
      if (read?.loading) unread++;
      if (read) {
        done.push(frame.documentId);
        if (read.items.length === 0) continue;
        items.push({ text: `--- ${what}:`, bottom, mark: true });
        await add(read.items, frame.frameId, left + item.left, top + item.top);
        items.push({ text: `--- end of the embedded page${read.loading ? ", which is still loading: there may be more" : ""}`, bottom, mark: true });
      } else if (not.kept) {
        items.push({ text: "--- embedded page: not read; the user does not let agents use its site", bottom, mark: true });
      } else if (silent) {
        unread++;
        items.push({ text: `--- ${what}: not read, as it does not answer: a script keeps it busy, or it stopped while it loaded. The rest of the page is here. It can be read again later, or seen in the window: browser_show`, bottom, mark: true });
      } else if (not.closed) {
        items.push({ text: `--- ${what}: the browser lets no extension read it. It can be worked in the window instead: browser_show`, bottom, mark: true });
      } else if (not.shut) {
        items.push({ text: "--- embedded page: not read; the user or the browser keeps agents out of it", bottom, mark: true });
      } else {
        unread++;
        items.push({ text: `--- ${what}: not read, as it has only just loaded; read again`, bottom, mark: true });
      }
    }
  };
  await add(page.items, 0, 0, 0);
  return { ...page, items, unread, embedded: done, document: page.ran };
}

/** The lines of readDocuments' items. */
export const linesOf = (items) => items.map((item) => ({ text: lineOf(item), bottom: item.bottom, element: item.id !== undefined && item.text === undefined }));

/** The rows of the tab's tables and lists, or of element `within` (collectRows), with unread as in readDocuments. */
export async function readRows(args, within) {
  const { tabId, documentId } = args;
  if (documentId || within) {
    let res = documentId
      ? await runInPage(args, collectRows, [0, within])
      : await numberTop(args, collectRows, (first) => [first, within]);
    if (res.needInit && !within) {
      if (documentId) {
        const frame = [...(await frameTree(tabId)).values()].find((f) => f.documentId === documentId);
        const slot = frame?.slot ?? 0;
        await runInPage(args, collectPage, [slot, slot * SLOT + 1, false]);
        res = await runInPage(args, collectRows, [0, 0]);
      } else {
        await numberTop(args, collectPage, (first) => [0, first, false]);
        res = await numberTop(args, collectRows, (first) => [first, 0]);
      }
    }
    return { rows: res.rows, loading: res.loading, unread: 0 };
  }
  const tree = await frameTree(tabId);
  if ([...tree.values()].every((frame) => frame.frameId === 0)) {
    let res = await numberTop(args, collectRows, (first) => [first, 0]);
    if (res.needInit) {
      await numberTop(args, collectPage, (first) => [0, first, false]);
      res = await numberTop(args, collectRows, (first) => [first, 0]);
    }
    return { rows: res.rows, loading: res.loading, unread: 0 };
  }
  const whole = await readDocuments(args, true); // numbers every document
  // One that loads anew in between has rows that are not known.
  const read = await Promise.all([
    numberTop(args, collectRows, (first) => [first, 0]),
    ...whole.embedded.map((id) => runInPage({ tabId, documentId: id }, collectRows, [0, 0]).catch(() => null)),
  ]);
  const unread = whole.unread + read.filter((one) => !one).length + (read[0].ran === whole.document ? 0 : 1);
  return { rows: read.flatMap((one) => one?.rows ?? []), unread, loading: whole.loading || read.some((one) => one?.loading) };
}

/**
 * The sites of what real input at a point of the tab's page goes to, through every page embedded
 * there, or of all it can be where that cannot be told; without those the document args name is
 * in, which are approved for it.
 */
export async function sitesAt({ tabId, expectOrigin, documentId }, { x, y }) {
  const tree = await frameTree(tabId);
  const frames = [...tree.values()];
  const lost = () => new CommandError("changed", "what the drag would end in cannot be told, as an embedded page there moved on or the browser lets no extension look into it");
  const within = (frame, outer) => frame === outer || (frame !== undefined && frame.frameId !== 0 && within(tree.get(frame.parentFrameId), outer));
  const found = [];
  let around = tree.get(0);
  let there = await runInPage({ tabId, expectOrigin }, placeAt, [x, y]);
  while (there.hit >= 0) {
    const under = frames.filter((frame) => frame.frameId !== 0 && frame.parentFrameId === around.frameId);
    for (const frame of under) {
      frame.placing = signOf({ tabId, documentId: frame.documentId }).then(({ index, width, height }) => Object.assign(frame, { index, width, height }), () => {});
    }
    const { frame, among = [frame] } = await shownIn(there.places, under)[there.hit];
    if (among.length === 0) throw lost();
    let inner;
    if (frame) {
      inner = await runInPage({ tabId, documentId: frame.documentId }, placeAt, [there.x, there.y]).catch((error) => {
        if (error.code !== "no_answer") throw lost();
      });
    }
    if (!inner) {
      found.push(...frames.filter((one) => among.some((outer) => within(one, outer))));
      break;
    }
    found.push(frame);
    [around, there] = [frame, inner];
  }
  const own = documentId ? frames.find((frame) => frame.documentId === documentId) : tree.get(0);
  return [...new Set(found.flatMap((frame) => frame.chain))].filter((site) => !own?.chain.includes(site)).map((site) => site ?? "");
}

/** The embedded pages of a document, which of them is at a point (hit, -1 for none) and that point in it. */
function placeAt(expectOrigin, x, y) {
  if (expectOrigin && location.origin !== expectOrigin) return { error: "origin_changed", message: "the tab moved to another site" };
  const frames = [];
  const look = (root) => {
    for (const child of root.querySelectorAll("*")) {
      if (child.matches("iframe,frame")) frames.push(child);
      if (child.shadowRoot) look(child.shadowRoot);
    }
  };
  look(document);
  let el = document.elementFromPoint(x, y);
  for (let inner; el?.shadowRoot && (inner = el.shadowRoot.elementFromPoint(x, y)) && inner !== el; ) el = inner;
  const places = frames.map((child) => {
    const style = getComputedStyle(child);
    return {
      frame: [...Array(window.length).keys()].find((i) => window[i] === child.contentWindow) ?? -1,
      src: child.src,
      width: child.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight),
      height: child.clientHeight - parseFloat(style.paddingTop) - parseFloat(style.paddingBottom),
    };
  });
  const hit = frames.indexOf(el);
  if (hit < 0) return { places, hit };
  const rect = el.getBoundingClientRect();
  const style = getComputedStyle(el);
  return {
    places,
    hit,
    x: (x - rect.left) / (rect.width / (el.offsetWidth || rect.width)) - el.clientLeft - parseFloat(style.paddingLeft),
    y: (y - rect.top) / (rect.height / (el.offsetHeight || rect.height)) - el.clientTop - parseFloat(style.paddingTop),
  };
}

/** Whether the tab's page shows an embedded page of one of the sites in `kept`, or a page with one in it. */
export async function keptInView(tabId, kept) {
  const tree = await frameTree(tabId);
  const shows = async (frame) => {
    if (frame.frameId === 0) return true;
    const parent = tree.get(frame.parentFrameId);
    const { index } = await signOf({ tabId, documentId: frame.documentId }).catch(() => ({ index: -1 }));
    // One that cannot be told is taken to show.
    const there = await runInPage({ tabId, documentId: parent.documentId }, frameShows, [index]).catch(() => ({ shows: true }));
    return there.shows && shows(parent);
  };
  for (const frame of tree.values()) {
    if (frame.frameId !== 0 && kept.includes(frame.origin) && (await shows(frame))) return true;
  }
  return false;
}

function frameShows(_, index) {
  const el = [...document.querySelectorAll("iframe,frame")].find((frame) => index >= 0 && frame.contentWindow === window[index]);
  if (!el) return { shows: true };
  const rect = el.getBoundingClientRect();
  return { shows: rect.width >= 5 && rect.height >= 5 && el.checkVisibility({ visibilityProperty: true, opacityProperty: true }) };
}

/**
 * Calls step for the page around each embedded page, from the document's parent up to the
 * tab's page: step(where, index, point) gets the document to run in, the index of the frame
 * in it and the point in the frame, and returns the same point in that document.
 */
export async function throughParents({ tabId, expectOrigin, documentId }, point, step) {
  if (!documentId) return point;
  const tree = await frameTree(tabId);
  let frame = [...tree.values()].find((one) => one.documentId === documentId);
  if (!frame) throw new CommandError("stale_element", "the embedded page moved; read the page again");
  while (frame.frameId !== 0) {
    const { index, slot, width, height } = await signOf({ tabId, documentId: frame.documentId });
    const parent = tree.get(frame.parentFrameId);
    if (!parent) throw new CommandError("stale_element", "the enclosing page moved; read the page again");
    const where = parent.frameId === 0 ? { tabId, expectOrigin } : { tabId, documentId: parent.documentId };
    point = await step(where, index, { ...point, slot, width, height, src: frame.url });
    frame = parent;
  }
  return point;
}
