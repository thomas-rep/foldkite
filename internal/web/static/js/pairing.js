// SPDX-License-Identifier: GPL-3.0-only

// The page with the QR code, and the help for connecting without Wi-Fi.

import { $, setText } from "./dom.js";
import { openNetworkSettings } from "./host.js";
import { t } from "./i18n.js";
import { app, model } from "./model.js";

/** How many scans there had been when the user asked for the code, or null. */
let scansBefore = null;
let shownCode = "";

export function pairAnotherPhone() {
  scansBefore = model.state.pairings;
  app.render();
}

export const isPairingShown = () => !$("pair").hidden;

/** Draws the page if it is needed and returns whether it is. */
export function renderPairing(state) {
  if (scansBefore !== null && state.pairings !== scansBefore) scansBefore = null; // a phone scanned it
  const isNeeded = !state.paired || scansBefore !== null;
  // The code holds the PC's addresses, and those change when it joins a hotspot.
  if (isNeeded && (!isPairingShown() || shownCode !== state.code)) {
    shownCode = state.code;
    $("qr").src = "/qr.png?" + Date.now();
  }
  $("pair").hidden = !isNeeded;
  $("back").hidden = !state.paired;
  const hasNetwork = state.addresses.length > 0;
  setText("note", t(hasNetwork ? "pair.secret" : "pair.noNetwork"));
  $("note").classList.toggle("problem", !hasNetwork);
  return isNeeded;
}

async function copyCode() {
  try {
    await navigator.clipboard.writeText(model.state.code);
    setText("copy", t("pair.copied"));
  } catch {
    setText("copy", t("pair.copyFailed"));
  }
  setTimeout(() => setText("copy", t("pair.copy")), 2000);
}

let hotspotOf = "iphone"; // or "pc"

function renderHotspot() {
  for (const button of $("who").children) button.setAttribute("aria-pressed", button.dataset.who === hotspotOf);
  for (const steps of document.querySelectorAll("[data-steps]")) steps.hidden = steps.dataset.steps !== hotspotOf;
  setText("netset", t(hotspotOf === "pc" ? "hotspot.pcSettings" : "hotspot.wifiSettings"));
}

export function setUpPairing() {
  $("copy").onclick = copyCode;
  $("back").onclick = () => { scansBefore = null; app.render(); };
  for (const button of $("who").children) {
    button.onclick = () => { hotspotOf = button.dataset.who; renderHotspot(); };
  }
  for (const link of document.querySelectorAll("[data-hotspot]")) {
    link.onclick = () => { renderHotspot(); $("hotspot").showModal(); };
  }
  $("hotspotclose").onclick = () => $("hotspot").close();
  $("netset").onclick = () => openNetworkSettings(hotspotOf === "pc");
}
