// SPDX-License-Identifier: GPL-3.0-only

// The lists of received and sent files.

import { $, element, keepFocus, toast, withIcon } from "./dom.js";
import { copyFiles, setUpDragging } from "./export.js";
import { openReceived, post } from "./host.js";
import { formatDay, formatPercent, formatSize, formatTime, joined, t } from "./i18n.js";
import { app, baseName, isOnline, isWaiting, model } from "./model.js";
import { chosenPhones, noTargetReason, sender } from "./phones.js";
import { checkFor, dayHeading, isPicked, isSelecting, pick, pickedIds, renderSelection } from "./selection.js";

// Types of files, in the order of the filter: extensions and the colour in style.css.
const kinds = [
  { name: "document", color: "--doc", extensions: "pdf doc docx txt md rtf pages epub" },
  { name: "sheet", color: "--sheet-doc", extensions: "xls xlsx csv numbers" },
  { name: "slides", color: "--slide", extensions: "ppt pptx key" },
  { name: "archive", color: "--pack", extensions: "zip rar 7z gz tar" },
  { name: "audio", color: "--sound", extensions: "mp3 m4a wav flac aac" },
  { name: "picture", color: "--pic",
    extensions: "jpg jpeg png heic heif gif webp tif tiff bmp avif jxl dng cr2 cr3 nef arw raf orf rw2 svg psd mov mp4 m4v 3gp avi mkv mpg mpeg" },
];
const otherKind = { name: "other", color: "--other" };
const kindByExtension = new Map(kinds.flatMap(kind => kind.extensions.split(" ").map(e => [e, kind])));

const extension = name => name.lastIndexOf(".") > 0 ? name.slice(name.lastIndexOf(".") + 1).toLowerCase() : "";
const kindOf = name => kindByExtension.get(extension(name)) ?? otherKind;

let shownKind = ""; // the filter; empty for all
let chipsLayout = "";
let listLayout = "";
const rows = new Map(); // by the ID of the item
const files = new WeakMap(); // what can be copied or dragged, by row

/**
 * An item of a list:
 *   id, name, at     what it is and when it was received or sent
 *   file             { id, sent } to select, copy or drag it, see copyFiles; optional
 *   note             the small line below the name
 *   part             progress from 0 to 1, or undefined
 *   states           [{ name, text, look }] on the right, one per phone
 *   open             called on a click, optional
 *   actions          buttons at the end of the row
 */

function actionButton(icon, label, name, run) {
  const button = withIcon(element("button", "act"), icon);
  button.title = label;
  button.setAttribute("aria-label", t("file.action", { action: label, name }));
  let isRunning = false; // not "disabled", which would take the keyboard away from the button
  button.onclick = async () => {
    if (isRunning) return;
    isRunning = true;
    try {
      const response = await run();
      if (response && !response.ok) toast(t("file.actionFailed", { action: label, name }), true);
    } finally {
      isRunning = false;
      app.refresh();
    }
  };
  return button;
}

function createRow(item) {
  const row = element("li", "row");
  if (item.file) files.set(row, item.file);
  const main = element(item.open ? "button" : "div", "main");
  main.title = item.name;
  main.onclick = event => {
    if (item.file && (isSelecting() || event.ctrlKey || event.shiftKey)) pick(item.file.id, event.shiftKey);
    else item.open?.();
  };

  const glyph = element("div", "glyph", extension(item.name).toUpperCase().slice(0, 4));
  glyph.style.setProperty("--c", `var(${kindOf(item.name).color})`);
  glyph.setAttribute("aria-hidden", "true");

  const bar = element("div", "bar");
  bar.append(element("i"));
  const names = element("div", "names");
  names.append(element("b", "", item.name), bar, element("small"));

  main.append(glyph, names);
  if (item.file) row.append(checkFor(item.file.id, item.name));
  row.append(main, element("span", "state"), ...item.actions);
  return row;
}

/** Rows stay in place while their progress changes, so a click is never lost. */
function rowFor(item) {
  if (!rows.has(item.id)) rows.set(item.id, createRow(item));
  const row = rows.get(item.id);
  const bar = row.querySelector(".bar");
  bar.hidden = item.part === undefined;
  if (!bar.hidden) bar.firstChild.style.transform = `scaleX(${item.part})`;
  row.querySelector("small").textContent = item.note;

  const shown = row.querySelector(".state"), next = JSON.stringify(item.states);
  if (shown.dataset.now !== next) {
    shown.dataset.now = next;
    shown.replaceChildren(...item.states.map(state => {
      const line = element("div");
      if (state.name) line.append(element("span", "", state.name));
      line.append(element("em", state.look, state.text));
      return line;
    }));
  }
  return row;
}

function renderFilter(items) {
  const present = [...kinds, otherKind].map(kind => kind.name).filter(name => items.some(item => kindOf(item.name).name === name));
  if (!present.includes(shownKind)) shownKind = "";
  const chips = present.length > 1 ? ["", ...present] : [];
  const next = model.page + chips.join();
  if (next !== chipsLayout) {
    chipsLayout = next;
    $("kinds").replaceChildren(...chips.map(name => {
      const chip = element("button", "", t("kind." + (name || "all")));
      chip.dataset.kind = name;
      chip.onclick = () => { shownKind = name; app.render(); };
      return chip;
    }));
  }
  for (const chip of $("kinds").children) chip.setAttribute("aria-pressed", chip.dataset.kind === shownKind);
  $("kinds").hidden = !chips.length;
}

function renderList(items) {
  renderFilter(items);
  const shown = items.filter(item => !shownKind || kindOf(item.name).name === shownKind);
  const days = new Map();
  for (const item of shown) {
    const day = formatDay(item.at);
    if (!days.has(day)) days.set(day, []);
    days.get(day).push(item);
  }
  const content = [...days].map(([day, list]) => [dayHeading(day, list.flatMap(item => item.file?.id ?? [])), list.map(rowFor)]);
  // Touch the page only if something was added or removed.
  const next = model.page + JSON.stringify([...days].map(([day, list]) => [day, list.map(item => item.id)]));
  if (next !== listLayout) {
    const top = listLayout.startsWith(model.page + "[") ? $("list").scrollTop : 0;
    listLayout = next;
    keepFocus($("list"), () => $("list").replaceChildren(...content.flatMap(([heading, dayRows]) => {
      const list = element("ul");
      list.append(...dayRows);
      return [heading, list];
    })));
    $("list").scrollTop = top;
    const kept = new Set(items.map(item => item.id));
    for (const id of rows.keys()) if (!kept.has(id)) rows.delete(id);
  }
  renderSelection(shown.filter(item => item.file).map(item => ({ id: item.file.id, name: item.name })));
  return items.length > 0;
}

function arrivingItem(upload) {
  return {
    id: "arriving " + upload.key, name: upload.name, at: Date.now(),
    note: joined(formatSize(upload.offset) + " / " + formatSize(upload.size), sender(upload)),
    part: upload.size ? upload.offset / upload.size : 0,
    states: [{ text: t("file.receiving") }],
    actions: [],
  };
}

function receivedItem(file) {
  const name = baseName(file.path);
  return {
    id: "received " + file.key + file.at, file: { id: file.key }, name, at: file.at,
    note: joined(formatSize(file.size), formatTime(file.at), sender(file)),
    states: [],
    open: () => openReceived(file.key),
    actions: [
      actionButton("copy", t("copy"), name, () => copyFiles([file.key])),
      actionButton("folder", t("file.reveal"), name, () => openReceived(file.key, { reveal: true })),
      actionButton("bin", t("file.recycle"), name, () => post("/delete/" + file.key)),
    ],
  };
}

/** Draws the files from phones and returns whether there are any. */
export function renderReceivedFiles(state) {
  const received = new Set(state.files.map(file => file.key));
  return renderList([
    ...state.active.filter(upload => upload.file && !received.has(upload.key)).map(arrivingItem),
    ...state.files.map(receivedItem),
  ]);
}

function targetText(target, size) {
  if (target.state === "done") return t("state.done");
  if (target.state === "missed") return t("state.missed");
  return target.offset ? formatPercent(target.offset / size) : t(isOnline(target.id) ? "state.waiting" : "state.whenOpened");
}

function sentStates(file, hasSeveralPhones) {
  if (!file.to.length) return [file.old ? { text: t("state.done"), look: "done" } : { text: t("state.notSent") }];
  return file.to.map(target => ({
    name: hasSeveralPhones || file.to.length > 1 ? target.name || t("phones.removed") : "",
    text: targetText(target, file.size),
    look: target.state,
  }));
}

function resend(name) {
  const phones = chosenPhones();
  if (!phones.length) return toast(noTargetReason(), true);
  return post("/resend", { name, to: phones.map(phone => phone.id).join() });
}

function sentItem(file, hasSeveralPhones) {
  const waiting = file.to.filter(isWaiting);
  const fetched = waiting.reduce((sum, target) => sum + target.offset, 0);
  return {
    id: "sent " + hasSeveralPhones + file.name, file: { id: file.name, sent: true }, name: file.name, at: file.at,
    note: joined(formatSize(file.size), formatTime(file.at)),
    part: fetched ? fetched / (file.size * waiting.length) : undefined,
    states: sentStates(file, hasSeveralPhones),
    actions: [
      actionButton("copy", t("copy"), file.name, () => copyFiles([file.name], { sent: true })),
      actionButton("again", t(hasSeveralPhones ? "file.resendTicked" : "file.resend"), file.name, () => resend(file.name)),
      actionButton("bin", t("file.remove"), file.name, () => post("/unsend", { name: file.name })),
    ],
  };
}

/** Draws the files sent to phones and returns whether there are any. */
export function renderSentFiles(state) {
  return renderList(state.outbox.map(file => sentItem(file, state.phones.length > 1)));
}

export function setUpFiles() {
  setUpDragging($("list"), target => {
    const file = files.get(target.closest(".main")?.parentElement);
    return file && { ids: isPicked(file.id) ? pickedIds() : [file.id], sent: file.sent };
  });
}
