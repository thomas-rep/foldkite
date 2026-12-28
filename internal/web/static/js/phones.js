// SPDX-License-Identifier: GPL-3.0-only

// The paired iPhones: which are online, which get files, their names.

import { $, element, toast, withIcon } from "./dom.js";
import { post } from "./host.js";
import { formatList, t } from "./i18n.js";
import { app, model } from "./model.js";

const storageKey = "skipped";
const confirmTime = 4000; // milliseconds in which a second click unpairs

/** Phones the user unticked. The choice is remembered; a new phone starts ticked. */
const skipped = new Set(readSkipped());

function readSkipped() {
  try {
    return JSON.parse(localStorage.getItem(storageKey)) ?? [];
  } catch {
    return [];
  }
}

function toggle(id) {
  if (!skipped.delete(id)) skipped.add(id);
  try {
    localStorage.setItem(storageKey, JSON.stringify([...skipped]));
  } catch { /* the choice then lasts until the window is closed */ }
  app.render();
}

/** The phones files and texts go to. Those that are away get them when they return. */
export function chosenPhones() {
  const { phones } = model.state;
  return phones.filter(phone => phones.length === 1 || !skipped.has(phone.id));
}

export const phoneNames = phones =>
  phones.length < 3 ? formatList(phones.map(phone => phone.name)) : t("phones.count", { n: phones.length });

/** What to do if chosenPhones is empty. */
export function noTargetReason() {
  return t(model.state.phones.length ? "send.tickFirst" : "send.pairFirst");
}

/** Which phone a file came from. It only matters once there are several. */
export function sender(file) {
  const { phones } = model.state;
  const phone = phones.length > 1 && phones.find(phone => phone.id === file.from);
  return phone ? t("file.from", { name: phone.name }) : "";
}

// The list at the top left

let shown = "";

export function renderPhones({ phones, addresses }) {
  const next = JSON.stringify([phones, [...skipped], addresses.length > 0]);
  if (next === shown) return;
  shown = next;
  const list = $("phones"), focused = document.activeElement?.dataset.phone;
  const hasSeveral = phones.length > 1;
  list.classList.toggle("many", hasSeveral);
  if (!phones.length) list.replaceChildren(phoneCard(t("phones.none"), t("phones.noneHint"), false));
  else list.replaceChildren(...phones.map(phone => {
    const status = phone.online ? t("phones.connected") : offlineReason(hasSeveral, addresses);
    return hasSeveral ? phoneTick(phone, status) : phoneCard(phone.name, status, phone.online);
  }));
  if (focused) [...list.children].find(e => e.dataset.phone === focused)?.focus();
}

function offlineReason(hasSeveral, addresses) {
  if (!addresses.length) return t("phones.noNetwork");
  return hasSeveral ? t("phones.offline") : t("phones.openApp");
}

function phoneCard(name, status, isOnline, tag = "div") {
  const card = element(tag, isOnline ? "device on" : "device"), words = element("div");
  words.append(element("h2", "", name), element("p", "quiet", status));
  card.append(withIcon(element("div", "phone"), "tick"), words);
  return card;
}

function phoneTick(phone, status) {
  const card = phoneCard(phone.name, status, phone.online, "button");
  card.append(withIcon(element("div", "tick"), "tick"));
  card.dataset.phone = phone.id;
  card.setAttribute("role", "checkbox");
  card.setAttribute("aria-checked", !skipped.has(phone.id));
  card.onclick = () => toggle(phone.id);
  return card;
}

// The dialog for names and unpairing

let managed = "";

export function openManager() {
  managed = "";
  $("manage").showModal();
  renderManager(model.state);
}

export function renderManager({ phones }) {
  if (!$("manage").open) return;
  if (!phones.length) return $("manage").close();
  const next = phones.map(phone => phone.id).join();
  if (next !== managed) { // not on every change, or typing a name would be interrupted
    managed = next;
    $("devices").replaceChildren(...phones.map(managerRow));
  }
  phones.forEach((phone, i) => {
    $("devices").children[i].querySelector(".quiet").textContent = t(phone.online ? "phones.online" : "phones.offline");
  });
}

function managerRow(phone) {
  const row = element("li");
  row.append(nameField(phone), element("span", "quiet"), unpairButton(phone));
  return row;
}

function nameField(phone) {
  const field = element("input");
  field.value = phone.name;
  field.maxLength = 30;
  field.setAttribute("aria-label", t("phones.name"));
  field.onchange = async () => {
    if (field.value.trim()) await post("/device/rename", { id: phone.id, name: field.value });
    await app.refresh();
    const current = model.state.phones.find(p => p.id === phone.id);
    if (current) field.value = current.name;
  };
  field.onkeydown = event => { if (event.key === "Enter") field.blur(); };
  return field;
}

function unpairButton(phone) {
  const button = element("button", "btn", t("phones.unpair"));
  const reset = () => {
    button.classList.remove("sure");
    button.textContent = t("phones.unpair");
  };
  button.onclick = async () => {
    if (!button.classList.contains("sure")) {
      button.classList.add("sure");
      button.textContent = t("phones.unpairConfirm");
      setTimeout(reset, confirmTime);
      return;
    }
    const response = await post("/device/remove", { id: phone.id });
    if (!response.ok) toast(t("phones.unpairFailed"), true);
    app.refresh();
  };
  return button;
}
