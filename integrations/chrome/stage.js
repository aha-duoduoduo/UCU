// An agent's tab shown in a window of its own, for what only a window gives: a picture of the
// page as it is drawn. Chrome draws only the tab a window shows, so a tab behind the user's is
// moved out of the session's group into a window made for it, which Chrome puts behind every
// other window when it is made without focus (Mac, 2026-12-18), and goes back to where it was
// once the agent is done with it. The daemon keeps the window drawing while covered.

import { CommandError } from "./inject.js";
import { userIn } from "./used.js";

const staged = new Map(); // tab id -> { windowId, from, index, group, own }: its own window, and where it was

/** The windows made for staged tabs: a page an agent opens goes into none of them. */
export const stagedWindows = () => new Set([...staged.values()].map((s) => s.windowId));

/** The window of a tab staged before, while the tab is still alone in it. */
async function stageOf(tab) {
  const s = staged.get(tab.id);
  if (s && tab.windowId === s.windowId) return s;
  staged.delete(tab.id);
  return null;
}

/**
 * Shows the agent's tab in a window of its own, the size of the one it was in and where that
 * is, so that the page is laid out as there and the user's window hides it. fresh: the window
 * was just made. drawn: the screens a window made now is drawn on (the daemon's DesktopScreens);
 * a window on a screen that shows a full-screen app goes on another desktop, where it is not.
 */
export async function stage(tab, groupId, opened, drawn) {
  if (await stageOf(tab)) return { windowId: tab.windowId, fresh: false };
  if (!opened && (groupId == null || tab.groupId !== groupId)) {
    throw new CommandError("not_own", "the tab is not one this session opened");
  }
  const from = await chrome.windows.get(tab.windowId);
  let frame = { left: from.left, top: from.top, width: from.width, height: from.height };
  const x = from.left + from.width / 2, y = from.top + from.height / 2;
  const on = (s) => x >= s.x && x < s.x + s.w && y >= s.y && y < s.y + s.h;
  if (drawn?.length && !drawn.some(on)) {
    const s = drawn[0];
    frame = { left: Math.round(s.x), top: Math.round(s.y), width: Math.round(Math.min(from.width, s.w)), height: Math.round(Math.min(from.height, s.h)) };
  }
  // Its group goes with it otherwise, and the next page the agent opens into that group with it
  // (2026-12-19); unstaging puts it back in the group it was in. One the user dragged out of the
  // session's group is theirs to keep: in it again, it would close with the session.
  const prevGroup = tab.groupId;
  const look = prevGroup === chrome.tabGroups.TAB_GROUP_ID_NONE ? null : await chrome.tabGroups.get(prevGroup);
  if (look) await chrome.tabs.ungroup(tab.id);
  let win;
  try {
    win = await chrome.windows.create({ tabId: tab.id, focused: false, ...frame }).catch(() =>
      chrome.windows.create({ tabId: tab.id, focused: false, width: from.width, height: from.height }).catch(() =>
        chrome.windows.create({ tabId: tab.id, focused: false }),
      ),
    );
  } catch (err) {
    if (look) await regroup(tab.id, from.id, look);
    throw err;
  }
  staged.set(tab.id, { windowId: win.id, from: from.id, index: tab.index, group: look, own: groupId != null && prevGroup === groupId, createdFocused: win.focused === true });
  return { windowId: win.id, fresh: true };
}

/** Puts the tab back in its group. Chrome removes a group with its last tab: that one is made again. */
async function regroup(tabId, windowId, { id, title, color }) {
  const back = await chrome.tabs.group({ groupId: id, tabIds: [tabId] }).catch(() => null);
  if (back !== null) return;
  const groupId = await chrome.tabs.group({ tabIds: [tabId], createProperties: { windowId } });
  await chrome.tabGroups.update(groupId, { title, color });
}

/**
 * The tab goes back to the window it came from, where it was, and into the group of the user's
 * it was in; its own window closes with it. own: it was in the session's group and is back.
 */
export async function unstage(tabId) {
  const s = staged.get(tabId);
  staged.delete(tabId);
  const tab = s && (await chrome.tabs.get(tabId).catch(() => null));
  if (!tab || tab.windowId !== s.windowId) return { own: false }; // closed, or the user took it elsewhere
  const curWin = await chrome.windows.get(s.windowId).catch(() => null);
  if (userIn(s.windowId) ?? (curWin?.focused && !s.createdFocused)) return { own: false }; // the user focused this tab's window; leave it where they see it
  if (!(await chrome.windows.get(s.from).catch(() => null))) return { own: false };
  try {
    await chrome.tabs.move(tabId, { windowId: s.from, index: s.index });
    if (!s.own && s.group) await regroup(tabId, s.from, s.group);
    return { own: s.own };
  } catch {
    return { own: false }; // original window closed or move failed; leave the tab alive where it is
  }
}

/**
 * A picture of what the tab shows, in the page's own pixels (CSS pixels), as a PNG in base64.
 * The tab has to be the one its window shows, and the page drawn: Chrome keeps the last
 * picture of a page it stopped drawing, so that is looked at first.
 */
export async function capture(tab) {
  const win = await chrome.windows.get(tab.windowId);
  if (!tab.active || win.state === "minimized") throw new CommandError("not_shown", "its window does not show the tab");
  const [{ result: view } = {}] = await chrome.scripting.executeScript({
    target: { tabId: tab.id },
    injectImmediately: true, // a page that goes on loading is drawn all the same
    func: () => ({ hidden: document.visibilityState === "hidden", width: innerWidth, height: innerHeight }),
  });
  if (!view || view.hidden) throw new CommandError("not_drawn", "the browser does not draw the page now: its window is covered or on another desktop");
  // Chrome takes two pictures a second at most (MAX_CAPTURE_VISIBLE_TAB_CALLS_PER_SECOND,
  // Chrome 154): a program's picture right before a read's was refused.
  let shot;
  for (let tries = 0; !shot; tries++) {
    shot = await chrome.tabs.captureVisibleTab(win.id, { format: "png" }).catch(async (error) => {
      if (tries >= 3 || !/MAX_CAPTURE_VISIBLE_TAB_CALLS_PER_SECOND/.test(error?.message)) throw error;
      await new Promise((resolve) => setTimeout(resolve, 600));
    });
  }
  const bitmap = await createImageBitmap(await (await fetch(shot)).blob());
  const canvas = new OffscreenCanvas(view.width || bitmap.width, view.height || bitmap.height);
  canvas.getContext("2d").drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  const png = await canvas.convertToBlob({ type: "image/png" });
  const bytes = new Uint8Array(await png.arrayBuffer());
  let text = "";
  for (let i = 0; i < bytes.length; i += 0x8000) text += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return { image: btoa(text), width: canvas.width, height: canvas.height };
}
