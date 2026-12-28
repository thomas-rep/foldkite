// SPDX-License-Identifier: GPL-3.0-only

// Small helpers for building the page.

export const $ = id => document.getElementById(id);

/** Creates an element with an optional class and text. */
export function element(tag, className = "", text = "") {
  const e = document.createElement(tag);
  if (className) e.className = className;
  if (text) e.textContent = text;
  return e;
}

/**
 * Changes the content of a list and keeps the keyboard where it was: on the same
 * button of the same item or, if the item is gone, on that of the one now in its place.
 */
export function keepFocus(content, change) {
  const items = () => [...content.querySelectorAll(".row, .tile")];
  const buttonsOf = item => [...item.querySelectorAll("button")];
  const idOf = item => item?.querySelector(".check")?.dataset.id;
  const focused = content.contains(document.activeElement) ? document.activeElement : null;
  const item = focused?.closest(".row, .tile"), id = idOf(item);
  const place = item ? items().indexOf(item) : -1, position = item ? buttonsOf(item).indexOf(focused) : -1;
  change();
  if (!focused) return;
  if (focused.isConnected) return focused.focus({ preventScroll: true });
  const now = items(), next = now.find(e => id && idOf(e) === id) ?? now[Math.min(place, now.length - 1)];
  const buttons = next ? buttonsOf(next) : [];
  (buttons[Math.min(position, buttons.length - 1)] ?? document.querySelector("nav [aria-current]")).focus();
}

/** Changes a text only if it differs, so that a selection or tooltip survives. */
export function setText(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text;
}

const icons = {
  folder: '<svg viewBox="0 0 16 16"><path d="M1.5 12V4a1 1 0 011-1h3.200l1.500 1.800h6.300a1 1 0 011 1V12a1 1 0 01-1 1h-11a1 1 0 01-1-1z"/></svg>',
  bin: '<svg viewBox="0 0 16 16"><path d="M2.500 4.200h11M6 4V2.500h4V4M4 4.200l.7 9.300h6.600l.7-9.300M6.700 7v4M9.300 7v4"/></svg>',
  again: '<svg viewBox="0 0 16 16"><path d="M13.300 8a5.300 5.300 0 11-1.600-3.800M13.500 1.800v3h-3"/></svg>',
  copy: '<svg viewBox="0 0 16 16"><rect x="5.500" y="5.500" width="8" height="8" rx="1.500"/><path d="M10.500 3.500V3.300a1 1 0 00-1-1H3.500a1.200 1.200 0 00-1.200 1.200v6a1 1 0 001 1h.200"/></svg>',
  tick: '<svg viewBox="0 0 17 13"><path d="M2 7l4 4 9-9"/></svg>',
  link: '<svg viewBox="0 0 20 20"><path d="M8.300 11.700a3.300 3.300 0 004.700 0l2.700-2.700a3.300 3.300 0 00-4.700-4.700l-1 1M11.700 8.300a3.300 3.300 0 00-4.700 0L4.300 11A3.300 3.300 0 009 15.700l1-1"/></svg>',
  lines: '<svg viewBox="0 0 20 20"><path d="M4 6h12M4 10h12M4 14h7"/></svg>',
  open: '<svg viewBox="0 0 16 16"><path d="M9.500 2.500h4v4M13.300 2.700L7.500 8.500M11.500 9.500v3a1 1 0 01-1 1h-7a1 1 0 01-1-1v-7a1 1 0 011-1h3"/></svg>',
  play: '<svg viewBox="0 0 10 12"><path d="M1 1l8 5-8 5z"/></svg>',
};

/** Puts one of the icons above into an element and returns the element. */
export function withIcon(e, name) {
  e.innerHTML = icons[name];
  return e;
}

let hideToast;

/** Shows a message in the corner. A passing one disappears by itself. */
export function toast(message, isPassing = false, time = 9000) {
  clearTimeout(hideToast);
  // Screen readers only announce what changes while it is visible.
  $("toast").hidden = !message;
  setText("toast", message);
  if (isPassing) hideToast = setTimeout(() => toast(""), time);
}
