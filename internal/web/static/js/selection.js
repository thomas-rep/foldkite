// SPDX-License-Identifier: GPL-3.0-only

// Selecting photos, files or texts, and what can be done with the selected ones. It works
// the same on all pages. Received items are known by their keys, sent files by
// their names, texts by their IDs.

import { $, element, setText, toast, withIcon } from "./dom.js";
import { copyFiles } from "./export.js";
import { openReceived, post } from "./host.js";
import { t } from "./i18n.js";
import { app, model } from "./model.js";
import { resendFiles, sendReceived } from "./sending.js";
import { forget, hasMore, loadAll } from "./timeline.js";

const recycling = { title: "recycle.title", hint: "recycle.hint", action: "file.recycle", progress: "recycle.progress", failed: "recycle.failed" };
const removing = { title: "remove.title", hint: "remove.hint", action: "file.remove", progress: "recycle.progress", failed: "recycle.failed" };
const deleting = { title: "texts.removeTitle", hint: "texts.removeHint", action: "texts.remove", progress: "texts.removing", failed: "texts.removeFailed" };
const received = { content: "list", send: sendReceived, remove: key => post("/delete/" + key), hint: "select.hintFiles", removal: recycling };
const pages = {
  photos: { ...received, content: "wall", hint: "select.hint" },
  files: received,
  outbox: { content: "list", send: resendFiles, remove: name => post("/unsend", { name }), hint: "select.hintFiles", removal: removing, isSent: true },
  texts: { content: "texts", remove: id => post("/text/remove/" + encodeURIComponent(id)), hint: "select.hintTexts", removal: deleting },
};

const picked = new Set(); // IDs
let page = "photos"; // the one the selection belongs to
let isOn = false;
let listed = []; // what can be selected, as { id, name }, in the order of the page
let anchor = null; // where a range starts
let progress = ""; // set while something is going on with the selected ones

export const isSelecting = () => isOn && page === model.page;
export const isPicked = id => picked.has(id);

/** The selected IDs, in the order of the page. */
export const pickedIds = () => listed.map(item => item.id).filter(isPicked);

/** Photos further down have not been fetched yet. */
const isAllListed = () => page !== "photos" || !hasMore();
const isAllPicked = () => listed.length > 0 && isAllListed() && listed.every(item => isPicked(item.id));

function end() {
  isOn = false;
  anchor = null;
  picked.clear();
}

export function endSelection() {
  if (!isOn || progress) return;
  end();
  app.render();
  followFocus("select");
}

/** The buttons change places with the selection. The keyboard must not stay on one that is gone. */
function followFocus(id) {
  const { activeElement } = document;
  if (activeElement !== document.body && activeElement.checkVisibility()) return;
  ($(id).hidden ? document.querySelector("nav [aria-current]") : $(id)).focus();
}

/** Selects an item or takes it back; with range, selects all since the last one. */
export function pick(id, range = false) {
  if (progress) return;
  const from = range ? listed.findIndex(item => item.id === anchor) : -1;
  if (from >= 0) {
    const to = listed.findIndex(item => item.id === id);
    for (const item of listed.slice(Math.min(from, to), Math.max(from, to) + 1)) picked.add(item.id);
  } else if (!picked.delete(id)) picked.add(id);
  anchor = id;
  isOn = true;
  app.render();
}

/** Selects several items, or takes them back if all of them are selected. */
function pickSeveral(ids) {
  if (progress) return;
  if (ids.every(isPicked)) ids.forEach(id => picked.delete(id));
  else ids.forEach(id => picked.add(id));
  isOn = true;
  app.render();
}

/** Selects everything on the page, including photos not fetched so far. */
async function pickEverything() {
  if (progress || !listed.length) return;
  isOn = true;
  let isComplete = true;
  if (!isAllListed()) {
    progress = t("select.loading");
    app.render();
    isComplete = await loadAll();
    progress = "";
    if (model.page !== page) return end();
    app.render(); // updates the list
  }
  for (const item of listed) picked.add(item.id);
  app.render();
  if (!isComplete) toast(t("select.incomplete"), true);
}

// Drawing

const idsOfDay = new WeakMap(); // by the button of the day

/** The round mark of an item. It belongs into the element of the item. */
export function checkFor(id, name) {
  const check = element("button", "check");
  check.append(withIcon(element("i"), "tick"));
  check.dataset.id = id;
  check.setAttribute("role", "checkbox");
  check.setAttribute("aria-label", t("select.item", { name }));
  check.onclick = event => pick(id, event.shiftKey);
  return check;
}

/** The heading of a day, with a button that selects its items. */
export function dayHeading(title, ids) {
  const heading = element("h2", "", title);
  if (ids.length) {
    const button = element("button", "link");
    button.onclick = () => pickSeveral(ids);
    heading.append(button);
    idsOfDay.set(button, ids);
  }
  return heading;
}

/** Called with the items on the page whenever it is drawn. */
export function renderSelection(items) {
  if (page !== model.page) {
    if (progress) return $("sheet").classList.remove("selecting"); // still busy with the other page
    end();
    page = model.page;
  }
  listed = items;
  const present = new Set(items.map(item => item.id));
  for (const id of picked) if (!present.has(id)) picked.delete(id);
  if (!items.length && !progress) end();
  $("sheet").classList.toggle("selecting", isOn);

  const { content: contentID, hint, isSent, send, removal } = pages[page], content = $(contentID);
  for (const check of content.querySelectorAll(".check")) {
    const isOne = isPicked(check.dataset.id);
    check.setAttribute("aria-checked", isOne);
    check.parentElement.classList.toggle("picked", isOne);
  }
  for (const button of content.querySelectorAll("h2 .link")) {
    button.textContent = t(idsOfDay.get(button).every(isPicked) ? "select.dayUndo" : "select.day");
  }

  const isBusy = progress !== "";
  setText("picked", progress || (picked.size ? t("select.count", { n: picked.size }) : t(hint)));
  setText("tophone", t(isSent ? "file.resend" : "select.send"));
  setText("recycle", t(removal.action));
  setText("everything", t(isAllPicked() ? "select.none" : "select.all"));
  for (const id of ["tophone", "copyfiles", "recycle"]) $(id).disabled = !picked.size || isBusy;
  $("tophone").hidden = $("copyfiles").hidden = !send; // texts can only be deleted
  $("reveal").hidden = isSent || !send;
  $("reveal").disabled = picked.size !== 1 || isBusy;
  for (const id of ["everything", "unselect", "order"]) $(id).disabled = isBusy;
}

// Actions

function copyPicked() {
  if (picked.size && !progress && pages[page].send) copyFiles(pickedIds(), { sent: pages[page].isSent });
}

function sendPicked() {
  if (pages[page].send(listed.filter(item => isPicked(item.id)))) end();
  app.render();
}

function askToRemove() {
  if (!picked.size || progress) return;
  const { removal } = pages[page];
  setText("confirmtitle", t(removal.title, { n: picked.size }));
  setText("confirmhint", t(removal.hint));
  setText("confirmed", t(removal.action));
  $("confirmphone").hidden = removal !== recycling;
  $("confirm").showModal();
}

async function removePicked() {
  $("confirm").close();
  const { remove, removal } = pages[page], isPhotos = page === "photos";
  const ids = [...picked], done = [];
  try {
    for (const id of ids) {
      progress = t(removal.progress, { done: done.length + 1, total: ids.length });
      setText("picked", progress);
      if (!done.length) app.render(); // switches the buttons off
      const response = await remove(id).catch(() => null);
      if (response?.ok || response?.status === 404) done.push(id); // 404: it was gone already
    }
  } finally {
    progress = "";
  }
  if (isPhotos) forget(done);
  const left = ids.length - done.length;
  if (left) toast(t(removal.failed, { n: left }), true);
  else end();
  await app.refresh();
  followFocus("select");
}

export function setUpSelection() {
  $("select").onclick = () => { isOn = true; app.render(); followFocus("everything"); };
  $("unselect").onclick = endSelection;
  $("everything").onclick = () => {
    if (isAllPicked()) pickSeveral(listed.map(item => item.id));
    else pickEverything();
  };
  $("tophone").onclick = sendPicked;
  $("copyfiles").onclick = copyPicked;
  $("reveal").onclick = () => openReceived([...picked][0], { reveal: true });
  $("recycle").onclick = askToRemove;
  $("confirmed").onclick = removePicked;
  $("keep").onclick = () => $("confirm").close();
  addEventListener("keydown", event => {
    // Otherwise the keys belong to the field for typing.
    if ($("main").hidden || model.page === "texts" && !isSelecting() || document.querySelector("dialog[open]")) return;
    const isControl = event.ctrlKey || event.metaKey;
    if (event.key === "Escape") endSelection();
    else if (event.key === "Delete") askToRemove();
    else if (event.key === "c" && isControl) copyPicked();
    else if (event.key === "a" && isControl) {
      event.preventDefault();
      pickEverything();
    }
  });
}
