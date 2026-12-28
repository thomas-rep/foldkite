// SPDX-License-Identifier: GPL-3.0-only

// The dialog for choosing where received files are stored.

import { $, element, setText, toast } from "./dom.js";
import { chooseFolder, openFolder, opensAnyFolder, post } from "./host.js";
import { formatSize, t } from "./i18n.js";
import { app, model } from "./model.js";

const problems = { busy: "folder.busy", folder: "folder.unusable", space: "folder.space" };

export function renderFolder(state) {
  setText("path", state.folder);
  setText("placepath", state.folder);
  setText("free", state.folderMissing ? t("folder.gone") : t("free", { size: formatSize(state.free) }));
  $("free").classList.toggle("problem", state.folderMissing);
  renderFormer();
}

// Folders used earlier: the user is told which of them can go.

const formerNotes = { used: "former.used", mixed: "former.mixed", empty: "former.empty" };
let formerShown = "";

async function renderFormer() {
  if (!$("folder").open) return;
  const response = await fetch("/folders").catch(() => null);
  if (!response?.ok) return;
  const { folders } = await response.json(), next = JSON.stringify(folders);
  if (next === formerShown) return;
  formerShown = next;
  $("former").replaceChildren(...folders.map(formerFolder));
}

function formerFolder({ path, state }) {
  const section = element("section"), buttons = element("div");
  section.append(element("p", "quiet", t("former.title")), element("b", "", path), element("p", "quiet", t(formerNotes[state])), buttons);
  if (opensAnyFolder) {
    const open = element("button", "btn", t("openFolder"));
    open.onclick = () => openFolder(path);
    buttons.append(open);
  }
  if (state === "empty") {
    const remove = element("button", "btn", t("file.recycle"));
    remove.onclick = async () => {
      remove.disabled = true;
      const response = await post("/folder/remove", { path }).catch(() => null);
      if (!response?.ok) toast(t("former.failed"), true);
      formerShown = "";
      renderFormer();
    };
    buttons.append(remove);
  }
  return section;
}

async function change(path) {
  $("change").disabled = true;
  try {
    const response = await post("/folder", { path });
    if (response.ok) {
      await app.refresh();
      toast(t("folder.changed", { path: model.state.folder }), true);
    } else {
      const { error } = await response.json();
      toast(t(problems[error] ?? "folder.unusable"), true);
    }
  } catch {
    app.refresh(); // says that the program is gone
  } finally {
    $("change").disabled = false;
  }
}

export function setUpFolder() {
  $("place").onclick = () => { // takes the place of the settings and leads back to them
    $("prefs").close();
    $("folder").showModal();
    renderFormer();
  };
  $("folderclose").onclick = () => $("folder").close();
  $("folder").onclose = () => $("prefs").showModal();
  $("change").onclick = () => chooseFolder(model.state.folder, t("folder.prompt"));
  addEventListener("folder", event => change(event.detail));
}
