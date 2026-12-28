// SPDX-License-Identifier: GPL-3.0-only

// Starts the page, keeps its state current and draws the frame around the
// photos and files.

import { $, setText } from "./dom.js";
import { renderReceivedFiles, renderSentFiles, setUpFiles } from "./files.js";
import { renderFolder, setUpFolder } from "./folder.js";
import { openFolder, post } from "./host.js";
import { capitalized, currentLanguage, formatNumber, formatSize, joined, loadLanguage, t } from "./i18n.js";
import { app, isDelivered, isSending, isWaiting, model } from "./model.js";
import { isPairingShown, pairAnotherPhone, renderPairing, setUpPairing } from "./pairing.js";
import { openManager, renderManager, renderPhones } from "./phones.js";
import { renderPhotos, setUpPhotos } from "./photos.js";
import { renderSettings, setUpSettings } from "./settings.js";
import { endSelection, isSelecting, setUpSelection } from "./selection.js";
import { renderSending, setUpSending } from "./sending.js";
import { renderTexts, setUpTexts } from "./texts.js";

const busyInterval = 900, idleInterval = 1800; // milliseconds
const listLimit = 240; // store.MaxRecent: a list this long may be cut short

let seenFiles = null; // when the latest file had arrived when the user last looked
let seenText = null; // when the latest text had arrived then

/** Deleted files leave the list, so count what is there unless the list is cut short. */
const fileCount = state => state.files.length < listLimit ? state.files.length : state.fileCount;

const pages = {
  photos: {
    render: renderPhotos,
    title: isBusy => t(isBusy ? "photos.receiving" : "nav.photos"),
    subtitle(state, isBusy) {
      if (isBusy) return joined(speed(state), t("photos.soFar", { n: state.photoCount }));
      return state.photoCount ? t("photos.total", { n: state.photoCount }) : "";
    },
    empty: state => state.photoCount ? ["gone.photos", "gone.hint"] : ["empty.photos", "empty.photosHint"],
  },
  files: {
    render: renderReceivedFiles,
    title: isBusy => t(isBusy ? "files.receiving" : "nav.files"),
    subtitle(state, isBusy) {
      if (isBusy) return capitalized(joined(speed(state), t("files.keepOpen")));
      return fileCount(state) ? t("total", { n: fileCount(state) }) : "";
    },
    empty: state => state.fileCount ? ["gone.files", "gone.hint"] : ["empty.files", "empty.filesHint"],
  },
  outbox: {
    render: renderSentFiles,
    title: () => t("nav.outbox"),
    subtitle({ outbox }) {
      if (outbox.some(file => file.to.some(isSending))) return t("outbox.sending");
      if (outbox.some(file => file.to.some(target => target.state === "missed"))) return t("outbox.missed");
      if (outbox.some(file => file.to.some(isWaiting))) return t("outbox.waiting");
      return outbox.length && outbox.every(isDelivered) ? t("outbox.allDone") : "";
    },
    empty: () => ["empty.outbox", "empty.outboxHint"],
  },
  texts: {
    render: renderTexts,
    title: () => t("nav.texts"),
    subtitle: ({ texts }) => texts.count && !isSelecting() ? t("texts.hint") : "",
    empty: () => ["empty.texts", "empty.textsHint"],
  },
};

const speed = state => state.speed ? t("speed", { size: formatSize(state.speed) }) : "";

function render() {
  const { state } = model;
  if (!state) return;
  const isPairing = renderPairing(state);
  $("main").hidden = isPairing;
  for (const select of document.querySelectorAll("[data-language]")) {
    if (document.activeElement !== select) select.value = state.languageChoice;
  }
  if (isPairing) return;
  renderSidebar(state);
  renderPage(state);
}

function renderSidebar(state) {
  renderPhones(state);
  renderManager(state);
  renderSending();
  $("nowifi").hidden = state.phones.some(phone => phone.online);
  setText("repairtext", t(state.phones.length ? "phones.manage" : "phones.pairNew"));
  renderFolder(state);
  renderSettings(state);

  const latestFile = state.files[0]?.at ?? 0;
  if (seenFiles === null || model.page === "files") seenFiles = latestFile;
  if (seenText === null || model.page === "texts") seenText = state.texts.latest;
  const sending = state.outbox.filter(file => file.to.some(isSending)).length;
  const waiting = state.outbox.filter(file => file.to.some(isWaiting)).length;
  const badges = {
    photos: { text: state.photoCount ? formatNumber(state.photoCount) : "", isNew: false },
    files: { text: fileCount(state) ? formatNumber(fileCount(state)) : "", isNew: latestFile > seenFiles },
    outbox: { text: sending ? t("nav.sending", { n: sending }) : waiting ? t("nav.waiting", { n: waiting }) : state.outbox.length ? formatNumber(state.outbox.length) : "", isNew: sending > 0 },
    texts: { text: state.texts.count ? formatNumber(state.texts.count) : "", isNew: state.texts.latest > seenText },
  };
  for (const button of $("nav").children) {
    const { text, isNew } = badges[button.dataset.view], badge = button.querySelector("small");
    if (button.dataset.view === model.page) button.setAttribute("aria-current", "page");
    else button.removeAttribute("aria-current");
    badge.textContent = text;
    badge.classList.toggle("new", isNew);
  }
}

function renderPage(state) {
  const page = pages[model.page], isTexts = model.page === "texts";
  const isBusy = state.active.some(upload => upload.file === (model.page === "files"));
  $("kinds").hidden = true; // shown again by lists with several kinds of files
  const hasContent = page.render(state);
  const subtitle = page.subtitle(state, isBusy);
  setText("title", page.title(isBusy));
  setText("sub", subtitle);
  $("sub").hidden = !subtitle;
  $("wall").hidden = model.page !== "photos" || !hasContent;
  $("bar").hidden = !hasContent || !isSelecting();
  $("unselect").hidden = $("everything").hidden = $("bar").hidden;
  $("select").hidden = !hasContent || isSelecting();
  $("list").hidden = model.page === "photos" || isTexts || !hasContent;
  $("texts").hidden = !isTexts || !hasContent;
  $("compose").hidden = !isTexts || isSelecting();
  $("empty").hidden = hasContent;
  const [none, how] = page.empty(state);
  setText("none", t(none));
  setText("how", t(how));
  $("order").hidden = $("wall").hidden;
  $("open").hidden = model.page === "outbox" || isTexts || isSelecting();
  $("clear").hidden = model.page !== "outbox" || isSelecting() || !state.outbox.some(isDelivered);
}

let timer;

async function refresh() {
  clearTimeout(timer);
  try {
    // The QR code is only valid while the program knows that it is on the screen.
    const response = await fetch(model.state && isPairingShown() ? "/state?pairing=1" : "/state");
    if (!response.ok) throw new Error(response.statusText);
    const next = await response.json();
    // The program was replaced while this page stayed open: the page is the old one.
    if (model.state && next.version !== model.state.version) return location.reload();
    model.state = next;
    if (next.show in pages) { // the user clicked on a notice
      endSelection();
      model.page = next.show;
    }
    $("gone").hidden = true;
  } catch {
    $("gone").hidden = false;
  }
  const { state } = model;
  if (state && state.language !== currentLanguage()) return location.reload();
  render();
  const isBusy = state && (state.active.length > 0 || state.outbox.some(file => file.to.some(isSending)));
  clearTimeout(timer);
  timer = setTimeout(refresh, isBusy ? busyInterval : idleInterval);
}

async function clearDelivered() {
  $("clear").disabled = true;
  for (const file of model.state.outbox.filter(isDelivered)) {
    await post("/unsend", { name: file.name }).catch(() => {});
  }
  $("clear").disabled = false;
  refresh();
}

function setUp() {
  setUpPairing();
  setUpSending();
  setUpFolder();
  setUpSettings();
  setUpPhotos();
  setUpFiles();
  setUpSelection();
  setUpTexts();
  for (const button of $("nav").children) {
    button.onclick = () => {
      model.page = button.dataset.view;
      endSelection();
      render();
      if (model.page === "texts") $("words").focus(); // ready for pasting
    };
  }
  for (const select of document.querySelectorAll("[data-language]")) {
    select.onchange = async () => {
      await post("/language", { choice: select.value });
      select.blur();
      refresh();
    };
  }
  $("open").onclick = () => openFolder(model.state.folder);
  $("clear").onclick = clearDelivered;
  $("repair").onclick = () => model.state.phones.length ? openManager() : pairAnotherPhone();
  $("add").onclick = () => { $("manage").close(); pairAnotherPhone(); };
  $("close").onclick = () => $("manage").close();
  addEventListener("keydown", event => {
    if (event.key === "Tab" || event.key.startsWith("Arrow")) document.documentElement.dataset.keyboard = "";
  }, true);
  addEventListener("pointerdown", () => { delete document.documentElement.dataset.keyboard; }, true);
  addEventListener("contextmenu", event => {
    if (event.target !== $("words")) event.preventDefault(); // it offers pasting there
  });
}

Object.assign(app, { render, refresh });
await loadLanguage();
setUp();
refresh();
