// SPDX-License-Identifier: GPL-3.0-only

// Talks to the program behind the page.

/** The window around the page. It is missing when the page runs in a browser. */
const host = window.chrome?.webview;

/** Sends a request that changes something. Parameters go into the address. */
export function post(path, parameters = {}, body = undefined) {
  const query = new URLSearchParams(parameters).toString();
  return fetch(query ? path + "?" + query : path, { method: "POST", body });
}

/**
 * Opens a received file or, with reveal, shows it in its folder. In our own
 * window the window itself does it, so that the result comes to the front.
 */
export async function openReceived(key, { reveal = false } = {}) {
  const parameters = reveal ? { reveal: 1 } : {};
  if (!host) return post("/view/" + key, parameters);
  const response = await post("/view/" + key, { ...parameters, resolve: 1 });
  if (response.ok) {
    const { action, path } = await response.json();
    host.postMessage(action + "\n" + path);
  }
  return response;
}

/** Whether openFolder can open any folder, and not only the current one. */
export const opensAnyFolder = Boolean(host);

export function openFolder(path) {
  if (host) host.postMessage("open\n" + path);
  else post("/open");
}

/**
 * Lets the user choose a folder. The answer arrives as a "folder" event, because
 * the window cannot reply directly. A browser does not reveal paths, so there the
 * user has to type one.
 */
export function chooseFolder(current, question) {
  if (host) return host.postMessage("choose\n" + current);
  const path = prompt(question, current);
  if (path) dispatchEvent(new CustomEvent("folder", { detail: path }));
}

/** Opens a web page in the browser. */
export function openLink(address) {
  if (host) host.postMessage("open\n" + address);
  else open(address, "_blank", "noopener");
}

/** Opens the Wi-Fi settings, or those of the PC's own hotspot. */
export function openNetworkSettings(ownHotspot) {
  if (host) host.postMessage("open\nms-settings:network-" + (ownHotspot ? "mobilehotspot" : "wifi"));
  else post("/network", { page: ownHotspot ? "pc" : "iphone" });
}

/** Gives the title bar of the window the same theme as the page. */
export const tellTheme = choice => host?.postMessage("theme\n" + choice);

/** Whether files can be dragged out of the window. A browser cannot do it. */
export const canDragOut = Boolean(host);

let isDragging = false;
let dragEnds;

/** While true, files dropped on the page are its own. */
export const isDraggingOut = () => isDragging;

/** Starts dragging files, see copyFiles. The window goes on from here. */
export async function dragOut(ids, { sent = false } = {}) {
  clearTimeout(dragEnds); // of the drag before
  isDragging = true;
  const response = await post("/paths", sent ? { sent: 1 } : {}, JSON.stringify(ids)).catch(() => null);
  if (!response?.ok) {
    isDragging = false;
    return;
  }
  host.postMessage("drag\n" + (await response.json()).paths.join("\n"));
}

// A drop on the page itself arrives a moment later.
addEventListener("dragdone", () => { dragEnds = setTimeout(() => { isDragging = false; }, 500); });
