// SPDX-License-Identifier: GPL-3.0-only

// Handing files to other programs, by copying or dragging them.

import { toast } from "./dom.js";
import { canDragOut, dragOut, post } from "./host.js";
import { t } from "./i18n.js";

const dragDistance = 8; // pixels until a press becomes a drag

/**
 * Puts files on the clipboard, to be pasted in a folder or another program: received
 * ones, given by their keys, or with sent those for phones, given by their names.
 */
export async function copyFiles(ids, { sent = false } = {}) {
  const response = await post("/copy", sent ? { sent: 1 } : {}, JSON.stringify(ids)).catch(() => null);
  if (!response?.ok) return toast(t("copy.failed"), true);
  const { count } = await response.json();
  toast(t("copy.done", { n: count }), true);
}

/**
 * Lets the user drag files out of the window. filesFor returns the files that
 * belong to an element as { ids, sent }, see copyFiles, or nothing. The drag of
 * the browser itself would only carry a link, so it is not used.
 */
export function setUpDragging(area, filesFor) {
  if (!canDragOut) return;
  let pressed = null;
  area.addEventListener("pointerdown", event => {
    pressed = event.button === 0 && event.pointerType === "mouse" ? event : null;
  });
  addEventListener("pointerup", () => { pressed = null; });
  area.addEventListener("pointermove", event => {
    if (!pressed || !(event.buttons & 1)) return;
    if (Math.hypot(event.clientX - pressed.clientX, event.clientY - pressed.clientY) < dragDistance) return;
    const files = filesFor(pressed.target);
    pressed = null;
    if (files) dragOut(files.ids, files);
  });
  area.addEventListener("dragstart", event => event.preventDefault());
}
