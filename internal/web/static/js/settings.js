// SPDX-License-Identifier: GPL-3.0-only

// The settings, and the notice that there is a newer version.

import { $, setText } from "./dom.js";
import { openLink, post, tellTheme } from "./host.js";
import { t } from "./i18n.js";
import { app, model } from "./model.js";

const notes = { latest: "update.latest", newer: "update.available", failed: "update.failed" };

/** The colours are in style.css. The page already starts with the right ones. */
function showTheme(choice) {
  const { dataset } = document.documentElement;
  if (dataset.theme === choice) return;
  dataset.theme = choice;
  // The title bar changes at once, but the page only with its next frame. The second
  // callback runs when that frame is done, so both change together.
  requestAnimationFrame(() => requestAnimationFrame(() => tellTheme(dataset.theme)));
}

export function renderSettings(state) {
  showTheme(state.theme);
  if (document.activeElement !== $("theme")) $("theme").value = state.theme;
  $("auto").checked = state.autostart;
  $("notices").checked = state.notices;
  $("updates").checked = state.updates;
  $("update").hidden = !state.update;
  setText("updatetext", t("update.available", { version: state.update }));
  const note = notes[state.updateStatus];
  setText("about", ["Foldkite " + state.version, note && t(note, { version: state.update })].filter(Boolean).join(" · "));
}

export function setUpSettings() {
  $("settings").onclick = () => $("prefs").showModal();
  $("prefsclose").onclick = () => $("prefs").close();
  $("update").onclick = () => openLink(model.state.updatePage);
  $("theme").onchange = async () => {
    await post("/theme", { choice: $("theme").value });
    app.refresh();
  };
  for (const [id, path] of [["auto", "/autostart"], ["notices", "/notices"], ["updates", "/updates"]]) {
    $(id).onchange = async () => {
      await post(path, { on: $(id).checked ? 1 : 0 });
      app.refresh();
    };
  }
}
