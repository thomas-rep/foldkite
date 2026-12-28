// SPDX-License-Identifier: GPL-3.0-only

// The page with texts and links, to and from phones.

import { $, element, keepFocus, toast, withIcon } from "./dom.js";
import { openLink, post } from "./host.js";
import { formatDay, formatList, formatTime, joined, t } from "./i18n.js";
import { app, model } from "./model.js";
import { chosenPhones, noTargetReason, phoneNames } from "./phones.js";
import { checkFor, dayHeading, isSelecting, pick, renderSelection } from "./selection.js";

// An open app fetches a text within seconds. One that does not is too old for it.
const patience = 30_000; // milliseconds

let texts = []; // the latest first; see Text in internal/texts
let version = 0; // of the list above
let isLoading = false;
let layout = "";

/** The list can be long, so it is only fetched when the state says it changed. */
async function load(wanted) {
  if (isLoading) return;
  isLoading = true;
  try {
    const response = await fetch("/texts");
    if (response.ok) {
      texts = await response.json();
      version = wanted;
    }
  } catch { /* main.js tells the user, and the next state brings us back here */ }
  isLoading = false;
  app.render();
}

/** The first web address in a text, or null. */
function linkIn(text) {
  const found = text.match(/(?<![a-z0-9@./_-])(?:https?:\/\/|www\.[a-z0-9])[^\s<>"'“”‘’，。；！？、（）《》【】]+/i)?.[0].replace(/[.,;:!?)\]]+$/, "");
  try {
    return found ? { address: new URL(/^www\./i.test(found) ? "https://" + found : found).href, isAll: found === text.trim() } : null;
  } catch {
    return null;
  }
}

async function copy(text) {
  try {
    await navigator.clipboard.writeText(text);
    toast(t("texts.copied"), true, 2500);
  } catch {
    toast(t("copy.failed"), true);
  }
}

async function remove(id) {
  const response = await post("/text/remove/" + encodeURIComponent(id)).catch(() => null);
  if (!response?.ok && response?.status !== 404) toast(t("texts.removeFailed"), true);
  app.refresh();
}

function actionButton(icon, label, text, run) {
  const button = withIcon(element("button", "act"), icon);
  button.title = label;
  button.setAttribute("aria-label", t("file.action", { action: label, name: text.slice(0, 80) }));
  button.onclick = run;
  return button;
}

const nameOf = id => model.state.phones.find(phone => phone.id === id)?.name ?? t("phones.removed");

function stateOf(target, at) {
  if (target.done) return { text: t("state.done"), look: "done" };
  const isOnline = model.state.phones.some(phone => phone.id === target.phone && phone.online);
  if (isOnline && Date.now() - at > patience) return { text: t("texts.outdated"), look: "" };
  return { text: t(isOnline ? "state.waiting" : "texts.whenOpened"), look: "" };
}

function rowFor(item) {
  const row = element("li", "row text"), link = linkIn(item.text), to = item.to ?? [];
  const main = element("button", "main"), names = element("div", "names");
  const glyph = withIcon(element("div", link?.isAll ? "mark link" : "mark"), link?.isAll ? "link" : "lines");
  glyph.setAttribute("aria-hidden", "true");
  names.append(element("p", "", item.text), element("small", "", joined(
    item.from ? t("file.from", { name: nameOf(item.from) }) : t("texts.to", { names: formatList(to.map(target => nameOf(target.phone))) }),
    formatTime(item.at))));
  main.title = t("texts.clickToCopy");
  main.onclick = event => {
    if (isSelecting() || event.ctrlKey || event.shiftKey) pick(item.id, event.shiftKey);
    else copy(item.text);
  };
  main.append(glyph, names);

  const states = element("span", "state");
  for (const target of to) {
    const { text, look } = stateOf(target, item.at), line = element("div");
    if (to.length > 1) line.append(element("span", "", nameOf(target.phone)));
    line.append(element("em", look, text));
    states.append(line);
  }
  row.append(checkFor(item.id, item.text.slice(0, 80)), main, states);
  if (link) row.append(actionButton("open", t("texts.open"), item.text, () => openLink(link.address)));
  row.append(actionButton("copy", t("copy"), item.text, () => copy(item.text)), actionButton("bin", t("texts.remove"), item.text, () => remove(item.id)));
  return row;
}

/** Draws the texts and returns whether there are any. */
export function renderTexts(state) {
  if (state.texts.version !== version) load(state.texts.version);
  const to = chosenPhones();
  $("words").placeholder = to.length ? t("texts.placeholder", { names: phoneNames(to) }) : noTargetReason();
  $("words").disabled = !to.length;
  renderButton();

  const days = new Map();
  for (const item of texts) {
    const day = formatDay(item.at);
    if (!days.has(day)) days.set(day, []);
    days.get(day).push(item);
  }
  // Touch the page only if something is different, so that a click is never lost.
  const next = JSON.stringify([version, [...days.keys()], state.phones,
    texts.map(item => (item.to ?? []).map(target => stateOf(target, item.at).text))]);
  if (next !== layout) {
    layout = next;
    const top = $("texts").scrollTop;
    keepFocus($("texts"), () => $("texts").replaceChildren(...[...days].flatMap(([day, items]) => {
      const list = element("ul");
      list.append(...items.map(rowFor));
      return [dayHeading(day, items.map(item => item.id)), list];
    })));
    $("texts").scrollTop = top;
  }
  renderSelection(texts.map(({ id, text }) => ({ id, name: text })));
  return texts.length > 0;
}

let isSending = false;

function renderButton() { $("sendtext").disabled = $("words").disabled || isSending || !$("words").value.trim(); }

async function send() {
  const text = $("words").value.trim(), to = chosenPhones();
  if (!text || isSending) return;
  if (!to.length) return toast(noTargetReason(), true);
  isSending = true;
  renderButton();
  const response = await post("/text", { to: to.map(phone => phone.id).join() }, text).catch(() => null);
  isSending = false;
  if (response?.ok) {
    $("words").value = "";
    $("texts").scrollTop = 0;
  } else toast(t(response?.status === 400 ? "texts.tooLong" : "texts.failed"), true);
  renderButton();
  app.refresh();
}

export function setUpTexts() {
  $("words").oninput = renderButton;
  $("words").onkeydown = event => {
    // While a Chinese word is being typed, Enter belongs to the input method.
    if (event.key !== "Enter" || event.shiftKey || event.isComposing || event.keyCode === 229) return;
    event.preventDefault();
    send();
  };
  $("sendtext").onclick = send;
}
