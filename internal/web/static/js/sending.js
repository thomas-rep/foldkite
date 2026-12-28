// SPDX-License-Identifier: GPL-3.0-only

// Choosing or dropping files to send to phones.

import { $, setText, toast } from "./dom.js";
import { isDraggingOut, post } from "./host.js";
import { formatList, t } from "./i18n.js";
import { app, model } from "./model.js";
import { chosenPhones, noTargetReason, phoneNames } from "./phones.js";

export function renderSending() {
  const phones = chosenPhones(), names = phoneNames(phones);
  setText("picktext", phones.length ? t("send.pick") : noTargetReason());
  setText("pickto", phones.length ? t("send.to", { names }) : "");
  const away = phones.filter(phone => !phone.online);
  setText("pickaway", !away.length ? "" : away.length === phones.length ? t("send.later") : t("send.laterSome", { names: phoneNames(away) }));
  setText("overtext", phones.length ? t("send.drop", { names }) : noTargetReason());
  $("over").classList.toggle("no", !phones.length);
}

/** Sends files from outside. */
export function sendFiles(files) {
  if (files.length && model.state) send(files, (file, to) => post("/send", { to, name: file.name }, file));
}

/** Sends received items, given as { id, name }. Returns whether there is a phone to send to. */
export function sendReceived(items) {
  return send(items, (item, to) => post("/forward/" + item.id, { to }));
}

/** Sends files again that are in the list of sent files. */
export function resendFiles(items) {
  return send(items, (item, to) => post("/resend", { to, name: item.name }));
}

/** A copied picture is always called image.png. The time tells several apart. */
function named(file) {
  if (file.name !== "image.png") return file;
  const now = new Date(), local = new Date(now - now.getTimezoneOffset() * 60000);
  const time = local.toISOString().slice(0, 19).replace("T", " ").replaceAll(":", ".");
  return new File([file], t("send.pastedImage", { time }) + ".png", { type: file.type });
}

function send(items, sendOne) {
  const phones = chosenPhones();
  if (!phones.length) {
    toast(noTargetReason(), true);
    return false;
  }
  model.page = "outbox";
  app.render();
  addAll(items, item => sendOne(item, phones.map(phone => phone.id).join()));
  return true;
}

async function addAll(items, sendOne) {
  const failed = [];
  for (const item of items) {
    toast(t("send.adding", { name: item.name }));
    // A folder cannot be read, which makes fetch itself fail.
    const response = await sendOne(item).catch(() => null);
    if (response?.status === 409) return toast(t("send.unpaired"), true);
    if (!response?.ok) failed.push(item.name);
    app.refresh();
  }
  if (failed.length > 3) toast(t("send.failedMany", { n: failed.length }), true);
  else if (failed.length) toast(t("send.failed", { names: formatList(failed) }), true);
  else toast("");
}

export function setUpSending() {
  $("pick").onclick = () => {
    if (!model.state) return;
    if (chosenPhones().length) $("files").click();
    else toast(noTargetReason(), true);
  };
  $("files").onchange = event => {
    const files = [...event.target.files];
    event.target.value = ""; // or choosing the same file again would do nothing
    sendFiles(files);
  };

  // Files can be dropped anywhere. Moving across the page enters and leaves each
  // element on the way, so count how deep the pointer is.
  let depth = 0;
  const canDrop = () => !$("main").hidden && !isDraggingOut();
  const end = () => { depth = 0; $("over").hidden = true; };
  addEventListener("dragenter", event => {
    if (!canDrop() || !event.dataTransfer?.types.includes("Files")) return;
    depth++;
    $("over").hidden = false;
  });
  addEventListener("dragleave", () => { if (--depth <= 0) end(); });
  addEventListener("dragover", event => {
    event.preventDefault();
    if (isDraggingOut()) event.dataTransfer.dropEffect = "none";
  });
  addEventListener("drop", event => {
    event.preventDefault();
    const files = [...event.dataTransfer.files];
    end();
    if (canDrop()) sendFiles(files);
  });

  // Files copied in Explorer, or a screenshot. Some programs add a picture to copied
  // text; then the text is what counts.
  addEventListener("paste", event => {
    const { files, types } = event.clipboardData;
    if (!files.length || types.includes("text/plain") || $("main").hidden || document.querySelector("dialog[open]")) return;
    event.preventDefault();
    sendFiles([...files].map(named));
  });
}
